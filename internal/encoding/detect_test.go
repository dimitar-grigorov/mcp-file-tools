// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package encoding

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/filesystem"
	"golang.org/x/text/encoding/charmap"
)

// isASCIICompatible checks if charset is UTF-8 compatible (utf-8 or ascii)
func isASCIICompatible(charset string) bool {
	return charset == "utf-8" || charset == "ascii"
}

func TestDetect_BOMs(t *testing.T) {
	tests := []struct {
		name        string
		data        []byte
		wantCharset string
	}{
		{"UTF-8 BOM", []byte{0xEF, 0xBB, 0xBF, 'H', 'i'}, "utf-8"},
		{"UTF-16 LE BOM", []byte{0xFF, 0xFE, 'H', 0x00}, "utf-16-le"},
		{"UTF-16 BE BOM", []byte{0xFE, 0xFF, 0x00, 'H'}, "utf-16-be"},
		{"UTF-32 LE BOM", []byte{0xFF, 0xFE, 0x00, 0x00, 'H', 0x00, 0x00, 0x00}, "utf-32-le"},
		{"UTF-32 BE BOM", []byte{0x00, 0x00, 0xFE, 0xFF, 0x00, 0x00, 0x00, 'H'}, "utf-32-be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Detect(tt.data)
			if result.Charset != tt.wantCharset {
				t.Errorf("Charset = %q, want %q", result.Charset, tt.wantCharset)
			}
			if result.Confidence != 100 {
				t.Errorf("Confidence = %d, want 100", result.Confidence)
			}
			if !result.HasBOM {
				t.Error("HasBOM = false, want true")
			}
		})
	}
}

func TestDetect_PlainASCII(t *testing.T) {
	data := []byte("Hello, World!")
	result := Detect(data)

	// chardet returns "ascii" for pure ASCII content
	if !isASCIICompatible(result.Charset) {
		t.Errorf("Charset = %q, want utf-8 or ascii", result.Charset)
	}
	if result.Confidence < 50 {
		t.Errorf("Confidence = %d, want >= 50", result.Confidence)
	}
}

func TestDetect_EmptyData(t *testing.T) {
	result := Detect([]byte{})
	// Empty data is valid UTF-8
	if result.Charset != "utf-8" {
		t.Errorf("Charset = %q, want utf-8", result.Charset)
	}
}

func TestDetectSample_SmallFile(t *testing.T) {
	data := []byte("Hello, World!")
	result, trusted := DetectSample(data)

	if !isASCIICompatible(result.Charset) {
		t.Errorf("Charset = %q, want utf-8 or ascii", result.Charset)
	}
	if !trusted && result.Confidence >= MinConfidenceThreshold {
		t.Errorf("trusted = %v, expected true for confidence %d", trusted, result.Confidence)
	}
}

func TestDetectSample_LargeFile(t *testing.T) {
	// Create a file larger than SmallFileThreshold
	data := bytes.Repeat([]byte("Hello, World! "), SmallFileThreshold/14+1)
	result, _ := DetectSample(data)

	if !isASCIICompatible(result.Charset) {
		t.Errorf("Charset = %q, want utf-8 or ascii", result.Charset)
	}
}

// --- DetectFromFile tests ---

func TestDetectFromFile_SmallFile_SampleMode(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "small.txt")
	content := []byte("Hello, World! This is a small UTF-8 file.")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "sample")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !isASCIICompatible(result.Charset) {
		t.Errorf("Charset = %q, want utf-8 or ascii", result.Charset)
	}
}

func TestDetectFromFile_WithBOM(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "bom.txt")
	// UTF-8 BOM + content
	content := append([]byte{0xEF, 0xBB, 0xBF}, []byte("Hello with BOM")...)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "sample")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Charset != "utf-8" {
		t.Errorf("Charset = %q, want utf-8", result.Charset)
	}
	if !result.HasBOM {
		t.Error("HasBOM = false, want true")
	}
	if result.Confidence != 100 {
		t.Errorf("Confidence = %d, want 100", result.Confidence)
	}
}

func TestDetectFromFile_CP1251(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "cyrillic.txt")
	// CP1251 bytes for "Привет мир" (Hello world in Russian)
	cp1251Content := []byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2, 0x20, 0xEC, 0xE8, 0xF0}
	if err := os.WriteFile(path, cp1251Content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "sample")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should detect some Cyrillic encoding
	if result.Charset == "" {
		t.Error("expected non-empty charset for Cyrillic content")
	}
}

