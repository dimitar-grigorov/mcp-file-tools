// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pmezard/go-difflib/difflib"
	"golang.org/x/text/encoding/charmap"
)

// No tool refuses a file for its size: these pin what each one answers instead.

func TestReadTextFile_TooLargeReturnsFirstPartAndWhereToContinue(t *testing.T) {
	dir := t.TempDir()
	h := smallThresholdHandler(dir)
	path := filepath.Join(dir, "log.txt")
	line := "0123456789 Привет\n" // 24 bytes
	if err := os.WriteFile(path, []byte(strings.Repeat(line, 100_000)), 0644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	res, out, _ := h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path})
	if res.IsError {
		t.Fatalf("a whole read of a large file must not be an error: %s", extractTextFromResult(res.Content))
	}
	wantLines := firstPartBytes / len(line)
	if !out.Truncated || out.StartLine != 1 || out.EndLine != wantLines || out.NextOffset != wantLines+1 || out.TotalLines != 100_000 {
		t.Errorf("truncated %v, lines %d-%d, nextOffset %d, totalLines %d; want lines 1-%d", out.Truncated, out.StartLine, out.EndLine, out.NextOffset, out.TotalLines, wantLines)
	}
	text, marker, _ := strings.Cut(out.Content, "\n[TRUNCATED")
	if text != strings.Repeat(line, wantLines) {
		t.Errorf("content must be the first %d whole lines, got %d bytes", wantLines, len(text))
	}
	if want := fmt.Sprintf("Continue with offset=%d", wantLines+1); !strings.Contains(marker, want) {
		t.Errorf("the marker must say %q, got: %s", want, marker)
	}

	// Following the continuation reads on from the next line, and the last page ends without a marker.
	limit := 2
	_, next, _ := h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path, Offset: &out.NextOffset, Limit: &limit})
	if next.Content != line+line || next.StartLine != wantLines+1 || next.Truncated {
		t.Errorf("continuation = %q from line %d", next.Content, next.StartLine)
	}

	// A page that is itself too large is cut the same way, from its own first line.
	offset, huge := 50_001, 60_000
	_, page, _ := h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path, Offset: &offset, Limit: &huge})
	if !page.Truncated || page.StartLine != 50_001 || page.NextOffset != 50_001+wantLines {
		t.Errorf("large page: truncated %v, start %d, nextOffset %d", page.Truncated, page.StartLine, page.NextOffset)
	}

	_, multi, _ := h.HandleReadMultipleFiles(ctx, nil, ReadMultipleFilesInput{Paths: []string{path}})
	if multi.ErrorCount != 0 || len(multi.Results[0].Content) != 100_000*len(line) {
		t.Errorf("read_multiple_files returns files whole, as it always did: %+v", multi.Errors)
	}
}

func TestReadTextFile_TooLargeSingleLineIsCutInside(t *testing.T) {
	dir := t.TempDir()
	h := smallThresholdHandler(dir)
	path := filepath.Join(dir, "app.min.js")
	if err := os.WriteFile(path, []byte(strings.Repeat("я", 1_000_000)+"\nlast\n"), 0644); err != nil {
		t.Fatal(err)
	}
	res, out, _ := h.HandleReadTextFile(context.Background(), nil, ReadTextFileInput{Path: path})
	text, marker, _ := strings.Cut(out.Content, "\n\n[TRUNCATED")
	if res.IsError || !out.Truncated || out.NextOffset != 2 || len(text) != firstPartBytes || strings.Trim(text, "я") != "" {
		t.Errorf("want %d bytes of the first line and nextOffset 2, got %d bytes, nextOffset %d", firstPartBytes, len(text), out.NextOffset)
	}
	if !strings.Contains(marker, "inside line 1") || !strings.Contains(marker, "grep_text_files") {
		t.Errorf("the marker must say the line was cut, got: %s", marker)
	}
}

func TestReadTextFile_BelowLimitStaysWhole(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir}) // whole reads up to 1 MB
	path := filepath.Join(dir, "big.txt")
	data := strings.Repeat("a line of text\n", 60_000) // 900 KB, far past firstPartBytes
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := h.HandleReadTextFile(context.Background(), nil, ReadTextFileInput{Path: path})
	if out.Truncated || out.Content != data {
		t.Errorf("a file below the limit must come back whole, got %d bytes, truncated %v", len(out.Content), out.Truncated)
	}
}

func TestBinaryFiles(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	ctx := context.Background()
	// A compiled resource: a text-looking name inside a header full of NULs.
	binary := append([]byte{0xFF, 0xFF, 0, 0, 0x20, 0, 0, 0, 0xFF, 0xFF, 0, 0}, "MAINICON unique-marker"...)
	path := filepath.Join(dir, "app.res")
	if err := os.WriteFile(path, binary, 0644); err != nil {
		t.Fatal(err)
	}

	// A read is answered, not refused: the model asked what the file holds.
	res, out, _ := h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path})
	if res.IsError || !out.Binary || out.FileSizeBytes != int64(len(binary)) {
		t.Fatalf("read of a binary: isError %v, binary %v, size %d", res.IsError, out.Binary, out.FileSizeBytes)
	}
	for _, want := range []string{"Binary file", "34 bytes", "first NUL byte at offset 2", "encoding"} {
		if !strings.Contains(out.Content, want) {
			t.Errorf("the answer should mention %q, got: %s", want, out.Content)
		}
	}
	if strings.Contains(out.Content, "MAINICON") {
		t.Error("none of the binary may be returned as text")
	}

	// An explicit encoding forces decoding.
	res, out, _ = h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path, Encoding: "cp1251"})
	if res.IsError || out.Binary || !strings.Contains(out.Content, "MAINICON unique-marker") {
		t.Errorf("an explicit encoding must decode the file, got %q", out.Content)
	}

	_, multi, _ := h.HandleReadMultipleFiles(ctx, nil, ReadMultipleFilesInput{Paths: []string{path}})
	if multi.ErrorCount != 1 || !strings.Contains(multi.Results[0].Error, "binary file") {
		t.Errorf("read_multiple_files reports it in the file's own result, got %+v", multi.Results[0])
	}

	// An edit stays refused: this is the case that corrupted a .res.
	for _, enc := range []string{"", "cp1251"} {
		res, _, _ = h.HandleEditFile(ctx, nil, EditFileInput{Path: path, Encoding: enc,
			Edits: []EditOperation{{OldText: "unique-marker", NewText: "x"}}})
		if msg := extractTextFromResult(res.Content); !res.IsError || !strings.Contains(msg, "binary file") {
			t.Errorf("edit_file (encoding %q) must refuse a binary file, got: %s", enc, msg)
		}
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, binary) {
		t.Error("the binary file was modified")
	}

	// UTF-16 without a BOM is full of NUL bytes and is text once its encoding is named, for a read and an edit alike.
	utf16Path := filepath.Join(dir, "wide.txt")
	if err := os.WriteFile(utf16Path, utf16Bytes("wide text\n", true, false), 0644); err != nil {
		t.Fatal(err)
	}
	res, out, _ = h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: utf16Path, Encoding: "utf-16-le"})
	if res.IsError || out.Content != "wide text\n" {
		t.Errorf("UTF-16 with an explicit encoding must read: %q", out.Content)
	}
	res, _, _ = h.HandleEditFile(ctx, nil, EditFileInput{Path: utf16Path, Encoding: "utf-16-le",
		Edits: []EditOperation{{OldText: "wide", NewText: "broad"}}})
	if after, _ := os.ReadFile(utf16Path); res.IsError || !bytes.Equal(after, utf16Bytes("broad text\n", true, false)) {
		t.Errorf("UTF-16 with an explicit encoding must edit: %s", extractTextFromResult(res.Content))
	}

	// grep skips the binary and says that it did.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("unique-marker in text\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, found, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: "unique-marker", Paths: []string{dir}, Include: "*.res"})
	if len(found.Matches) != 0 || found.BinaryFilesSkipped != 1 {
		t.Errorf("grep over the binary: %d matches, %d skipped; want 0 and 1", len(found.Matches), found.BinaryFilesSkipped)
	}
	_, found, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "unique-marker", Paths: []string{dir}, Include: "*.txt"})
	if len(found.Matches) != 1 || found.BinaryFilesSkipped != 0 {
		t.Errorf("grep over text: %d matches, %d skipped; want 1 and 0", len(found.Matches), found.BinaryFilesSkipped)
	}
}

