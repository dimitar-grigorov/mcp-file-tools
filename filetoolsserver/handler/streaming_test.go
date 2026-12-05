// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/config"
	"golang.org/x/text/encoding/charmap"
)

// The tests here pin that a tool's memory follows what it returns, not the size of the file.

const (
	bigFileSize = 32 << 20
	// A handler that loads the file allocates at least its size. A streaming one allocates buffers and what detection needs for its samples.
	streamAllocBound = bigFileSize / 2
)

// smallThresholdHandler returns files whole only up to 1 MB, so the big fixtures are well past that.
func smallThresholdHandler(dir string) *Handler {
	h := NewHandler([]string{dir}, WithConfig(&config.Config{DefaultEncoding: "utf-8"}))
	h.wholeReadLimit = 1 << 20
	return h
}

// writeBigCP1251 writes about bigFileSize of CRLF Pascal-like lines in cp1251 and returns the path, the bytes and the line count.
func writeBigCP1251(t *testing.T, dir string) (string, []byte, int) {
	t.Helper()
	enc := charmap.Windows1251.NewEncoder()
	var buf bytes.Buffer
	buf.Grow(bigFileSize + 128)
	lines := 0
	for ; buf.Len() < bigFileSize; lines++ {
		line, err := enc.Bytes(fmt.Appendf(nil, "  // Коментар %d: procedure DoThing%d(const Value: Integer);\r\n", lines+1, lines+1))
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(line)
	}
	path := filepath.Join(dir, "big.pas")
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return path, buf.Bytes(), lines
}

// allocatedBy returns the bytes fn allocated in total, which a whole-file load cannot hide the way a peak can.
func allocatedBy(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func assertStreamed(t *testing.T, what string, allocated uint64) {
	t.Helper()
	if allocated > streamAllocBound {
		t.Errorf("%s allocated %d bytes on a %d-byte file; it must stream (bound %d)", what, allocated, bigFileSize, streamAllocBound)
	}
}

func TestReadTextFile_PagedReadOfLargeFileStreams(t *testing.T) {
	dir := t.TempDir()
	h := smallThresholdHandler(dir)
	path, data, lines := writeBigCP1251(t, dir)
	offset, limit := lines-1, 2

	var out ReadTextFileOutput
	allocated := allocatedBy(func() {
		res, o, err := h.HandleReadTextFile(context.Background(), nil, ReadTextFileInput{Path: path, Offset: &offset, Limit: &limit})
		if err != nil || res.IsError {
			t.Fatalf("read failed: %v %s", err, extractTextFromResult(res.Content))
		}
		out = o
	})
	assertStreamed(t, "a two-line read", allocated)

	want := fmt.Sprintf("  // Коментар %d: procedure DoThing%d(const Value: Integer);\r\n", lines-1, lines-1) +
		fmt.Sprintf("  // Коментар %d: procedure DoThing%d(const Value: Integer);\r\n", lines, lines)
	if out.Content != want {
		t.Errorf("Content = %q, want %q", out.Content, want)
	}
	if out.TotalLines != lines || out.StartLine != lines-1 || out.EndLine != lines {
		t.Errorf("TotalLines %d, StartLine %d, EndLine %d; want %d, %d, %d", out.TotalLines, out.StartLine, out.EndLine, lines, lines-1, lines)
	}
	// The hash still covers the whole file, as TOOLS.md promises for a paged read.
	if out.ContentHash != contentHash(data) {
		t.Errorf("ContentHash = %s, want the hash of the whole file %s", out.ContentHash, contentHash(data))
	}
	if out.FileSizeBytes != int64(len(data)) || out.DetectedEncoding != "windows-1251" {
		t.Errorf("FileSizeBytes %d, DetectedEncoding %q", out.FileSizeBytes, out.DetectedEncoding)
	}
}

func TestReadTextFile_MaxCharactersMatchesWholeFileCount(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "long.txt")
	// One line far longer than the read buffer, so runes straddle its edges.
	text := strings.Repeat("я🌍", 60_000)
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	for _, maxChars := range []int{1, 65_535, 119_999, 120_000, 120_001} {
		_, out, _ := h.HandleReadTextFile(context.Background(), nil, ReadTextFileInput{Path: path, MaxCharacters: &maxChars})
		wantTruncated := maxChars < 120_000
		if out.Truncated != wantTruncated {
			t.Errorf("maxCharacters %d: Truncated = %v, want %v", maxChars, out.Truncated, wantTruncated)
		}
		kept, _, _ := strings.Cut(out.Content, "\n\n[TRUNCATED")
		if want := string([]rune(text)[:min(maxChars, 120_000)]); kept != want {
			t.Errorf("maxCharacters %d: kept %d bytes, want %d", maxChars, len(kept), len(want))
		}
	}
}

