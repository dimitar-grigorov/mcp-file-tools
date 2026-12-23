// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/textstream"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pmezard/go-difflib/difflib"
)

// editMemoryNeed is what an edit holds at the peak for a text of this many decoded bytes: the text, the edited result, and half as much again for what the diff and the encoder add.
func editMemoryNeed(decoded int64) uint64 {
	return uint64(decoded) * 5 / 2
}

// editMemoryFloor is the least an edit can hold: the text and its edited copy. The copy grows by what each edit adds;
// a replaceAll counts only once the text is loaded and its places can be counted.
func editMemoryFloor(decoded int64, edits []EditOperation, content *string) uint64 {
	grown := int64(0)
	for _, e := range edits {
		places := int64(1)
		if e.ReplaceAll {
			places = 0
			if content != nil && e.OldText != "" {
				places = int64(strings.Count(*content, e.OldText))
			}
		}
		grown += places * int64(len(e.NewText)-len(e.OldText))
	}
	return uint64(decoded + max(decoded+grown, 0))
}

// decodedSize is the size of the file as the utf-8 text an edit works on: a single-byte Cyrillic file doubles, so the size on disk says little.
func decodedSize(path, encodingName string, size int64) int64 {
	if encoding.IsUTF8(encodingName) {
		return size
	}
	f, _, err := openRegular(path)
	if err != nil {
		return size
	}
	defer f.Close()
	br, err := textstream.NewReader(f, encodingName)
	if err != nil {
		return size
	}
	decoded, err := io.Copy(io.Discard, br)
	if err != nil {
		return size
	}
	return decoded
}