func TestDetectFromFile_NonExistent(t *testing.T) {
	_, err := DetectFromFile("/nonexistent/file.txt", "sample")
	if err == nil {
		t.Error("expected error for non-existent file")
	}
}

func TestDetectFromFile_InvalidMode(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "test.txt")
	if err := os.WriteFile(path, []byte("content"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := DetectFromFile(path, "invalid")
	if err == nil {
		t.Error("expected error for invalid mode")
	}
}

func TestDetectFromFile_EmptyFile(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "empty.txt")
	if err := os.WriteFile(path, []byte{}, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "sample")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Empty file should be detected as UTF-8
	if result.Charset != "utf-8" {
		t.Errorf("Charset = %q, want utf-8 for empty file", result.Charset)
	}
}

// --- Mode-specific tests ---

func TestDetectFromFile_ChunkedMode_SmallFile(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "small.txt")
	content := []byte("Small file content for chunked mode test.")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "chunked")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !isASCIICompatible(result.Charset) {
		t.Errorf("Charset = %q, want utf-8 or ascii", result.Charset)
	}
}

func TestDetectFromFile_ChunkedMode_WithBOM(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "bom.txt")
	// Create file larger than ChunkSize with BOM
	content := append([]byte{0xEF, 0xBB, 0xBF}, bytes.Repeat([]byte("A"), ChunkSize+1000)...)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "chunked")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Charset != "utf-8" {
		t.Errorf("Charset = %q, want utf-8", result.Charset)
	}
	if !result.HasBOM {
		t.Error("HasBOM = false, want true")
	}
}

func TestDetectFromFile_ChunkedMode_LargeFile(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "large.txt")
	// Create file spanning multiple chunks
	content := bytes.Repeat([]byte("Hello, World! "), ChunkSize/14*3)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "chunked")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !isASCIICompatible(result.Charset) {
		t.Errorf("Charset = %q, want utf-8 or ascii", result.Charset)
	}
}

func TestDetectFromFile_FullMode(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "full.txt")
	content := []byte("Content for full mode detection test.")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "full")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !isASCIICompatible(result.Charset) {
		t.Errorf("Charset = %q, want utf-8 or ascii", result.Charset)
	}
}

func TestDetectFromFile_SampleMode_LargeFile(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "large_sample.txt")
	// Create file larger than SmallFileThreshold to trigger sampling
	content := bytes.Repeat([]byte("Sample content. "), SmallFileThreshold/16+1000)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "sample")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !isASCIICompatible(result.Charset) {
		t.Errorf("Charset = %q, want utf-8 or ascii", result.Charset)
	}
}

func TestDetectFromFile_SampleMode_LargeFileWithBOM(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "large_bom.txt")
	// Create large file with BOM
	content := append([]byte{0xEF, 0xBB, 0xBF}, bytes.Repeat([]byte("X"), SmallFileThreshold+1000)...)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "sample")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Charset != "utf-8" {
		t.Errorf("Charset = %q, want utf-8", result.Charset)
	}
	if !result.HasBOM {
		t.Error("HasBOM = false, want true")
	}
}

func TestDetectFromFile_UTF16LE_WithBOM(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "utf16le.txt")
	// UTF-16 LE BOM + "Hi" encoded as UTF-16 LE
	content := []byte{0xFF, 0xFE, 'H', 0x00, 'i', 0x00}
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"sample", "chunked", "full"} {
		t.Run(mode, func(t *testing.T) {
			result, err := DetectFromFile(path, mode)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.Charset != "utf-16-le" {
				t.Errorf("Charset = %q, want utf-16-le", result.Charset)
			}
			if !result.HasBOM {
				t.Error("HasBOM = false, want true")
			}
		})
	}
}

func TestDetectFromFile_UTF16BE_WithBOM(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "utf16be.txt")
	// UTF-16 BE BOM + "Hi" encoded as UTF-16 BE
	content := []byte{0xFE, 0xFF, 0x00, 'H', 0x00, 'i'}
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "sample")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Charset != "utf-16-be" {
		t.Errorf("Charset = %q, want utf-16-be", result.Charset)
	}
	if !result.HasBOM {
		t.Error("HasBOM = false, want true")
	}
}