func TestGrep_LargeFileStreams(t *testing.T) {
	dir := t.TempDir()
	h := smallThresholdHandler(dir)
	path, _, lines := writeBigCP1251(t, dir)
	pattern := fmt.Sprintf(`Коментар %d:`, lines)

	var out GrepOutput
	allocated := allocatedBy(func() {
		res, o, err := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: pattern, Paths: []string{path}, ContextBefore: 1})
		if err != nil || res.IsError {
			t.Fatalf("grep failed: %v %s", err, extractTextFromResult(res.Content))
		}
		out = o
	})
	if !raceBuild {
		assertStreamed(t, "grep", allocated)
	}

	if len(out.Matches) != 1 {
		t.Fatalf("expected the one match on the last line, got %d", len(out.Matches))
	}
	m := out.Matches[0]
	if m.Line != lines || m.Encoding != "windows-1251" || len(m.Before) != 1 || !strings.Contains(m.Before[0], fmt.Sprintf("Коментар %d:", lines-1)) {
		t.Errorf("match = line %d, encoding %q, before %q", m.Line, m.Encoding, m.Before)
	}
}

func TestGrep_SkipsBinaryWithoutReadingIt(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	// A database-like file: NULs up front, the search text far behind them.
	binary := make([]byte, bigFileSize)
	for i := range binary {
		binary[i] = byte(i * 31)
	}
	copy(binary[len(binary)-64:], "needle in the binary")
	if err := os.WriteFile(filepath.Join(dir, "data.fdb"), binary, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("a needle in text\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var out GrepOutput
	allocated := allocatedBy(func() {
		_, out, _ = h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "needle", Paths: []string{dir}})
	})
	assertStreamed(t, "grep over a binary", allocated)
	if len(out.Matches) != 1 || filepath.Base(out.Matches[0].Path) != "notes.txt" {
		t.Errorf("expected the text file only, got %+v", out.Matches)
	}
}

func TestGrep_LongLineIsCutAroundTheMatch(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	// A minified file: one line of 3 MB, the match past the first megabyte and so in a later piece.
	const at = 2_000_000
	line := strings.Repeat("ab ", 1_000_000)
	line = line[:at] + "NEEDLE" + line[at+6:]
	path := filepath.Join(dir, "app.min.js")
	if err := os.WriteFile(path, []byte("first\n"+line+"\nlast\n"), 0644); err != nil {
		t.Fatal(err)
	}

	_, out, _ := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "NEEDLE|last", Paths: []string{path}, ContextBefore: 1, ContextAfter: 1,
	})
	if len(out.Matches) != 2 {
		t.Fatalf("expected the long line and the last line, got %d matches", len(out.Matches))
	}
	m := out.Matches[0]
	if m.Line != 2 || m.Column != at+1 {
		t.Errorf("match at line %d column %d, want line 2 column %d", m.Line, m.Column, at+1)
	}
	if len(m.Text) > maxGrepTextBytes+2*len("…") || !strings.Contains(m.Text, "NEEDLE") ||
		!strings.HasPrefix(m.Text, "…") || !strings.HasSuffix(m.Text, "…") {
		t.Errorf("text must be a marked window around the match, got %d bytes", len(m.Text))
	}
	last := out.Matches[1]
	if last.Line != 3 || last.Text != "last" {
		t.Errorf("the line after the long one = line %d %q, want line 3", last.Line, last.Text)
	}
	if len(last.Before) != 1 || len(last.Before[0]) > maxGrepTextBytes+len("…") {
		t.Errorf("context taken from the long line must be cut too, got %d bytes", len(last.Before[0]))
	}
}

func TestGrep_ContextAndLineNumbersOnStreamedLines(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "mac.txt")
	// Lone CR line breaks, and no phantom line after the final one.
	if err := os.WriteFile(path, []byte("one\rtwo\rhit\rfour\rfive\r"), 0644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	_, out, _ := h.HandleGrep(ctx, nil, GrepInput{Pattern: "hit", Paths: []string{path}, ContextBefore: 5, ContextAfter: 1})
	if len(out.Matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(out.Matches))
	}
	m := out.Matches[0]
	if m.Line != 3 || strings.Join(m.Before, ",") != "one,two" || strings.Join(m.After, ",") != "four" {
		t.Errorf("line %d, before %q, after %q", m.Line, m.Before, m.After)
	}

	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "^$", Paths: []string{path}})
	if len(out.Matches) != 0 {
		t.Errorf("the end of the file is not an empty line, got %+v", out.Matches)
	}

	// The page fills on the first match, yet that match still gets its trailing context.
	_, out, _ = h.HandleGrep(ctx, nil, GrepInput{Pattern: "o", Paths: []string{path}, MaxMatches: 1, ContextAfter: 2})
	if len(out.Matches) != 1 || strings.Join(out.Matches[0].After, ",") != "two,hit" || !out.Truncated {
		t.Errorf("matches %+v, truncated %v", out.Matches, out.Truncated)
	}
}