func TestEditFile_LargeFileWorks(t *testing.T) {
	dir := t.TempDir()
	h := smallThresholdHandler(dir)
	path, data, lines := writeBigCP1251(t, dir)
	target := lines / 2
	oldText := fmt.Sprintf("Коментар %d: procedure DoThing%d(", target, target)
	newText := fmt.Sprintf("Коментар %d: procedure Преименувана(", target)
	ctx := context.Background()

	res, out, err := h.HandleEditFile(ctx, nil, EditFileInput{Path: path, DryRun: true,
		Edits: []EditOperation{{OldText: oldText, NewText: newText}}})
	if err != nil || res.IsError {
		t.Fatalf("a dry run on a large file must work: %s", extractTextFromResult(res.Content))
	}
	// The diff is the edited region only, numbered by its place in the file.
	wantHeader := fmt.Sprintf("@@ -%d,7 +%d,7 @@", target-3, target-3)
	if !strings.Contains(out.Diff, wantHeader) || strings.Count(out.Diff, "\n") > 12 {
		t.Errorf("diff must be one hunk at %s, got:\n%.600s", wantHeader, out.Diff)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, data) {
		t.Fatal("a dry run modified the file")
	}

	res, _, _ = h.HandleEditFile(ctx, nil, EditFileInput{Path: path, ExpectedHash: contentHash(data),
		Edits: []EditOperation{{OldText: oldText, NewText: newText}}})
	if res.IsError {
		t.Fatalf("the edit must work: %s", extractTextFromResult(res.Content))
	}
	enc := charmap.Windows1251.NewEncoder()
	oldBytes, _ := enc.Bytes([]byte(oldText))
	newBytes, _ := enc.Bytes([]byte(newText))
	want := bytes.Replace(data, oldBytes, newBytes, 1)
	after, _ := os.ReadFile(path)
	if !bytes.Equal(after, want) {
		t.Error("the file must be the original with the one place replaced, encoding and CRLF kept")
	}
	if text := extractTextFromResult(res.Content); !strings.Contains(text, "contentHash: "+contentHash(after)) {
		t.Errorf("the result must carry the hash of the written file, got: %.300s", text)
	}
}

func TestEditFile_MemoryIsMeasuredNotAssumed(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "big.txt")
	data := []byte("HEADER\n" + strings.Repeat("line of text\n", largeFileFrom/13+1))
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	edit := EditFileInput{Path: path, DryRun: true, Edits: []EditOperation{{OldText: "HEADER", NewText: "first"}}}
	run := func(free uint64, known bool) (bool, string) {
		t.Cleanup(func() { availableMemory = systemAvailableMemory })
		availableMemory = func() (uint64, bool) { return free, known }
		res, _, _ := h.HandleEditFile(context.Background(), nil, edit)
		text := extractTextFromResult(res.Content)
		return res.IsError, text[max(len(text)-400, 0):]
	}
	size := uint64(len(data))

	if isErr, text := run(size, true); !isErr || !strings.Contains(text, "out of memory") || !strings.Contains(text, "NOTHING was changed") {
		t.Errorf("with less free memory than the edit needs it must fail as out of memory, got: %s", text)
	}
	if isErr, text := run(editMemoryNeed(int64(size))+1, true); isErr || !strings.Contains(text, "MB are free") {
		t.Errorf("with just enough memory it must work and say it was close, got: %s", text)
	}
	if isErr, text := run(size*100, true); isErr || strings.Contains(text, "MB are free") {
		t.Errorf("with plenty of memory it must work and say nothing, got: %s", text)
	}
	if isErr, text := run(0, false); isErr {
		t.Errorf("where free memory is unknown nothing is held back, got: %s", text)
	}
}

func TestDetectEncoding_FullWorksOnALargeFile(t *testing.T) {
	dir := t.TempDir()
	h := smallThresholdHandler(dir)
	path := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("Привет, мир\n", 100_000)), 0644); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"", "sample", "chunked", "full"} {
		res, out, _ := h.HandleDetectEncoding(context.Background(), nil, DetectEncodingInput{Path: path, Mode: mode})
		if res.IsError || out.Encoding != "utf-8" {
			t.Errorf("mode %q must work on a large file: %s %q", mode, extractTextFromResult(res.Content), out.Encoding)
		}
	}
}

func TestGrep_MatchAcrossPieceBoundaryIsFound(t *testing.T) {
	lowerGrepLineCap(t)
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	// One line of 3 MB; the needle lies across the 1 MiB cut, six bytes each side.
	const at = pieceBytes - 6
	line := strings.Repeat("ab ", 1_000_000)
	line = line[:at] + "NEEDLE-NEEDLE" + line[at+13:]
	path := filepath.Join(dir, "app.min.js")
	if err := os.WriteFile(path, []byte(line+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	_, out, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: "NEEDLE-NEEDLE", Paths: []string{path}})
	if len(out.Matches) != 1 || out.Matches[0].Line != 1 || out.Matches[0].Column != at+1 {
		t.Fatalf("want one match at line 1 column %d, got %+v", at+1, out.Matches)
	}

	// A line is one hit however many pieces it is read in, and every occurrence is listed once with matchesOnly.
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "ab", Paths: []string{path}, OutputMode: outputModeCount})
	if len(out.Counts) != 1 || out.Counts[0].Count != 1 {
		t.Errorf("count mode: want the line counted once, got %+v", out.Counts)
	}
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "NEEDLE", Paths: []string{path}, MatchesOnly: true})
	if len(out.Matches) != 2 || out.Matches[0].Column != at+1 || out.Matches[1].Column != at+8 {
		t.Errorf("matchesOnly: want two matches at columns %d and %d, got %+v", at+1, at+8, out.Matches)
	}
}

func TestCreateUnifiedDiff_WindowMatchesWholeFileDiff(t *testing.T) {
	var lines []string
	for i := range 400 {
		lines = append(lines, fmt.Sprintf("line %d", i+1))
	}
	base := strings.Join(lines, "\n") + "\n"
	change := func(edit func(l []string) []string) string {
		return strings.Join(edit(append([]string(nil), lines...)), "\n") + "\n"
	}
	cases := map[string]string{
		"one line in the middle": change(func(l []string) []string { l[199] = "changed"; return l }),
		"first line":             change(func(l []string) []string { l[0] = "changed"; return l }),
		"last line":              change(func(l []string) []string { l[399] = "changed"; return l }),
		"two places far apart":   change(func(l []string) []string { l[9], l[389] = "changed", "changed"; return l }),
		"lines inserted":         change(func(l []string) []string { return append(l[:100], append([]string{"new 1", "new 2"}, l[100:]...)...) }),
		"lines deleted":          change(func(l []string) []string { return append(l[:250], l[255:]...) }),
		"no final newline":       strings.TrimSuffix(change(func(l []string) []string { l[399] = "changed"; return l }), "\n"),
		"unchanged":              base,
		"emptied":                "",
	}
	for name, modified := range cases {
		whole, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
			A: difflib.SplitLines(base), B: difflib.SplitLines(modified), FromFile: "f", ToFile: "f", Context: 3,
		})
		if got := createUnifiedDiff(base, modified, "f"); got != whole {
			t.Errorf("%s: windowed diff differs from the whole-file diff\n got: %q\nwant: %q", name, got, whole)
		}
		if got, err := applyPatch(base, createUnifiedDiff(base, modified, "f")); name != "unchanged" && (err != nil || got != modified) {
			t.Errorf("%s: the diff does not apply back: %v", name, err)
		}
	}
}