// HandleEditFile applies line-based edits to a text file with encoding support.
func (h *Handler) HandleEditFile(ctx context.Context, req *mcp.CallToolRequest, input EditFileInput) (*mcp.CallToolResult, EditFileOutput, error) {
	if input.Patch != "" && input.Edits != nil {
		return errorResult("patch and edits are mutually exclusive"), EditFileOutput{}, nil
	}
	if input.Patch == "" && len(input.Edits) == 0 {
		return errorResult("provide either a non-empty edits array or patch"), EditFileOutput{}, nil
	}

	v := h.ValidatePath(input.Path)
	if !v.Ok() {
		return v.Result, EditFileOutput{}, nil
	}
	t, err := h.openTarget(v.Path, true)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), EditFileOutput{}, nil
	}
	defer t.close()

	// The same sampled detection write_file and read_text_file use, so the three agree on one file.
	encodingName, _, err := h.resolveWriteEncoding(ctx, input.Encoding, v.Path)
	if err != nil {
		return errorResult(err.Error()), EditFileOutput{}, nil
	}

	// Matching and the diff work on the whole text, so an edit holds the file; only a real shortage of memory stops it.
	var memory memoryOutlook
	var decoded int64
	if size := t.info.Size(); size >= largeFileFrom {
		// One more streamed pass, on large files only: the estimate has to be of the decoded text.
		decoded = decodedSize(v.Path, encodingName, size)
		memory = measureMemory("edit_file", input.Path, size, editMemoryNeed(decoded), "in memory")
		// The estimate only earns a warning. What stops an edit is the text and its edited copy not fitting at all.
		if r := memory.refuseEdit(input.Path, editMemoryFloor(decoded, input.Edits, nil)); r != nil {
			return r, EditFileOutput{}, nil
		}
	}

	source, err := loadForEdit(t.file, encodingName, decoded)
	// An encoding the caller named is not checked against the file by anything else: the new text would land as single bytes under a UTF-8 BOM.
	if err == nil && input.Encoding != "" {
		if err := checkBOMConflict(source.rawBOM, encodingName); err != nil {
			return errorResult(err.Error() + ". NOTHING was changed."), EditFileOutput{}, nil
		}
	}
	if errors.Is(err, ErrBinaryFile) {
		return errorResult(binaryFileError(input.Path, encodingName).Error() + ". NOTHING was changed."), EditFileOutput{}, nil
	}
	if err != nil {
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), EditFileOutput{}, nil
	}
	content := source.content
	// With the text in hand, a replaceAll that grows it can be counted before it is applied.
	if r := memory.refuseEdit(input.Path, editMemoryFloor(int64(len(content)), input.Edits, &content)); r != nil {
		return r, EditFileOutput{}, nil
	}

	// Checked before the read-only flag is touched, so a stale edit leaves the file untouched.
	if input.ExpectedHash != "" {
		if err := validateExpectedHash(input.ExpectedHash); err != nil {
			return errorResult(err.Error()), EditFileOutput{}, nil
		}
		if err := compareHash(input.ExpectedHash, source.hash, input.Path); err != nil {
			return errorResult(err.Error()), EditFileOutput{}, nil
		}
	}

	forceWritable := input.ForceWritable != nil && *input.ForceWritable
	if t.readOnly() && !forceWritable {
		return errorResult(readOnlyStop + "Ask the user whether to proceed with forceWritable: true, or skip this file"), EditFileOutput{}, nil
	}
	readOnlyCleared := false

	lineEndings := source.lineEndings

	// Mixed/none must resolve to crlf or lf: ConvertLineEndings treats any other target as LF.
	eolStyle := dominantLineEnding(lineEndings)
	if eolStyle == "" {
		eolStyle = h.config.DefaultLineEndings
	}
	eolRepaired := 0
	if lineEndings.Style == LineEndingMixed {
		eolRepaired = lineEndings.LFCount
		if eolStyle == LineEndingLF {
			eolRepaired = lineEndings.CRLFCount
		}
		slog.Warn("file has mixed line endings", "path", input.Path, "crlf", lineEndings.CRLFCount, "lf", lineEndings.LFCount, "repairTo", eolStyle)
	}

	drift := source.drift
	// Bytes that did not decode would be written back as U+FFFD.
	if drift && strings.ContainsRune(content, utf8.RuneError) {
		return errorResult(fmt.Sprintf("%s has bytes that are not valid %s; nothing written. Fix the file or pass the right encoding", input.Path, encodingName)), EditFileOutput{}, nil
	}
	var modifiedContent string
	var replacements int
	edits, patch := input.Edits, input.Patch
	if source.bom != "" {
		// A read hands the BOM back as the start of line 1, so a request copied from one may carry it.
		patch = bomInPatch.Replace(patch)
		edits = slices.Clone(edits)
		for i := range edits {
			edits[i].OldText, edits[i].NewText = strings.TrimPrefix(edits[i].OldText, contentBOM), strings.TrimPrefix(edits[i].NewText, contentBOM)
		}
	}
	if patch != "" {
		modifiedContent, err = applyPatch(content, patch)
	} else {
		modifiedContent, replacements, err = applyEdits(content, edits)
	}
	if err != nil {
		return errorResult(err.Error()), EditFileOutput{}, nil
	}

	if input.Encoding == "" && mixesEncodings(encodingName, source.validUTF8, content, modifiedContent) {
		return errorResult(mixedEncodingError(input.Path).Error()), EditFileOutput{}, nil
	}

	diff := createUnifiedDiff(content, modifiedContent, input.Path)

	newHash := ""
	if !input.DryRun {
		if r := cancelled(ctx); r != nil {
			return r, EditFileOutput{}, nil
		}
		hasher := sha256.New()
		// The file's hash was compared above, with the text in hand; the commit looks again right before the rename.
		err := t.commit(ctx, rewriteOptions{expectedHash: input.ExpectedHash, forceWritable: forceWritable}, func(w io.Writer) error {
			return writeEdited(io.MultiWriter(w, hasher), source.bom, modifiedContent, encodingName, eolStyle)
		})
		if err != nil {
			return errorResult(err.Error()), EditFileOutput{}, nil
		}
		if readOnlyCleared = t.readOnly(); readOnlyCleared {
			slog.Info("edited a read-only file", "path", input.Path)
		}
		if input.ExpectedHash != "" {
			newHash = hex.EncodeToString(hasher.Sum(nil)[:contentHashBytes])
		}
	}

	text := diff
	if replacements > 1 {
		text += fmt.Sprintf("\nreplaceAll changed %d places — tell the user how many.", replacements)
	}
	if eolRepaired > 0 && !input.DryRun {
		text += fmt.Sprintf("\nFile had mixed line endings; %d repaired to %s to match the rest of the file.", eolRepaired, strings.ToUpper(eolStyle))
	}
	if drift {
		text += fmt.Sprintf("\n%s writes some untouched bytes back as other codes for the same characters, so a version-control diff shows more than this edit.", encodingName)
	}
	if readOnlyCleared {
		text += "\nRead-only flag was cleared."
	}
	if newHash != "" {
		text += "\ncontentHash: " + newHash + " — pass it as expectedHash on the next edit of this file."
	}
	if warning := memory.warning(); warning != "" {
		text += "\n" + warning
	}

	output := EditFileOutput{Diff: diff, ReadOnlyCleared: readOnlyCleared, ContentHash: newHash}
	if replacements > 1 {
		output.Replacements = replacements
	}
	if eolRepaired > 0 && !input.DryRun {
		output.LineEndingsRepaired = eolRepaired
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}, output, nil
}