func TestConvertEncoding_LargeFileStreams(t *testing.T) {
	dir := t.TempDir()
	h := smallThresholdHandler(dir)
	path, data, _ := writeBigCP1251(t, dir)
	want, err := charmap.Windows1251.NewDecoder().Bytes(data)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	allocated := allocatedBy(func() {
		res, out, err := h.HandleConvertEncoding(ctx, nil, ConvertEncodingInput{Path: path, To: "utf-8", DryRun: true})
		if err != nil || res.IsError || !out.Changed {
			t.Fatalf("dry run failed: %v %s", err, extractTextFromResult(res.Content))
		}
	})
	assertStreamed(t, "convert_encoding dryRun", allocated)
	if after, _ := os.ReadFile(path); !bytes.Equal(after, data) {
		t.Fatal("a dry run modified the file")
	}

	allocated = allocatedBy(func() {
		res, out, err := h.HandleConvertEncoding(ctx, nil, ConvertEncodingInput{Path: path, To: "utf-8"})
		if err != nil || res.IsError || !out.Changed || out.SourceEncoding != "windows-1251" {
			t.Fatalf("convert failed: %v %s", err, extractTextFromResult(res.Content))
		}
	})
	assertStreamed(t, "convert_encoding", allocated)
	if after, _ := os.ReadFile(path); !bytes.Equal(after, want) {
		t.Error("the converted file is not the decoded original")
	}

	// A second run finds the target bytes already there, again without loading them.
	allocated = allocatedBy(func() {
		res, out, _ := h.HandleConvertEncoding(ctx, nil, ConvertEncodingInput{Path: path, To: "utf-8"})
		if res.IsError || out.Changed || !strings.Contains(out.Message, "already utf-8") {
			t.Errorf("a repeat run must be a no-op, got %q", out.Message)
		}
	})
	assertStreamed(t, "convert_encoding repeat", allocated)
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
}

func TestConvertEncoding_RefusesBytesThatDoNotDecode(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name     string
		data     []byte
		from, to string
		wantAt   string // empty: the conversion must succeed
	}{
		{"cp1251 with an undefined byte", []byte("ok\r\n\xCF\xF0\x98\xE8"), "cp1251", "utf-8", "line 2, column 3"},
		{"invalid utf-8 to utf-16", []byte("a\xFFb"), "utf-8", "utf-16-le", "line 1, column 2"},
		{"utf-8 cut inside a rune", []byte("ab\xD0"), "utf-8", "utf-16-le", "line 1, column 3"},
		{"utf-16 with an odd tail", append(utf16Bytes("ab", true, false), 'c'), "utf-16-le", "utf-8", "line 1, column 3"},
		{"utf-16 with a lone surrogate", []byte{'a', 0, 0x00, 0xD8, 'b', 0}, "utf-16-le", "utf-8", "line 1, column 2"},
		{"a real U+FFFD in utf-8", []byte("a�b"), "utf-8", "utf-16-le", ""},
		{"a real U+FFFD in utf-16", utf16Bytes("a�b", true, false), "utf-16-le", "utf-8", ""},
		{"a real U+FFFD in utf-32", []byte{'a', 0, 0, 0, 0xFD, 0xFF, 0, 0}, "utf-32-le", "utf-8", ""},
		{"a real U+FFFD in gb18030", []byte{'a', 0x84, 0x31, 0xA4, 0x37, 'b'}, "gb18030", "utf-8", ""},
		{"gb18030: the U+FFFD bytes across two characters, then a bad one", []byte{0x81, 0x84, 0x31, 0xA4, 0x37, 0x41}, "gb18030", "utf-8", "line 1, column 3"},
		{"gb18030: a real U+FFFD first, a bad byte on line 2", []byte{0x84, 0x31, 0xA4, 0x37, '\n', 'a', 0xFF, 'b'}, "gb18030", "utf-8", "line 2, column 2"},
		{"utf-16: a real U+FFFD first, a lone surrogate after", []byte{0xFD, 0xFF, 0x00, 0xD8, 'b', 0}, "utf-16-le", "utf-8", "line 1, column 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			h := NewHandler([]string{dir})
			path := filepath.Join(dir, "f.txt")
			if err := os.WriteFile(path, tt.data, 0644); err != nil {
				t.Fatal(err)
			}
			res, _, err := h.HandleConvertEncoding(ctx, nil, ConvertEncodingInput{Path: path, From: tt.from, To: tt.to, BOM: "never"})
			if err != nil {
				t.Fatal(err)
			}
			msg := extractTextFromResult(res.Content)
			after, _ := os.ReadFile(path)
			if tt.wantAt == "" {
				if res.IsError || bytes.Equal(after, tt.data) {
					t.Errorf("a real U+FFFD must convert, got: %s", msg)
				}
				return
			}
			if !res.IsError || !strings.Contains(msg, "not valid "+tt.from) || !strings.Contains(msg, tt.wantAt) || !strings.Contains(msg, "nothing written") {
				t.Errorf("want a refusal at %s, got: %s", tt.wantAt, msg)
			}
			if !bytes.Equal(after, tt.data) {
				t.Error("the file was modified despite the refusal")
			}
			if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
				t.Errorf("temp files left behind: %v", leftovers)
			}
		})
	}
}