// pieceBytes is the line cap the tests of lines read in pieces lower grep to.
const pieceBytes = 1 << 20

// lowerGrepLineCap makes grep read lines past pieceBytes in pieces, as it does past 64 MiB.
func lowerGrepLineCap(t *testing.T) {
	t.Helper()
	saved := grepLineCap
	grepLineCap = pieceBytes
	t.Cleanup(func() { grepLineCap = saved })
}

// longLineWith returns one line of size bytes of "ab " with text written over it at byte offset at.
func longLineWith(size, at int, text string) string {
	line := strings.Repeat("ab ", size/3)
	return line[:at] + text + line[at+len(text):]
}

func TestGrep_DenseMatchesOnOneLineStopAtThePage(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "dense.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", pieceBytes-1)+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	var out GrepOutput
	allocated := allocatedBy(func() {
		_, out, _ = h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "a", Paths: []string{path}, MatchesOnly: true, MaxMatches: 1})
	})
	if len(out.Matches) != 1 || !out.Truncated || out.Matches[0].Column != 1 {
		t.Fatalf("want the first match and truncated, got %d matches, truncated %v", len(out.Matches), out.Truncated)
	}
	// A million occurrences on the line; only the page and its probe may be built.
	if allocated > 8<<20 {
		t.Errorf("allocated %d MB for a page of one match", allocated>>20)
	}
}

func TestGrep_AnchorsHoldAtPieceCuts(t *testing.T) {
	lowerGrepLineCap(t)
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	ctx := context.Background()
	const size = 3 * pieceBytes
	// "needle" ends exactly where the first 1 MiB piece is cut, and again at the real end of the line.
	line := longLineWith(size, pieceBytes-6, "needle")
	line = line[:size-6] + "needle"
	path := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(path, []byte(line+"\nneedle\n"), 0644); err != nil {
		t.Fatal(err)
	}

	_, out, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: "needle$", Paths: []string{path}})
	if len(out.Matches) != 2 || out.Matches[0].Line != 1 || out.Matches[0].Column != size-5 || out.Matches[1].Line != 2 {
		t.Errorf("needle$: want line 1 column %d and line 2, got %d matches: %+v", size-5, len(out.Matches), matchPositions(out.Matches))
	}
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "needle$", Paths: []string{path}, MatchesOnly: true})
	if len(out.Matches) != 2 {
		t.Errorf("needle$ with matchesOnly: want 2, got %+v", matchPositions(out.Matches))
	}
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "needle$", Paths: []string{path}, OutputMode: outputModeCount})
	if len(out.Counts) != 1 || out.Counts[0].Count != 2 {
		t.Errorf("needle$ in count mode: want 2 lines, got %+v", out.Counts)
	}

	// The start of a later piece is not the start of a line, nor a word boundary it would not be in the whole line.
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "^(ab|b) ", Paths: []string{path}, MatchesOnly: true})
	if len(out.Matches) != 1 || out.Matches[0].Column != 1 {
		t.Errorf("^: want one match at column 1, got %+v", matchPositions(out.Matches))
	}

	// A file that only "matches" at an internal cut is not listed.
	only := filepath.Join(dir, "only.txt")
	if err := os.WriteFile(only, []byte(longLineWith(size, pieceBytes-6, "needle")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"needle$", "^.*needle$", `needle\b$`} {
		_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: pattern, Paths: []string{only}, OutputMode: outputModeFiles})
		if len(out.Files) != 0 {
			t.Errorf("%s: files mode lists a file whose only match is at an internal cut", pattern)
		}
	}
	// A pattern with no end anchor in it still finds a line it matches up to a cut.
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "^ab.*", Paths: []string{only}, OutputMode: outputModeFiles})
	if len(out.Files) != 1 {
		t.Errorf("^ab.* must find the long line, got %v", out.Files)
	}
}

func matchPositions(matches []GrepMatch) []string {
	var out []string
	for _, m := range matches {
		out = append(out, fmt.Sprintf("%d:%d", m.Line, m.Column))
	}
	return out
}

func TestGrep_ContextCountsLinesNotPieces(t *testing.T) {
	lowerGrepLineCap(t)
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	ctx := context.Background()
	const size = 3 * pieceBytes
	line := "HEAD" + longLineWith(size, 0, "")[4:size-4] + "TAIL"
	path := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(path, []byte("first\n"+line+"\nafter1\nafter2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"HEAD", "TAIL"} {
		_, out, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: pattern, Paths: []string{path}, ContextBefore: 1, ContextAfter: 1})
		if len(out.Matches) != 1 {
			t.Fatalf("%s: want one match, got %d", pattern, len(out.Matches))
		}
		m := out.Matches[0]
		if len(m.Before) != 1 || m.Before[0] != "first" || len(m.After) != 1 || m.After[0] != "after1" {
			t.Errorf("%s: before %d %.20q, after %d %.20q; want the neighbouring lines first and after1", pattern, len(m.Before), m.Before, len(m.After), m.After)
		}
	}
	_, out, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: "after1", Paths: []string{path}, ContextBefore: 2})
	if len(out.Matches) != 1 || len(out.Matches[0].Before) != 2 || out.Matches[0].Before[0] != "first" || !strings.HasPrefix(out.Matches[0].Before[1], "HEAD") {
		t.Errorf("a long line is one line of leading context, from its start; got %.20q", out.Matches[0].Before)
	}
}

func TestGrep_HugeContextBeforeAllocatesOnlyWhatArrives(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "two.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "two", Paths: []string{path}, ContextBefore: math.MaxInt})
	if len(out.Matches) != 1 || len(out.Matches[0].Before) != 1 || out.Matches[0].Before[0] != "one" {
		t.Errorf("want the match with the one line before it, got %+v", out.Matches)
	}
}

func TestGrep_BinaryPolicyIsTheSameInEveryMode(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	ctx := context.Background()
	// Text past the 8 KB that is sniffed, then one line that is not utf-8.
	path := filepath.Join(dir, "mixed.txt")
	data := "needle here\n" + strings.Repeat("plain text line\n", 1024) + "needle \xFF\xFE again\n"
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, mode := range []string{outputModeFiles, outputModeCount, outputModeContent} {
		_, out, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: "needle", Paths: []string{path}, Encoding: "utf-8", OutputMode: mode})
		listed[mode] = out.FilesMatched == 1
		if out.BinaryFilesSkipped != 0 {
			t.Errorf("%s mode calls the file binary", mode)
		}
		if mode == outputModeCount && (len(out.Counts) != 1 || out.Counts[0].Count != 2) {
			t.Errorf("count mode: want 2, got %+v", out.Counts)
		}
		if mode == outputModeContent && (len(out.Matches) != 2 || !utf8.ValidString(out.Matches[1].Text)) {
			t.Errorf("content mode: want both lines as valid text, got %+v", out.Matches)
		}
	}
	if !listed[outputModeFiles] || !listed[outputModeCount] || !listed[outputModeContent] {
		t.Errorf("the modes disagree on whether the file is searched: %v", listed)
	}
	// A short file that ends inside a character is not valid utf-8 either.
	short := filepath.Join(dir, "short.dat")
	if err := os.WriteFile(short, []byte("needle\nabc\xD0"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: "needle", Paths: []string{short}, Encoding: "utf-8"}); out.FilesMatched != 0 || out.BinaryFilesSkipped != 1 {
		t.Errorf("a file ending in half a character: matched %d, skipped as binary %d", out.FilesMatched, out.BinaryFilesSkipped)
	}
	// The head decides, and it decides the same for every mode.
	binary := filepath.Join(dir, "bin.dat")
	if err := os.WriteFile(binary, []byte("needle\x00\x01\x02\n"+data), 0644); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{outputModeFiles, outputModeCount, outputModeContent} {
		_, out, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: "needle", Paths: []string{binary}, Encoding: "utf-8", OutputMode: mode})
		if out.FilesMatched != 0 || out.BinaryFilesSkipped != 1 {
			t.Errorf("%s mode: a binary head must be skipped and counted, got matched %d skipped %d", mode, out.FilesMatched, out.BinaryFilesSkipped)
		}
	}
}

