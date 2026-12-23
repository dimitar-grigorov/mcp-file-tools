// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/filesystem"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/textstream"
)

// Shared by every tool that reads file content: one streamed pass instead of the file in memory.

var openRegular = filesystem.OpenRegular

func binaryFileError(path, encodingName string) error {
	return fmt.Errorf("%s %w: it has NUL characters in its first 8 KB read as %s. If it is UTF-16 or UTF-32 text without a BOM, pass encoding",
		path, ErrBinaryFile, encodingName)
}

// wholeReadLimit is the file size up to which a read without offset or limit returns the whole text, as the built-in Read; fixed, because what a model can take does not depend on the machine.
const wholeReadLimit = 1 << 20

// firstPartBytes is what a read hands back of a text too large to return whole: about what a model takes in one result (25k tokens).
const firstPartBytes = 100_000

// headCapture keeps the first bytes written to it, for the BOM.
type headCapture struct{ buf []byte }

func (h *headCapture) Write(p []byte) (int, error) {
	if room := 4 - len(h.buf); room > 0 {
		h.buf = append(h.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// readRange is what one read keeps of the file.
type readRange struct {
	offset, limit *int // 1-indexed first line and line count; nil or non-positive means unset
	paged         bool
	maxCharacters int   // 0 = unlimited; the text is collected a little past it so the caller can cut and say so
	lineNumbers   bool  // prefix every kept line with "N<tab>"
	maxBytes      int64 // on a file larger than this, text kept past it is cut back to its first part
	sniffBinary   bool  // stop at a file whose decoded head holds a NUL; off when the caller named the encoding
	retain        bool  // set by readTextStream for its own second pass: the page is known to fit, so hold all of it
}

// textRead is everything a read reports, gathered in one pass over the file.
type textRead struct {
	content     string
	totalLines  int
	startLine   int
	endLine     int
	hash        string // short sha256 of the raw bytes, BOM included
	lineEndings LineEndingInfo
	bom         bomInfo
	validUTF8   bool // of the raw bytes; only set for a utf-8 read
	nonASCII    bool // the same
	size        int64
	firstPart   bool // the text was too large to return, so content is its first part and endLine says where it stops
	cutInLine   bool // firstPart, and even the first line was too long to keep whole
}

// readTextStream decodes path once, keeping only the lines rng selects; the hash, line count and line-ending counts still cover the whole file.
func readTextStream(path string, enc encodingResult, rng readRange) (textRead, error) {
	f, info, err := openRegular(path)
	if err != nil {
		return textRead{}, err
	}
	defer f.Close()

	hasher := sha256.New()
	head := &headCapture{}
	validator := &textstream.UTF8Validator{}
	raw := []io.Writer{hasher, head}
	if encoding.IsUTF8(enc.name) {
		raw = append(raw, validator)
	}
	br, err := textstream.NewReader(io.TeeReader(f, io.MultiWriter(raw...)), enc.name)
	if err != nil {
		return textRead{}, err
	}
	if rng.sniffBinary && textstream.HasNUL(textstream.Head(br)) {
		return textRead{}, binaryFileError(path, enc.name)
	}
	// Files up to the threshold come back whole, as they always did; only a larger one is cut to its first part.
	capped := info.Size() > rng.maxBytes
	// A whole read of such a file is cut as soon as the first part is in hand; a page only if it is itself too large.
	eager := capped && !rng.paged && rng.maxCharacters == 0
	fitLen, fitLines := 0, 0 // the kept text up to the last whole line inside firstPartBytes
	// A large page of such a file may turn out too large to return. Past holdBytes it is only measured, not held:
	// if it is cut, the first part is in hand; if it fits after all, a second pass fetches it.
	holdBytes := max(min(int64(4<<20), rng.maxBytes/4), 2*firstPartBytes)
	measuring := false
	pageBytes := int64(0) // size of the selected text so far, held or not

	startIdx := 0
	if rng.offset != nil && *rng.offset > 1 {
		startIdx = *rng.offset - 1
	}
	endIdx := math.MaxInt
	if rng.limit != nil && *rng.limit > 0 && startIdx <= math.MaxInt-*rng.limit {
		endIdx = startIdx + *rng.limit
	}

	var kept strings.Builder
	if !rng.paged && rng.maxCharacters == 0 && info.Size() <= rng.maxBytes {
		kept.Grow(int(info.Size()))
	}
	collecting := true
	counted, runes := 0, 0 // bytes of kept already counted into runes

	out := textRead{size: info.Size()}
	lineIdx := 0
	atLineStart := true
	var prev byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(frag) > 0 {
			if collecting && lineIdx >= startIdx && lineIdx < endIdx {
				prefix := ""
				if atLineStart && rng.lineNumbers {
					prefix = strconv.Itoa(lineIdx+1) + "\t"
				}
				pageBytes += int64(len(prefix) + len(frag))
				if !measuring {
					kept.WriteString(prefix)
					kept.Write(frag)
				}
				if capped && !measuring && frag[len(frag)-1] == '\n' && kept.Len() <= firstPartBytes {
					fitLen, fitLines = kept.Len(), lineIdx+1-startIdx
				}
				if capped && (pageBytes > rng.maxBytes || (eager && kept.Len() > firstPartBytes)) {
					// Too much to hand to any caller: keep the first part and read on only for the totals.
					out.firstPart, collecting = true, false
					part := kept.String()[:fitLen]
					if fitLen == 0 {
						part = kept.String()[:firstPartBytes]
						part = part[:len(part)-partialRuneTail(part)]
						out.cutInLine = true
					}
					out.content = strings.Clone(part)
					kept.Reset()
				} else if capped && !rng.retain && rng.maxCharacters == 0 && pageBytes > holdBytes {
					measuring = true
				}
				if collecting && rng.maxCharacters > 0 {
					// Count up to the last whole rune only, so a rune split by the buffer is not counted twice.
					s := kept.String()
					end := len(s) - partialRuneTail(s)
					runes += utf8.RuneCountInString(s[counted:end])
					counted = end
					collecting = runes <= rng.maxCharacters
				}
			}
			last := frag[len(frag)-1]
			if last == '\n' {
				if (len(frag) > 1 && frag[len(frag)-2] == '\r') || (len(frag) == 1 && prev == '\r') {
					out.lineEndings.CRLFCount++
				} else {
					out.lineEndings.LFCount++
				}
				lineIdx++
			}
			atLineStart = last == '\n'
			prev = last
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return textRead{}, err
		}
	}

	if measuring && !out.firstPart {
		rng.retain = true
		return readTextStream(path, enc, rng)
	}

	out.totalLines = lineIdx
	if !atLineStart {
		out.totalLines++ // last line has no terminator
	}
	out.lineEndings.Style = determineStyle(out.lineEndings.CRLFCount, out.lineEndings.LFCount)
	out.hash = hex.EncodeToString(hasher.Sum(nil)[:contentHashBytes])
	_, out.bom = splitBOM(head.buf)
	out.validUTF8, out.nonASCII = validator.Valid(), validator.NonASCII()
	if !out.firstPart {
		out.content = kept.String()
	}

	switch {
	case out.firstPart:
		out.startLine, out.endLine = startIdx+1, startIdx+max(fitLines, 1)
	case !rng.paged:
		out.startLine, out.endLine = 1, out.totalLines
	case out.totalLines == 0:
		out.startLine, out.endLine = 1, 0
	case startIdx >= out.totalLines:
		out.startLine, out.endLine = out.totalLines+1, out.totalLines // past the end
	default:
		out.startLine, out.endLine = startIdx+1, min(endIdx, out.totalLines)
	}
	return out, nil
}

// partialRuneTail is the length of an incomplete UTF-8 sequence at the end of s.
func partialRuneTail(s string) int {
	for i := 1; i <= len(s) && i < utf8.UTFMax; i++ {
		if utf8.RuneStart(s[len(s)-i]) {
			if !utf8.FullRuneInString(s[len(s)-i:]) {
				return i
			}
			return 0
		}
	}
	return 0
}

// fileIsValidUTF8 streams path through the validator; an unreadable file counts as valid, as there is nothing to protect.
func fileIsValidUTF8(path string) bool {
	f, _, err := openRegular(path)
	if err != nil {
		return true
	}
	defer f.Close()
	validator := &textstream.UTF8Validator{}
	if _, err := io.Copy(validator, f); err != nil {
		return true
	}
	return validator.Valid()
}

// fileHasNonASCII reports a byte outside ASCII; an unreadable file has none.
func fileHasNonASCII(path string) bool {
	f, _, err := openRegular(path)
	if err != nil {
		return false
	}
	defer f.Close()
	validator := &textstream.UTF8Validator{}
	_, _ = io.Copy(validator, f)
	return validator.NonASCII()
}