func TestDetect_NoEncoding(t *testing.T) {
	// Random binary data that might not have a clear encoding
	data := []byte{0x00, 0x01, 0x02, 0x03, 0x04}
	result := Detect(data)
	// Should either detect something or return empty
	// Just verify it doesn't panic
	_ = result
}

func TestDetectSample_VeryLargeWithMiddleEnd(t *testing.T) {
	// Create data larger than 2*ChunkSize to trigger middle and end sampling
	// Use content that might produce lower confidence to force full sampling
	size := ChunkSize*3 + 1000

	// Mix some CP1251 Cyrillic bytes throughout to get lower initial confidence
	data := make([]byte, size)
	cp1251Pattern := []byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2, 0x20} // "Привет " in CP1251
	asciiPattern := []byte("Hello World ")

	// Interleave patterns
	pos := 0
	for pos < size {
		if pos%(len(cp1251Pattern)+len(asciiPattern)) < len(cp1251Pattern) {
			copy(data[pos:], cp1251Pattern)
			pos += len(cp1251Pattern)
		} else {
			copy(data[pos:], asciiPattern)
			pos += len(asciiPattern)
		}
	}

	result, _ := DetectSample(data)
	// Just verify detection completes without error
	if result.Charset == "" {
		// Might be empty for very ambiguous content, that's okay
		t.Log("No encoding detected for ambiguous content")
	}
}

func TestDetectFromFile_SampleMode_LowConfidenceForceFullSampling(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "low_conf.txt")

	// Create large file with CP1251 content that may have lower initial confidence
	size := ChunkSize*3 + 1000
	cp1251Content := bytes.Repeat([]byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2, 0x20, 0xEC, 0xE8, 0xF0, 0x21, 0x20}, size/12+1)
	if err := os.WriteFile(path, cp1251Content[:size], 0644); err != nil {
		t.Fatal(err)
	}

	result, err := DetectFromFile(path, "sample")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should detect some encoding (likely Cyrillic-related)
	if result.Charset == "" {
		t.Log("No encoding detected, this is acceptable for edge cases")
	}
}

// --- GBK / GB18030 detection tests ---

// gbkEncode encodes a UTF-8 string to GBK bytes for test fixtures.
func gbkEncode(t *testing.T, s string) []byte {
	t.Helper()
	enc, ok := Get("gbk")
	if !ok {
		t.Fatal("gbk encoding not registered")
	}
	out, err := enc.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatalf("encoding to GBK failed: %v", err)
	}
	return out
}

// --- MacCyrillic vs Windows-1251 disambiguation ---

// charmapEncode encodes a UTF-8 string with cm for test fixtures.
func charmapEncode(t *testing.T, cm *charmap.Charmap, s string) []byte {
	t.Helper()
	out, err := cm.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatalf("encoding failed: %v", err)
	}
	return out
}

// Bulgarian text with capitals and я — chardet's raw guess for it is MacCyrillic.
const cyrillicFixture = "Защо се взема цялото декларирано тегло на пратката, а не поне калкулационното разделено на броя пакети?"

func TestDetect_CP1251PreferredOverMacCyrillic(t *testing.T) {
	data := charmapEncode(t, charmap.Windows1251, cyrillicFixture)
	result := Detect(data)
	if result.Charset != "windows-1251" {
		t.Errorf("Charset = %q, want windows-1251", result.Charset)
	}
}

func TestDetect_GenuineMacCyrillicKept(t *testing.T) {
	data := charmapEncode(t, charmap.MacintoshCyrillic, cyrillicFixture)
	result := Detect(data)
	canonical, ok := Canonical(result.Charset)
	if !ok || canonical != "x-mac-cyrillic" {
		t.Errorf("Charset = %q (canonical %q), want maccyrillic", result.Charset, canonical)
	}
}

// The two Cyrillic tables overlap enough that the detector confuses them, so the score has to separate what it cannot.
func TestScoreCharset_TellsCyrillicTablesApart(t *testing.T) {
	cp := charmapEncode(t, charmap.Windows1251, cyrillicFixture)
	if s1251, sMac := scoreCharset("windows-1251", cp), scoreCharset("x-mac-cyrillic", cp); s1251.inWords <= sMac.inWords {
		t.Errorf("cp1251 text: cp1251 score %d should beat mac score %d", s1251.inWords, sMac.inWords)
	}
	mac := charmapEncode(t, charmap.MacintoshCyrillic, cyrillicFixture)
	if s1251, sMac := scoreCharset("windows-1251", mac), scoreCharset("x-mac-cyrillic", mac); sMac.inWords <= s1251.inWords {
		t.Errorf("mac text: mac score %d should beat cp1251 score %d", sMac.inWords, s1251.inWords)
	}
}