func TestConvertEncoding_NoOpStagesNoTempFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sub")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	h := NewHandler([]string{root})
	path := filepath.Join(dir, "same.txt")
	data := []byte(strings.Repeat("Привет, мир\n", 1000))
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	// A directory's modification time moves when an entry is created in it, a temp file included.
	before, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	res, out, _ := h.HandleConvertEncoding(context.Background(), nil, ConvertEncodingInput{Path: path, From: "utf-8", To: "utf-8", BOM: "never"})
	if res.IsError || out.Changed || !strings.Contains(out.Message, "left unchanged") {
		t.Fatalf("want a no-op, got: %s %+v", extractTextFromResult(res.Content), out)
	}
	after, _ := os.Stat(dir)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("a conversion that changes nothing created a file in the directory")
	}

	// A real conversion still goes through, and a difference late in the file is still found.
	late := append(bytes.Repeat([]byte("ascii line\n"), 20_000), 0xCF, 0xF0, '\n')
	if err := os.WriteFile(path, late, 0644); err != nil {
		t.Fatal(err)
	}
	res, out, _ = h.HandleConvertEncoding(context.Background(), nil, ConvertEncodingInput{Path: path, From: "cp1251", To: "utf-8", BOM: "never"})
	got, _ := os.ReadFile(path)
	if res.IsError || !out.Changed || !bytes.HasSuffix(got, []byte("Пр\n")) || len(got) != len(late)+2 {
		t.Errorf("a late difference must still convert: %s, %d bytes", extractTextFromResult(res.Content), len(got))
	}
}

func TestEditFile_MemoryEstimateFollowsTheDecodedSize(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "cyrillic.txt")
	// Every letter is one byte in cp1251 and two in the utf-8 an edit works on.
	line, _ := charmap.Windows1251.NewEncoder().Bytes([]byte(strings.Repeat("я", 63) + "\n"))
	data := append([]byte("HEADER\n"), bytes.Repeat(line, largeFileFrom/len(line)+1)...)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { availableMemory = systemAvailableMemory })
	// Two decoded copies alone are close to four times the file.
	availableMemory = func() (uint64, bool) { return uint64(len(data)) * 7 / 2, true }
	res, _, _ := h.HandleEditFile(context.Background(), nil, EditFileInput{Path: path, Encoding: "cp1251", DryRun: true,
		Edits: []EditOperation{{OldText: "HEADER", NewText: "first"}}})
	if text := extractTextFromResult(res.Content); !res.IsError || !strings.Contains(text, "out of memory") {
		t.Errorf("3.5 times the file is not enough for a Cyrillic cp1251 file, got: %.300s", text)
	}
}

func TestCgroupHeadroom(t *testing.T) {
	root := t.TempDir()
	write := func(rel, value string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(value+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	// v2: the process sits two levels down, the limit is on the parent.
	write("v2/memory.max", "max")
	write("v2/a/memory.max", "1000")
	write("v2/a/memory.current", "400")
	write("v2/a/b/memory.max", "max")
	write("v2/a/b/memory.current", "100")
	// v2: usage at the limit.
	write("full/x/memory.max", "500")
	write("full/x/memory.current", "500")
	// v1: its own controller folder and file names.
	write("v1/memory/p/q/memory.limit_in_bytes", "9223372036854771712")
	write("v1/memory/p/q/memory.usage_in_bytes", "10")
	write("v1/memory/p/memory.limit_in_bytes", "2000")
	write("v1/memory/p/memory.usage_in_bytes", "1500")
	write("none/memory.max", "max")
	// Reclaimable page cache counts as usage in the cgroup files; it is not memory the process cannot get.
	write("cache/memory.max", "1000")
	write("cache/memory.current", "900")
	write("cache/memory.stat", "anon 500\ninactive_file 300\nactive_file 100")
	write("cache1/memory/memory.limit_in_bytes", "1000")
	write("cache1/memory/memory.usage_in_bytes", "950")
	write("cache1/memory/memory.stat", "cache 600\ninactive_file 5\ntotal_inactive_file 450")

	tests := []struct {
		name, mount, proc string
		want              uint64
		limited           bool
	}{
		{"v2 nested, limit on the parent", "v2", "0::/a/b\n", 600, true},
		{"v2 exhausted is zero, not unknown", "full", "0::/x\n", 0, true},
		{"v1 nested", "v1", "12:pids:/p/q\n5:cpu,memory:/p/q\n", 500, true},
		{"v2 without a limit", "none", "0::/\n", 0, false},
		{"v2: inactive file pages are not in use", "cache", "0::/\n", 400, true},
		{"v1: total_inactive_file likewise", "cache1", "3:memory:/\n", 500, true},
		{"a level the mount does not show is skipped", "v2", "0::/a/gone/deeper\n", 600, true},
		{"a path that is not there at all", "none", "0::/gone\n", 0, false},
		{"no cgroup file", "v2", "", 0, false},
	}
	for _, tt := range tests {
		got, limited := cgroupHeadroom(tt.proc, filepath.Join(root, tt.mount))
		if got != tt.want || limited != tt.limited {
			t.Errorf("%s: got %d, %v; want %d, %v", tt.name, got, limited, tt.want, tt.limited)
		}
	}
}

// A long line below the cap is searched whole, so its matches are exactly those of the regexp on the line, also where they crowd the old piece cuts.
func TestGrep_LongLineIsSearchedWhole(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	for _, filler := range []string{".", "я"} {
		line := []byte(strings.Repeat(filler, 3*pieceBytes/len(filler)+7))
		put := func(at int, text string) {
			at -= at % len(filler) // keep the filler's characters whole
			copy(line[at:], text+strings.Repeat(" ", (len(filler)-len(text)%len(filler))%len(filler)))
		}
		// Runs of a around every place a piece stops reporting or ends, and scattered elsewhere.
		for _, edge := range []int{pieceBytes - grepPieceOverlap, pieceBytes, 2*pieceBytes - grepPieceOverlap, 2 * pieceBytes} {
			for shift := -70_000; shift <= 70_000; shift += 4_999 {
				put(edge+shift, " aaaaa aa")
			}
			put(edge-8, "aaaaaaaaaaaaaaaaaaa")
			put(edge-grepPieceOverlap-6, "aaaaaaaaaaa")
		}
		for at := 1000; at < len(line)-100; at += 37_511 {
			put(at, "aaa Aa a")
		}
		path := filepath.Join(dir, "pieces.txt")
		if err := os.WriteFile(path, append(line, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
		for _, pattern := range []string{"aa", "a", `\baa`, `aa\b`, `\Baa`, "^aa|a$", "(?i)a{2,3}", `a+`, `(a)(a)`, `aa$`} {
			re := regexp.MustCompile(pattern)
			var want []string
			for _, loc := range re.FindAllIndex(line, -1) {
				want = append(want, fmt.Sprintf("1:%d", loc[0]+1))
			}
			_, out, _ := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: pattern, Paths: []string{path}, MatchesOnly: true, MaxMatches: 100_000})
			got := matchPositions(out.Matches)
			if !slices.Equal(got, want) {
				at := 0
				for at < len(got) && at < len(want) && got[at] == want[at] {
					at++
				}
				t.Errorf("filler %q, pattern %q: %d matches, the whole line has %d; first difference at index %d: got %v, want %v",
					filler, pattern, len(got), len(want), at, got[at:min(at+3, len(got))], want[at:min(at+3, len(want))])
			}
		}
	}
}

// A last line of exactly the piece size, with nothing after it, is a whole piece: its end must be searched too.
func TestGrep_LastLineOfExactlyThePieceSize(t *testing.T) {
	lowerGrepLineCap(t)
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "exact.txt")
	if err := os.WriteFile(path, []byte("first\n"+longLineWith(pieceBytes+2, pieceBytes-100, "needle")[:pieceBytes]), 0644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "needle", Paths: []string{path}})
	if len(out.Matches) != 1 || out.Matches[0].Line != 2 || out.Matches[0].Column != pieceBytes-99 {
		t.Errorf("want one match at 2:%d, got %v", pieceBytes-99, matchPositions(out.Matches))
	}
}