func TestBomAndLineEndingRewritesStream(t *testing.T) {
	dir := t.TempDir()
	h := smallThresholdHandler(dir)
	path, data, lines := writeBigCP1251(t, dir)
	ctx := context.Background()

	allocated := allocatedBy(func() {
		res, out, _ := h.HandleChangeLineEndings(ctx, nil, ChangeLineEndingsInput{Path: path, Style: "lf", Encoding: "cp1251"})
		if res.IsError || out.LinesChanged != lines || out.OriginalStyle != LineEndingCRLF {
			t.Fatalf("convert to lf: %s %+v", extractTextFromResult(res.Content), out)
		}
	})
	assertStreamed(t, "manage_line_endings convert", allocated)
	wantLF := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	if after, _ := os.ReadFile(path); !bytes.Equal(after, wantLF) {
		t.Fatal("the LF file is not the original with CRLF replaced")
	}

	allocated = allocatedBy(func() {
		res, out, _ := h.HandleChangeLineEndings(ctx, nil, ChangeLineEndingsInput{Path: path, Style: "lf", Encoding: "cp1251"})
		if res.IsError || out.LinesChanged != 0 {
			t.Errorf("a repeat must be a no-op: %s %+v", extractTextFromResult(res.Content), out)
		}
	})
	assertStreamed(t, "manage_line_endings no-op", allocated)

	// A utf-8 BOM on cp1251 bytes is nonsense as text and fine as a test of the byte copy.
	allocated = allocatedBy(func() {
		res, out, _ := h.HandleManageBom(ctx, nil, ManageBomInput{Path: path, Action: "add", Encoding: "utf-8"})
		if res.IsError || !out.Changed {
			t.Fatalf("add BOM: %s", extractTextFromResult(res.Content))
		}
	})
	assertStreamed(t, "manage_bom add", allocated)
	if after, _ := os.ReadFile(path); !bytes.Equal(after, append([]byte{0xEF, 0xBB, 0xBF}, wantLF...)) {
		t.Fatal("the file is not the BOM followed by the old bytes")
	}

	allocated = allocatedBy(func() {
		res, out, _ := h.HandleManageBom(ctx, nil, ManageBomInput{Path: path, Action: "strip"})
		if res.IsError || !out.Changed {
			t.Fatalf("strip BOM: %s", extractTextFromResult(res.Content))
		}
	})
	assertStreamed(t, "manage_bom strip", allocated)
	if after, _ := os.ReadFile(path); !bytes.Equal(after, wantLF) {
		t.Error("stripping did not give the old bytes back")
	}
}

func TestEOLConverter_SplitWritesMatchOneWrite(t *testing.T) {
	inputs := []string{"a\r\nb\nc\r", "\r\r\n\n\r", "no breaks", "", "x\r\ny\r\n"}
	for _, in := range inputs {
		for _, style := range []string{LineEndingLF, LineEndingCRLF} {
			want := ConvertLineEndings(in, style)
			wantInfo := DetectLineEndings(in)
			for _, width := range []int{1, 2} {
				data := []byte(in)
				if width == 2 {
					data = utf16Bytes(in, true, false)
				}
				var out bytes.Buffer
				c := newEOLConverter(&out, style, width, true)
				for _, b := range data { // one byte at a time: every unit and every CRLF is split
					_, _ = c.Write([]byte{b})
				}
				if err := c.finish(); err != nil {
					t.Fatal(err)
				}
				wantBytes := []byte(want)
				if width == 2 {
					wantBytes = utf16Bytes(want, true, false)
				}
				if !bytes.Equal(out.Bytes(), wantBytes) {
					t.Errorf("%q to %s, width %d: got %q, want %q", in, style, width, out.Bytes(), wantBytes)
				}
				if c.info.CRLFCount != wantInfo.CRLFCount || c.info.LFCount != wantInfo.LFCount {
					t.Errorf("%q width %d: counted %d CRLF, %d LF; want %d, %d", in, width,
						c.info.CRLFCount, c.info.LFCount, wantInfo.CRLFCount, wantInfo.LFCount)
				}
			}
		}
	}
}