func TestDetect_GBKChinese(t *testing.T) {
	// A run of common Chinese characters so chardet has enough signal.
	data := gbkEncode(t, "你好，世界！这是一个用于测试编码检测的中文字符串。")

	result := Detect(data)
	if result.Charset != "gbk" {
		t.Errorf("Charset = %q, want gbk", result.Charset)
	}
}

func TestScoreCharset_GBK(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{"chinese text", gbkEncode(t, "汉字编码检测测试内容字符串样例"), true},
		{"plain ascii", []byte("Hello, World! This is plain ASCII."), false},
		{"too short", []byte{0xB0, 0xA1}, false}, // decodes, but one hanzi is not text
		{"empty", nil, false},
		{"latin-1 french", charmapEncode(t, charmap.ISO8859_1, "Le café était très agréable, à côté de l'hôtel où j'ai déjeuné."), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scoreCharset("gbk", tt.data).plausible(); got != tt.want {
				t.Errorf("scoreCharset(gbk).plausible() = %v, want %v", got, tt.want)
			}
		})
	}
}

// UTF-16 without a BOM can have samples of printable bytes only (U+4E2D is "-N") and ordinary text, with its NUL columns, between them.
func TestDetectSampleFromFile_NULBetweenASCIISamplesIsEvidence(t *testing.T) {
	data := bytes.Repeat([]byte("-N"), 512*1024) // 1 MB
	middle := (len(data) - ChunkSize) / 2
	for at := ChunkSize; at < len(data)-ChunkSize; at += 2 {
		if at >= middle-2 && at < middle+ChunkSize+2 {
			continue // the middle sample stays printable
		}
		data[at], data[at+1] = "plain text "[(at/2)%11], 0
	}
	result, _, err := DetectSampleFromFile(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if result.Charset != "utf-16-le" {
		t.Errorf("got %q at %d%%, want utf-16-le: the NUL bytes between the samples must not pass as ASCII", result.Charset, result.Confidence)
	}
}

// A pin names an encoding for ASCII samples too; that is a default, not evidence about the text between them.
func TestDetectSampleFromFile_APinOnASCIISamplesIsNotEvidence(t *testing.T) {
	if err := SetDetectionCandidates([]string{"windows-1252", "windows-1251"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetDetectionCandidates(nil) })
	data := bytes.Repeat([]byte("plain ascii line of code;\r\n"), 40_000)
	cyrillic, _ := charmap.Windows1251.NewEncoder().Bytes([]byte(strings.Repeat("// Привет, это комментарий на русском языке\r\n", 20)))
	copy(data[200_000-200_000%27:], cyrillic)
	result, _, err := DetectSampleFromFile(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if result.Charset != "windows-1251" {
		t.Errorf("got %q, want windows-1251: the Cyrillic between the samples was never looked at", result.Charset)
	}
}

// Up to three chunks the samples are the whole file, but joined they lose a character that lies across two of them.
func TestDetectSampleFromFile_CharacterAcrossASampleBoundary(t *testing.T) {
	data := bytes.Repeat([]byte("a"), 2*ChunkSize)
	copy(data[ChunkSize-1:], "я") // its two bytes are the last of one sample and the first of the next
	result, valid, err := DetectSampleFromFile(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if result.Charset != "utf-8" || !valid {
		t.Errorf("got %q (valid utf-8: %v), want utf-8", result.Charset, valid)
	}
}

// Checked before the open, which on a FIFO would never return.
func TestDetectRefusesNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	_, fromFile := DetectFromFile(dir, "sample")
	_, forUse := DetectForUse(context.Background(), dir)
	_, candidatesFrom := CandidatesFromFile(dir, "sample")
	_, candidatesFor := CandidatesForUse(context.Background(), dir)
	for i, err := range []error{fromFile, forUse, candidatesFrom, candidatesFor} {
		if !errors.Is(err, filesystem.ErrNotRegularFile) {
			t.Errorf("call %d: %v, want ErrNotRegularFile", i, err)
		}
	}
}