// swapOnDone replaces a file the first time the handler asks whether the call was cancelled, which it does between inspecting a file and rewriting it.
type swapOnDone struct {
	context.Context
	swap func()
}

func (c *swapOnDone) Done() <-chan struct{} {
	if c.swap != nil {
		c.swap()
		c.swap = nil
	}
	return nil
}

// What manage_bom inspected is what it must copy: a file replaced in between is not cut or prefixed by the old file's answer.
func TestManageBom_CopiesTheFileItInspected(t *testing.T) {
	const bom = "\xEF\xBB\xBF"
	replace := replaceByRename
	dir := t.TempDir()
	h := NewHandler([]string{dir})

	path := filepath.Join(dir, "strip.txt")
	if err := os.WriteFile(path, []byte(bom+"old text"), 0644); err != nil {
		t.Fatal(err)
	}
	h.bomStrip(&swapOnDone{Context: context.Background(), swap: replace(path, "NEW TEXT")}, path)
	if got, _ := os.ReadFile(path); string(got) != "old text" && string(got) != "NEW TEXT" {
		t.Errorf("strip cut text that is not a BOM: %q", got)
	}

	path = filepath.Join(dir, "add.txt")
	if err := os.WriteFile(path, []byte("old text"), 0644); err != nil {
		t.Fatal(err)
	}
	h.bomAdd(&swapOnDone{Context: context.Background(), swap: replace(path, bom+"NEW TEXT")}, path, "utf-8", []byte(bom))
	if got, _ := os.ReadFile(path); string(got) != bom+"old text" && string(got) != bom+"NEW TEXT" {
		t.Errorf("add left a file with two BOMs or none: %q", got)
	}
}

// read_multiple_files says, like read_text_file, when a file detected as utf-8 from its samples holds other bytes between them.
func TestReadMultipleFiles_WarnsWhenTheFileIsNotTheDetectedUTF8(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "legacy.pas")
	data := bytes.Repeat([]byte("plain ascii line of code;\r\n"), 40_000) // about 1 MB
	copy(data[200_000:], "\xCF\xF0\xE8\xE2\xE5\xF2")                      // cp1251, between the samples
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	clean := filepath.Join(dir, "clean.pas")
	if err := os.WriteFile(clean, []byte("plain ascii\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := h.HandleReadMultipleFiles(context.Background(), nil, ReadMultipleFilesInput{Paths: []string{path, clean}})
	if len(out.Results) != 2 || out.Results[0].Error != "" {
		t.Fatalf("results: %+v", out.Errors)
	}
	if !strings.Contains(out.Results[0].Hint, undetectedLegacyHint) {
		t.Errorf("the file with bytes that are not utf-8 must carry the warning, hint: %q", out.Results[0].Hint)
	}
	if strings.Contains(out.Results[1].Hint, undetectedLegacyHint) {
		t.Errorf("a clean file must not: %q", out.Results[1].Hint)
	}
}

// utf-16 and utf-32 hold every character, so nothing is probed against them; the source is still validated.
func TestConvertScan_UnicodeTargetsAreNotProbed(t *testing.T) {
	for _, target := range []string{"utf-16-le", "utf-16-be", "utf-32-le", "utf-32-be", "gb18030", "utf-8"} {
		if scan := newConvertScan("cp1251", target); scan.encoder != nil || !scan.validate {
			t.Errorf("%s: probed %v, validates %v", target, scan.encoder != nil, scan.validate)
		}
	}
	if newConvertScan("utf-8", "cp1251").encoder == nil {
		t.Error("a single-byte target must be probed")
	}
}

// replaceByRename swaps a file the way every tool here writes: a new file renamed over the old one. Where an open handle blocks that, the old file simply stays.
func replaceByRename(path, content string) func() {
	return func() {
		temp := path + ".new"
		if err := os.WriteFile(temp, []byte(content), 0644); err == nil {
			if os.Rename(temp, path) != nil {
				os.Remove(temp)
			}
		}
	}
}

// With a legacy default encoding, a utf-8 file whose only non-ASCII text lies between the detection samples is still utf-8:
// an edit or a rewrite must not put cp1251 bytes into it.
func TestWrites_UTF8BetweenTheSamplesBeatsTheLegacyDefault(t *testing.T) {
	t.Setenv("MCP_DEFAULT_ENCODING", "cp1251")
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	data := bytes.Repeat([]byte("plain ascii line of code;\n"), 40_000) // about 1 MB
	copy(data, "HEADER\n")
	copy(data[200_000:], "// Привет\n")
	ctx := context.Background()

	edited := filepath.Join(dir, "edited.pas")
	if err := os.WriteFile(edited, data, 0644); err != nil {
		t.Fatal(err)
	}
	res, _, _ := h.HandleEditFile(ctx, nil, EditFileInput{Path: edited, Edits: []EditOperation{{OldText: "HEADER", NewText: "// Здравей"}}})
	got, _ := os.ReadFile(edited)
	if res.IsError || !utf8.Valid(got) || !bytes.Contains(got, []byte("Здравей")) || !bytes.Contains(got, []byte("Привет")) {
		t.Errorf("edit must keep the file utf-8 (valid: %v): %.200s", utf8.Valid(got), extractTextFromResult(res.Content))
	}

	written := filepath.Join(dir, "written.pas")
	if err := os.WriteFile(written, data, 0644); err != nil {
		t.Fatal(err)
	}
	wres, _, _ := h.HandleWriteFile(ctx, nil, WriteFileInput{Path: written, Content: "// Здравей\n"})
	if got, _ := os.ReadFile(written); wres.IsError || string(got) != "// Здравей\n" {
		t.Errorf("a rewrite must keep the file utf-8, got %q: %.200s", got, extractTextFromResult(wres.Content))
	}

	// A file that is ASCII all the way through still takes the default.
	ascii := filepath.Join(dir, "ascii.pas")
	if err := os.WriteFile(ascii, []byte("old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	h.HandleWriteFile(ctx, nil, WriteFileInput{Path: ascii, Content: "Я\n"})
	if got, _ := os.ReadFile(ascii); string(got) != "\xDF\n" {
		t.Errorf("an ASCII file must take the configured cp1251, got %q", got)
	}
}

// manage_line_endings must rewrite the bytes it counted and checked, not whatever is at the path by then.
func TestChangeLineEndings_RewritesTheFileItChecked(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "eol.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	wide := string(utf16Bytes("wide\ntext\n", true, false))
	ctx := &swapOnDone{Context: context.Background(), swap: replaceByRename(path, wide)}
	h.HandleChangeLineEndings(ctx, nil, ChangeLineEndingsInput{Path: path, Style: "crlf"})
	if got, _ := os.ReadFile(path); string(got) != "one\r\ntwo\r\n" && string(got) != wide {
		t.Errorf("the UTF-16 file that took its place was rewritten as 8-bit text: %q", got)
	}
}

// convert_encoding must convert the bytes it detected and took the BOM from.
func TestConvertEncoding_ConvertsTheFileItInspected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "conv.txt")
	if err := os.WriteFile(path, []byte("\xEF\xBB\xBFold text"), 0644); err != nil {
		t.Fatal(err)
	}
	f, info, err := openRegular(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	source, bom, errMsg := convertSource(context.Background(), f, info.Size(), path, ConvertEncodingInput{From: "utf-8"})
	if errMsg != "" || !bom.HasBOM {
		t.Fatalf("source: %s, bom %+v", errMsg, bom)
	}
	replaceByRename(path, "NEW TEXT")()
	var out bytes.Buffer
	if _, err := convertStream(f, path, encoding.BOMSize(bom.Type), source, "cp1251", nil, &out, false); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "old text" && got != "NEW TEXT" {
		t.Errorf("the BOM of one file was cut from another: %q", got)
	}
}

// asciiWithIsland is just under 1 MiB of ASCII lines, so a read returns it whole, with island written at 200 KB: between the three samples detection reads first.
func asciiWithIsland(island []byte) []byte {
	data := bytes.Repeat([]byte("plain ascii line of code;\r\n"), 38_000)
	copy(data, "HEADER\r\n")
	copy(data[200_000-200_000%27:], island)
	return data
}

// Samples that hold only ASCII decide nothing: the whole file is looked at before an encoding is chosen, by every tool, so they agree.
func TestDetection_ASCIISamplesDoNotDecide(t *testing.T) {
	cyrillic, _ := charmap.Windows1251.NewEncoder().Bytes([]byte(strings.Repeat("// Привет, это комментарий на русском языке\r\n", 20)))
	jis := bytes.Repeat([]byte("// \x1b$BF|K\\8l\x1b(B text\r\n"), 20) // 日本語 in ISO-2022-JP
	utf := []byte(strings.Repeat("// Привет, это комментарий на русском языке\r\n", 20))
	tests := []struct {
		name, fallback string
		island         []byte
		want, seen     string // encoding, and text a read must show
		added          string // what an edit adds, and its bytes in want
		addedBytes     string
	}{
		{"cp1251, default utf-8", "", cyrillic, "windows-1251", "Привет", "Здравей", "\xC7\xE4\xF0\xE0\xE2\xE5\xE9"},
		{"cp1251, default cp1251", "cp1251", cyrillic, "windows-1251", "Привет", "Здравей", "\xC7\xE4\xF0\xE0\xE2\xE5\xE9"},
		{"iso-2022-jp", "", jis, "iso-2022-jp", "日本語", "語日", "\x1b$B8lF|"},
		{"utf-8, default cp1251", "cp1251", utf, "utf-8", "Привет", "Здравей", "Здравей"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.fallback != "" {
				t.Setenv("MCP_DEFAULT_ENCODING", tt.fallback)
			}
			dir := t.TempDir()
			h := NewHandler([]string{dir})
			ctx := context.Background()
			path := filepath.Join(dir, "legacy.pas")
			if err := os.WriteFile(path, asciiWithIsland(tt.island), 0644); err != nil {
				t.Fatal(err)
			}

			_, read, _ := h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path})
			if read.DetectedEncoding != tt.want || !strings.Contains(read.Content, tt.seen) || !utf8.ValidString(read.Content) {
				t.Errorf("read: detected %q, shows the text: %v", read.DetectedEncoding, strings.Contains(read.Content, tt.seen))
			}
			_, many, _ := h.HandleReadMultipleFiles(ctx, nil, ReadMultipleFilesInput{Paths: []string{path}})
			if len(many.Results) != 1 || !strings.Contains(many.Results[0].Content, tt.seen) {
				t.Errorf("read_multiple does not show the text")
			}
			_, found, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: tt.seen, Paths: []string{path}, MaxMatches: 1})
			if len(found.Matches) != 1 {
				t.Errorf("grep does not find the text")
			}

			res, _, _ := h.HandleEditFile(ctx, nil, EditFileInput{Path: path, Edits: []EditOperation{{OldText: "HEADER", NewText: "// " + tt.added}}})
			got, _ := os.ReadFile(path)
			if res.IsError || !bytes.Contains(got, []byte(tt.addedBytes)) || !bytes.Contains(got, tt.island) {
				t.Errorf("edit must write %s and leave the rest alone: %.200s; head %q", tt.want, extractTextFromResult(res.Content), got[:min(len(got), 24)])
			}

			copyPath := filepath.Join(dir, "written.pas")
			if err := os.WriteFile(copyPath, asciiWithIsland(tt.island), 0644); err != nil {
				t.Fatal(err)
			}
			wres, _, _ := h.HandleWriteFile(ctx, nil, WriteFileInput{Path: copyPath, Content: tt.added})
			if got, _ := os.ReadFile(copyPath); wres.IsError || string(got) != tt.addedBytes && !strings.HasPrefix(string(got), tt.addedBytes) {
				t.Errorf("write must keep %s: %q %.200s", tt.want, got, extractTextFromResult(wres.Content))
			}
		})
	}
}