// editSource is a file decoded for editing, with what the checks need of its raw bytes.
type editSource struct {
	content     string         // decoded, line endings already LF, without the BOM
	bom         string         // the BOM as decoded text, written back in front; it is no part of line 1
	rawBOM      bomInfo        // the BOM the bytes start with, whatever they were decoded as
	lineEndings LineEndingInfo // as the file has them
	hash        string         // short sha256 of the raw bytes
	validUTF8   bool           // of the raw bytes; only meaningful for a utf-8 read
	drift       bool           // the text encodes back to other bytes than the file holds
}

// loadForEdit decodes the file into one LF-normalised string in a single pass. The raw bytes are hashed and validated as they go by,
// and the drift check re-encodes the decoded stream against the file, so nothing but the text itself is ever held.
func loadForEdit(f *os.File, encodingName string, decodedHint int64) (editSource, error) {
	info, err := f.Stat()
	if err != nil {
		return editSource{}, err
	}
	head, err := fileHead(f, 4)
	if err != nil {
		return editSource{}, err
	}

	hasher := sha256.New()
	validator := &textstream.UTF8Validator{}
	// Section readers give the text and the drift check each its own position in the one handle.
	raw := io.NewSectionReader(f, 0, math.MaxInt64)
	br, err := textstream.NewReader(io.TeeReader(raw, io.MultiWriter(hasher, validator)), encodingName)
	if err != nil {
		return editSource{}, err
	}
	// Before anything is loaded: this is the check that keeps an edit from rewriting a binary as text.
	if textstream.HasNUL(textstream.Head(br)) {
		return editSource{}, ErrBinaryFile
	}

	var text strings.Builder
	// A legacy encoding decodes to more bytes than it holds; a quarter more covers source code, and saves the builder a doubling.
	grow := info.Size()
	if decodedHint > 0 {
		grow = decodedHint
	} else if !encoding.IsUTF8(encodingName) {
		grow += grow / 4
	}
	text.Grow(int(grow))
	// On utf-8 text one byte per unit is right: CR and LF are single bytes in it. Counting here is on decoded text, as UTF-16 needs.
	eol := newEOLConverter(&text, LineEndingLF, 1, false)
	drift := newDriftCheck(f, encodingName)
	if _, err := io.Copy(io.MultiWriter(eol, drift), br); err != nil {
		return editSource{}, err
	}
	if err := eol.finish(); err != nil {
		return editSource{}, err
	}
	content, hadBOM := trimContentBOM(text.String())
	source := editSource{
		content:     content,
		lineEndings: eol.info,
		hash:        hex.EncodeToString(hasher.Sum(nil)[:contentHashBytes]),
		validUTF8:   validator.Valid(),
		drift:       drift.drifted(),
	}
	source.lineEndings.Style = determineStyle(eol.info.CRLFCount, eol.info.LFCount)
	if hadBOM {
		source.bom = contentBOM
	}
	_, source.rawBOM = splitBOM(head)
	return source, nil
}

// bomInPatch drops a BOM that starts a patch line; a line of a hunk always follows another line.
var bomInPatch = strings.NewReplacer("\n "+contentBOM, "\n ", "\n-"+contentBOM, "\n-", "\n+"+contentBOM, "\n+")

// driftCheck reports whether the unedited text encodes back to other bytes, which the text diff cannot show: duplicate code points in Shift_JIS or Big5, escapes in ISO-2022-JP.
// It encodes the decoded stream and compares it with the file as it goes. A failure to encode is not drift; the write will name it.
type driftCheck struct {
	sink    *compareWriter
	encoded io.WriteCloser
	failed  bool
}

func newDriftCheck(f *os.File, encodingName string) *driftCheck {
	d := &driftCheck{failed: true}
	if encoding.IsUTF8(encodingName) {
		return d
	}
	orig := io.NewSectionReader(f, 0, math.MaxInt64)
	d.sink = &compareWriter{w: io.Discard, orig: bufio.NewReaderSize(orig, textstream.BufferSize), equal: true}
	var err error
	if d.encoded, err = textstream.NewWriter(d.sink, encodingName); err == nil {
		d.failed = false
	}
	return d
}