// Leading context is built for the matches that are returned, not for the ones offset skips, and a context line is one string however many matches show it.
func TestGrep_ContextIsBuiltOnlyForTheReturnedPage(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "dense.log")
	var text strings.Builder
	for i := 1; i <= 20_000; i++ {
		fmt.Fprintf(&text, "match %06d %s\n", i, strings.Repeat("x", 100))
	}
	if err := os.WriteFile(path, []byte(text.String()), 0644); err != nil {
		t.Fatal(err)
	}
	var out GrepOutput
	allocated := allocatedBy(func() {
		_, out, _ = h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "match", Paths: []string{path}, Offset: 5000, MaxMatches: 10, ContextBefore: 1000})
	})
	if len(out.Matches) != 10 || out.Matches[0].Line != 5001 || len(out.Matches[0].Before) != 1000 ||
		!strings.HasPrefix(out.Matches[0].Before[0], "match 004001") || !strings.HasPrefix(out.Matches[9].Before[999], "match 005009") {
		t.Fatalf("want lines 5001-5010 with 1000 lines before each, got %d matches from line %d", len(out.Matches), out.Matches[0].Line)
	}
	// The old way: 5011 matches, each with its own 1000 strings of 114 bytes.
	if !raceBuild && allocated > 32<<20 {
		t.Errorf("allocated %d MB for a page of 10 matches", allocated>>20)
	}
}

// Trailing context likewise: only for the returned page, also where it runs into the end of the file or into the next match.
func TestGrep_TrailingContextIsBuiltOnlyForTheReturnedPage(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "dense.log")
	var text strings.Builder
	for i := 1; i <= 20_000; i++ {
		fmt.Fprintf(&text, "match %06d %s\n", i, strings.Repeat("x", 100))
	}
	if err := os.WriteFile(path, []byte(text.String()), 0644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var out GrepOutput
	allocated := allocatedBy(func() {
		_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "match", Paths: []string{path}, Offset: 5000, MaxMatches: 10, ContextAfter: 1000})
	})
	if len(out.Matches) != 10 || out.Matches[0].Line != 5001 || len(out.Matches[9].After) != 1000 ||
		!strings.HasPrefix(out.Matches[0].After[0], "match 005002") || !strings.HasPrefix(out.Matches[9].After[999], "match 006010") {
		t.Fatalf("want lines 5001-5010 with 1000 lines after each, got %d matches from line %d", len(out.Matches), out.Matches[0].Line)
	}
	if !raceBuild && allocated > 32<<20 {
		t.Errorf("allocated %d MB for a page of 10 matches", allocated>>20)
	}

	// The end of the file, both kinds of context at once, and a context size no line number can hold.
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "match 019999", Paths: []string{path}, ContextBefore: 2, ContextAfter: math.MaxInt})
	if len(out.Matches) != 1 || len(out.Matches[0].After) != 1 || !strings.HasPrefix(out.Matches[0].After[0], "match 020000") ||
		len(out.Matches[0].Before) != 2 || !strings.HasPrefix(out.Matches[0].Before[0], "match 019997") {
		t.Errorf("at the end of the file: %+v", out.Matches)
	}
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "match 00000[15]", Paths: []string{path}, ContextAfter: 2})
	if len(out.Matches) != 2 || len(out.Matches[0].After) != 2 || len(out.Matches[1].After) != 2 || !strings.HasPrefix(out.Matches[1].After[1], "match 000007") {
		t.Errorf("two matches apart: %+v", out.Matches)
	}
}

// cancelAfterFirstCheck passes the check a handler makes before it stages a rewrite, and is cancelled from then on.
type cancelAfterFirstCheck struct {
	context.Context
	cancel func()
}

func (c *cancelAfterFirstCheck) Done() <-chan struct{} {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
		return nil
	}
	return c.Context.Done()
}

// A rewrite cancelled while it is being staged is not committed.
func TestStreamedRewrites_CancelledWhileStagingLeaveTheFile(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	cancelling := func() context.Context {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		return &cancelAfterFirstCheck{Context: ctx, cancel: cancel}
	}
	check := func(name, original string, run func(path string) *mcp.CallToolResult) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(original), 0644); err != nil {
			t.Fatal(err)
		}
		res := run(path)
		if got, _ := os.ReadFile(path); string(got) != original || !res.IsError {
			t.Errorf("%s: a cancelled rewrite went through: %q (error result: %v)", name, got, res.IsError)
		}
		if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
			t.Errorf("%s: temp files left behind: %v", name, leftovers)
		}
	}
	check("strip.txt", "\xEF\xBB\xBFtext", func(path string) *mcp.CallToolResult {
		res, _, _ := h.bomStrip(cancelling(), path)
		return res
	})
	check("add.txt", "text", func(path string) *mcp.CallToolResult {
		res, _, _ := h.bomAdd(cancelling(), path, "utf-8", []byte("\xEF\xBB\xBF"))
		return res
	})
	check("eol.txt", "one\ntwo\n", func(path string) *mcp.CallToolResult {
		res, _, _ := h.HandleChangeLineEndings(cancelling(), nil, ChangeLineEndingsInput{Path: path, Style: "crlf"})
		return res
	})
}

// A page of a large file whose one line is itself too large is answered with a preview, without first holding the line up to the limit.
func TestReadTextFile_HugeLineInAPageIsNotHeldToTheLimit(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	h.wholeReadLimit = 16 << 20
	path := filepath.Join(dir, "huge-line.txt")
	pageLine := strings.Repeat("y", 1023) + "\n"
	data := "first\n" + strings.Repeat("x", 30<<20) + "\n" + strings.Repeat(pageLine, 6<<10) + "last\n"
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	offset, limit := 2, 1
	var out ReadTextFileOutput
	allocated := allocatedBy(func() {
		_, out, _ = h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path, Offset: &offset, Limit: &limit})
	})
	if !out.Truncated || out.StartLine != 2 || out.NextOffset != 3 || !strings.HasPrefix(out.Content, strings.Repeat("x", firstPartBytes)+"\n\n[TRUNCATED inside line 2") {
		t.Fatalf("want a preview of line 2: truncated %v, start %d, next %d, %d bytes", out.Truncated, out.StartLine, out.NextOffset, len(out.Content))
	}
	// Up to a quarter of the limit is held while the page is measured, and the buffer doubles its way there.
	if allocated > 32<<20 {
		t.Errorf("allocated %d MB for a 100 KB preview", allocated>>20)
	}

	// A page that does fit under the limit still comes back whole, however large.
	offset, limit = 3, 6<<10
	_, out, _ = h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path, Offset: &offset, Limit: &limit})
	if out.Truncated || out.Content != strings.Repeat(pageLine, 6<<10) || out.StartLine != 3 || out.EndLine != 2+6<<10 || out.TotalLines != 3+6<<10 {
		t.Errorf("a 6 MB page must come back whole: truncated %v, %d bytes, lines %d-%d of %d", out.Truncated, len(out.Content), out.StartLine, out.EndLine, out.TotalLines)
	}
}

// A match shown from a later piece of a line past the cap is marked as cut on the side where the line goes on.
func TestGrep_PieceTextIsMarkedWhereTheLineGoesOn(t *testing.T) {
	lowerGrepLineCap(t)
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "long.txt")
	line := strings.Repeat("ab ", 1000) + "NEEDLE" // 3006 bytes: shorter than a returned line may be
	long := longLineWith(3*pieceBytes, pieceBytes-grepPieceOverlap+30, "NEEDLE")
	if err := os.WriteFile(path, []byte(line+"\n"+long+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "NEEDLE", Paths: []string{path}})
	if len(out.Matches) != 2 {
		t.Fatalf("want 2 matches, got %d", len(out.Matches))
	}
	if text := out.Matches[0].Text; strings.Contains(text, "…") {
		t.Errorf("a short whole line has no cut marks: %.20q", text)
	}
	if text := out.Matches[1].Text; !strings.HasPrefix(text, "…") || !strings.HasSuffix(text, "…") || !strings.Contains(text, "NEEDLE") {
		t.Errorf("the line goes on both sides of what is shown: starts %.12q, ends %.12q", text, text[len(text)-12:])
	}
}

// Adding a BOM rewrites the file, so its bytes must be what they are converted as.
func TestConvertEncoding_UTF8ToUTF8WithABOMValidatesTheSource(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "legacy.txt")
	legacy := []byte("ok\n\xCF\xF0\xE8\xE2\xE5\xF2\n") // cp1251
	if err := os.WriteFile(path, legacy, 0644); err != nil {
		t.Fatal(err)
	}
	res, _, _ := h.HandleConvertEncoding(context.Background(), nil, ConvertEncodingInput{Path: path, From: "utf-8", To: "utf-8", BOM: "always"})
	if got, _ := os.ReadFile(path); !res.IsError || !bytes.Equal(got, legacy) {
		t.Errorf("a file that is not utf-8 got a utf-8 BOM: %q, %s", got, extractTextFromResult(res.Content))
	}
	// Real utf-8 still gets its BOM.
	if err := os.WriteFile(path, []byte("Привет\n"), 0644); err != nil {
		t.Fatal(err)
	}
	res, _, _ = h.HandleConvertEncoding(context.Background(), nil, ConvertEncodingInput{Path: path, From: "utf-8", To: "utf-8", BOM: "always"})
	if got, _ := os.ReadFile(path); res.IsError || string(got) != "\xEF\xBB\xBFПривет\n" {
		t.Errorf("valid utf-8 must get the BOM: %q", got)
	}
}

// A context as large as the offset: each match adds only the lines that arrived since the last one, and still gets all of them.
func TestGrep_LargeContextAndOffset(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "dense.log")
	const lines = 100_000
	var text strings.Builder
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&text, "match %06d\n", i)
	}
	if err := os.WriteFile(path, []byte(text.String()), 0644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "match", Paths: []string{path}, Offset: lines - 10, MaxMatches: 10, ContextBefore: lines})
	if len(out.Matches) != 10 || len(out.Matches[9].Before) != lines-1 || out.Matches[9].Before[0] != "match 000001" {
		t.Fatalf("want the last 10 lines with everything before them, got %d matches", len(out.Matches))
	}
	if out.Matches[0].Line != lines-9 || len(out.Matches[0].Before) != lines-10 || out.Matches[0].Before[lines-11] != fmt.Sprintf("match %06d", lines-10) {
		t.Errorf("first match: line %d with %d lines before it", out.Matches[0].Line, len(out.Matches[0].Before))
	}
}