// Write never fails: the load must go on whatever the check runs into.
func (d *driftCheck) Write(p []byte) (int, error) {
	if !d.failed {
		if _, err := d.encoded.Write(p); err != nil {
			d.failed = true
		}
	}
	return len(p), nil
}

func (d *driftCheck) drifted() bool {
	if d.failed || d.encoded.Close() != nil {
		return false
	}
	return !d.sink.same()
}

// createUnifiedDiff diffs only the lines between the first and the last change, so its cost follows the edit rather than the file.
func createUnifiedDiff(original, modified, filepath string) string {
	a, b, skipped := trimCommonLines(original, modified, diffContext)
	diff := difflib.UnifiedDiff{
		A:        difflib.SplitLines(a),
		B:        difflib.SplitLines(b),
		FromFile: filepath,
		ToFile:   filepath,
		Context:  diffContext,
	}
	text, _ := difflib.GetUnifiedDiffString(diff)
	if skipped == 0 {
		return text
	}
	// The hunks were numbered inside the window; move them back to their lines in the file.
	return hunkHeader.ReplaceAllStringFunc(text, func(header string) string {
		m := hunkHeader.FindStringSubmatch(header)
		from, _ := strconv.Atoi(m[1])
		to, _ := strconv.Atoi(m[3])
		return fmt.Sprintf("@@ -%d%s +%d%s @@", from+skipped, m[2], to+skipped, m[4])
	})
}

const diffContext = 3

var hunkHeader = regexp.MustCompile(`(?m)^@@ -(\d+)(,\d+)? \+(\d+)(,\d+)? @@$`)

// trimCommonLines cuts the lines both texts share at the start and the end, keeping context lines of them, and counts the lines cut from the start.
func trimCommonLines(a, b string, context int) (string, string, int) {
	prefix := 0
	for limit := min(len(a), len(b)); prefix < limit && a[prefix] == b[prefix]; {
		prefix++
	}
	prefix = strings.LastIndexByte(a[:prefix], '\n') + 1
	for i := 0; i < context && prefix > 0; i++ {
		prefix = strings.LastIndexByte(a[:prefix-1], '\n') + 1
	}
	a, b, skipped := a[prefix:], b[prefix:], strings.Count(a[:prefix], "\n")

	suffix := 0
	for limit := min(len(a), len(b)); suffix < limit && a[len(a)-1-suffix] == b[len(b)-1-suffix]; {
		suffix++
	}
	// The shared tail must start on a line start, then gives back its first context lines.
	for i := 0; i <= context && suffix > 0; i++ {
		next := strings.IndexByte(a[len(a)-suffix:], '\n')
		if next < 0 {
			suffix = 0
			break
		}
		suffix -= next + 1
	}
	return a[:len(a)-suffix], b[:len(b)-suffix], skipped
}

// writeEdited streams content to w in the file's line-ending style and encoding, after the BOM the file had.
func writeEdited(w io.Writer, bom, content, encodingName, lineEndingStyle string) error {
	encoded, err := textstream.NewWriter(w, encodingName)
	if err != nil {
		return err
	}
	// On utf-8 text one byte per unit is right: CR and LF are single bytes in it.
	eol := newEOLConverter(encoded, lineEndingStyle, 1, false)
	if err = writeText(eol, bom); err == nil {
		err = writeText(eol, content)
	}
	if err == nil {
		err = eol.finish()
	}
	if err == nil {
		err = encoded.Close()
	}
	if err != nil {
		// The encoder stops at the first character it lacks; name them all, as a failed write always did.
		if enc, ok := encoding.Get(encodingName); ok {
			if bad := encoding.FindUnsupported(content, enc, encodingName); bad != nil {
				return fmt.Errorf("failed to encode content to %s: %w", encodingName, bad)
			}
		}
	}
	// Anything else is the write itself failing, a full disk for one.
	return err
}

// writeText writes s in buffer-sized pieces, so a large text is never copied whole into a byte slice.
func writeText(w io.Writer, s string) error {
	for len(s) > 0 {
		n := min(len(s), textstream.BufferSize)
		if _, err := w.Write([]byte(s[:n])); err != nil {
			return err
		}
		s = s[n:]
	}
	return nil
}

func isReadOnly(mode os.FileMode) bool {
	return mode&0200 == 0
}