// An edit is refused for memory only when the text and its edited copy cannot fit; under the comfortable estimate it goes ahead and says so.
func TestEditFile_RefusesOnlyBelowTheUnavoidableMinimum(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "big.txt")
	data := []byte("HEADER\n" + strings.Repeat("a line of text with a token in it\n", largeFileFrom/34+1))
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	size := uint64(len(data))
	run := func(free uint64, edit EditOperation) (bool, string) {
		t.Cleanup(func() { availableMemory = systemAvailableMemory })
		availableMemory = func() (uint64, bool) { return free, true }
		res, _, _ := h.HandleEditFile(context.Background(), nil, EditFileInput{Path: path, DryRun: true, Edits: []EditOperation{edit}})
		text := extractTextFromResult(res.Content)
		return res.IsError, text[max(len(text)-400, 0):]
	}
	small := EditOperation{OldText: "HEADER", NewText: "first"}
	// Twice the text fits in 2.2 times its size, though the comfortable estimate is 2.5.
	if isErr, text := run(size*22/10, small); isErr || !strings.Contains(text, "MB are free") {
		t.Errorf("an edit that fits must go ahead with the warning, got: %s", text)
	}
	if isErr, text := run(size*19/10, small); !isErr || !strings.Contains(text, "out of memory") {
		t.Errorf("less than twice the text cannot fit, got: %s", text)
	}
	// replaceAll that makes the text several times larger: the edited copy alone is past what is free.
	growing := EditOperation{OldText: "token", NewText: strings.Repeat("TOKEN", 20), ReplaceAll: true}
	if isErr, text := run(size*3, growing); !isErr || !strings.Contains(text, "out of memory") || !strings.Contains(text, "NOTHING was changed") {
		t.Errorf("an edit that grows the text past the free memory must be refused before it is applied, got: %s", text)
	}
}

// filesSearched counts files that were opened, not paths that turned out not to be readable files.
func TestGrep_FilesSearchedCountsOpenedFiles(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	real := filepath.Join(dir, "real.txt")
	if err := os.WriteFile(real, []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// A directory stands in for a FIFO: openRegular turns both away.
	out := h.searchFiles(context.Background(), []string{dir, filepath.Join(dir, "gone.txt"), real}, grepOptions{re: regexp.MustCompile("needle"), mode: outputModeContent, perFileLimit: 10}, 10, 0)
	if out.FilesSearched != 1 || len(out.Matches) != 1 {
		t.Errorf("filesSearched = %d with %d matches, want 1 and 1", out.FilesSearched, len(out.Matches))
	}
}

// Detecting line endings counts them; only the lines of the minority style are kept, and only the first of those.
func TestDetectLineEndings_CountsWithoutARecordPerLine(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "lines.txt")
	const lines = 4 << 20
	if err := os.WriteFile(path, bytes.Repeat([]byte("x\n"), lines), 0644); err != nil {
		t.Fatal(err)
	}
	var out DetectLineEndingsOutput
	allocated := allocatedBy(func() {
		_, out, _ = h.HandleDetectLineEndings(context.Background(), nil, DetectLineEndingsInput{Path: path})
	})
	if out.Style != LineEndingLF || out.TotalLines != lines || len(out.InconsistentLines) != 0 {
		t.Fatalf("got %s, %d lines, %d inconsistent", out.Style, out.TotalLines, len(out.InconsistentLines))
	}
	// A record per newline was 16 bytes each, and the slice doubled its way there.
	if allocated > 4<<20 {
		t.Errorf("allocated %d MB to count the line endings of an 8 MB file", allocated>>20)
	}
}

// detect_encoding without a mode answers what the next read will decode with, also when the samples hold only ASCII.
func TestDetectEncoding_DefaultModeIsTheDetectionTheToolsUse(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "island.pas")
	cyrillic, _ := charmap.Windows1251.NewEncoder().Bytes([]byte(strings.Repeat("// Привет, это комментарий на русском языке\r\n", 20)))
	if err := os.WriteFile(path, asciiWithIsland(cyrillic), 0644); err != nil {
		t.Fatal(err)
	}
	_, read, _ := h.HandleReadTextFile(context.Background(), nil, ReadTextFileInput{Path: path})
	_, detected, _ := h.HandleDetectEncoding(context.Background(), nil, DetectEncodingInput{Path: path})
	if read.DetectedEncoding != "windows-1251" || detected.Encoding != read.DetectedEncoding {
		t.Errorf("detect_encoding says %q, read_text_file decoded as %q", detected.Encoding, read.DetectedEncoding)
	}
	// The explicit mode still means the samples and nothing else.
	if _, sampled, _ := h.HandleDetectEncoding(context.Background(), nil, DetectEncodingInput{Path: path, Mode: "sample"}); sampled.Encoding == "windows-1251" {
		t.Errorf("mode=sample must look at the samples only, got %q", sampled.Encoding)
	}
}

// A mixed file lists the first lines of its minority style and counts the rest.
func TestDetectLineEndings_ListsTheFirstInconsistentLinesAndCountsTheRest(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "mixed.txt")
	const pairs = maxInconsistentLines + 500
	if err := os.WriteFile(path, []byte(strings.Repeat("a\r\nb\r\nc\n", pairs)), 0644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := h.HandleManageLineEndings(context.Background(), nil, ManageLineEndingsInput{Path: path, Action: "detect"})
	if out.Style != LineEndingMixed || out.TotalLines != 3*pairs || len(out.InconsistentLines) != maxInconsistentLines ||
		out.InconsistentLines[0] != 3 || out.InconsistentLines[maxInconsistentLines-1] != 3*maxInconsistentLines || out.InconsistentLinesOmitted != 500 {
		t.Errorf("got %s, %d lines, %d listed, %d omitted", out.Style, out.TotalLines, len(out.InconsistentLines), out.InconsistentLinesOmitted)
	}
}

// The candidates of the default mode are ranked from the bytes that decided, not from ASCII samples that say utf-8.
func TestDetectEncoding_DefaultModeRanksTheBytesWithEvidence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "island.pas")
	cyrillic, _ := charmap.Windows1251.NewEncoder().Bytes([]byte(strings.Repeat("// Привет, это комментарий на русском языке\r\n", 20)))
	if err := os.WriteFile(path, asciiWithIsland(cyrillic), 0644); err != nil {
		t.Fatal(err)
	}
	forUse := detectionCandidates(context.Background(), path, "")
	if len(forUse) == 0 || forUse[0].Charset != "windows-1251" {
		t.Errorf("default mode ranked %v, want windows-1251 first", forUse)
	}
	if sampled := detectionCandidates(context.Background(), path, "sample"); len(sampled) > 0 && sampled[0].Charset == "windows-1251" {
		t.Errorf("mode=sample ranks the samples only, got %v", sampled)
	}
}

// The whole-file pass of the detection stops when the request is cancelled.
func TestDetection_WholeFilePassStopsOnCancel(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "island.pas")
	cyrillic, _ := charmap.Windows1251.NewEncoder().Bytes([]byte(strings.Repeat("// Привет, это комментарий на русском языке\r\n", 20)))
	if err := os.WriteFile(path, asciiWithIsland(cyrillic), 0644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := encoding.DetectForUse(ctx, path); err != context.Canceled {
		t.Errorf("DetectForUse: got %v, want context.Canceled", err)
	}
	if res, _, _ := h.HandleDetectEncoding(ctx, nil, DetectEncodingInput{Path: path}); !res.IsError {
		t.Error("detect_encoding answered on a cancelled request")
	}
	if res, _, _ := h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: path}); !res.IsError {
		t.Error("read_text_file answered on a cancelled request")
	}
}

// A cancelled detection must not turn into a write in the default encoding.
func TestEditFile_CancelledDetectionChangesNothing(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "island.pas")
	cyrillic, _ := charmap.Windows1251.NewEncoder().Bytes([]byte(strings.Repeat("// Привет, это комментарий на русском языке\r\n", 20)))
	data := asciiWithIsland(cyrillic)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, _, _ := h.HandleEditFile(ctx, nil, EditFileInput{Path: path, Edits: []EditOperation{{OldText: "HEADER", NewText: "first"}}})
	if got, _ := os.ReadFile(path); !res.IsError || !bytes.Equal(got, data) {
		t.Errorf("a cancelled edit must fail and leave the file alone: %s", extractTextFromResult(res.Content))
	}
}
