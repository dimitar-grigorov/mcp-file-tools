// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package textstream

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf8"
)

func scanAll(t *testing.T, r io.Reader, max int) (lines []string, cuts []bool) {
	t.Helper()
	s := NewLines(bufio.NewReaderSize(r, 16), max)
	for {
		line, cut, err := s.Next()
		if err == io.EOF {
			return lines, cuts
		}
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(line))
		cuts = append(cuts, cut)
	}
}

func TestLines_Terminators(t *testing.T) {
	tests := []struct {
		name, in string
		want     []string
	}{
		{"empty", "", nil},
		{"lf", "a\nb\n", []string{"a", "b"}},
		{"no final newline", "a\nb", []string{"a", "b"}},
		{"crlf", "a\r\nb\r\n", []string{"a", "b"}},
		{"lone cr is text", "a\rb\r\nc\r", []string{"a\rb", "c\r"}},
		{"mixed with blank lines", "a\n\r\n\rb", []string{"a", "", "\rb"}},
		{"only a newline", "\n", []string{""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// One byte per read, so a CRLF is split across every buffer edge.
			got, _ := scanAll(t, iotest.OneByteReader(strings.NewReader(tt.in)), 1024)
			if strings.Join(got, "|") != strings.Join(tt.want, "|") || len(got) != len(tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLines_LongLineComesInPiecesOnRuneBoundaries(t *testing.T) {
	long := strings.Repeat("я", 25) // 50 bytes
	got, cuts := scanAll(t, strings.NewReader(long+"\nnext\n"), 15)
	if len(got) < 4 {
		t.Fatalf("expected the long line in pieces, got %q", got)
	}
	var joined strings.Builder
	for i, piece := range got[:len(got)-1] {
		if !utf8.ValidString(piece) {
			t.Errorf("piece %d cuts a rune: %q", i, piece)
		}
		if len(piece) > 15 {
			t.Errorf("piece %d is %d bytes, over the cap", i, len(piece))
		}
		joined.WriteString(piece)
		if last := i == len(got)-2; cuts[i] == last {
			t.Errorf("piece %d: cut = %v", i, cuts[i])
		}
	}
	if joined.String() != long {
		t.Errorf("pieces do not add up to the line")
	}
	if got[len(got)-1] != "next" {
		t.Errorf("line after the long one = %q", got[len(got)-1])
	}
}

func TestUTF8Validator(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{"ascii", []byte("plain")},
		{"cyrillic and emoji", []byte("Привет 🌍 мир")},
		{"cp1251 bytes", []byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2}},
		{"truncated rune at the end", []byte("ab\xD0")},
		{"stray continuation", []byte("a\x80b")},
		{"empty", nil},
	}
	for _, tt := range tests {
		for _, step := range []int{1, 2, 3, 1024} {
			v := &UTF8Validator{}
			for rest := tt.data; len(rest) > 0; {
				n := min(step, len(rest))
				_, _ = v.Write(rest[:n])
				rest = rest[n:]
			}
			if got, want := v.Valid(), utf8.Valid(tt.data); got != want {
				t.Errorf("%s in steps of %d: Valid = %v, want %v", tt.name, step, got, want)
			}
		}
	}
}

func TestNewReader_DecodesAndPassesUTF8Through(t *testing.T) {
	br, err := NewReader(bytes.NewReader([]byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2}), "windows-1251")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(br); string(got) != "Привет" {
		t.Errorf("cp1251 decoded to %q", got)
	}

	raw := []byte("ok\xFFbad")
	br, err = NewReader(bytes.NewReader(raw), "utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(br); !bytes.Equal(got, raw) {
		t.Errorf("utf-8 must pass through untouched, got %q", got)
	}

	if _, err := NewReader(strings.NewReader(""), "klingon"); err == nil {
		t.Error("an unknown encoding must be an error")
	}
}

func TestBinarySniff(t *testing.T) {
	utf16 := []byte{'a', 0, 'b', 0, '\n', 0}
	br, err := NewReader(bytes.NewReader(utf16), "utf-16-le")
	if err != nil {
		t.Fatal(err)
	}
	if head := Head(br); HasNUL(head) || IsBinary(head) {
		t.Errorf("UTF-16 text decoded as UTF-16 is not binary: %q", head)
	}
	if !HasNUL(utf16) || !IsBinary(utf16) {
		t.Error("the same bytes read as 8-bit text are binary")
	}
	if !IsBinary([]byte("\x01\x02\x03\x04text")) {
		t.Error("dense control characters are binary")
	}
	if IsBinary([]byte("line one\r\n\tline two\n")) {
		t.Error("plain text with tabs and line breaks is not binary")
	}

	// A head that ends inside a rune is cut back, not judged invalid.
	text := strings.Repeat("я", SniffSize)
	br, _ = NewReader(strings.NewReader("a"+text), "utf-8")
	if head := Head(br); !utf8.Valid(head) || IsBinary(head) {
		t.Error("a rune split by the sniff window must not count as binary")
	}
}

func TestLines_LineOfExactlyThePieceSizeIsNotCut(t *testing.T) {
	full := strings.Repeat("a", 15)
	for _, text := range []string{"first\n" + full, "first\n" + full + "\n", "first\n" + full + "\r\n"} {
		got, cuts := scanAll(t, strings.NewReader(text), 15)
		if len(got) != 2 || got[1] != full || cuts[1] {
			t.Errorf("%q: got %q, cut %v; want the line whole and not cut", text, got, cuts)
		}
	}
	// The CR that fills a piece still belongs to the line end.
	if got, _ := scanAll(t, iotest.OneByteReader(strings.NewReader(full[1:]+"\r\nnext")), 15); len(got) != 2 || got[0] != full[1:] {
		t.Errorf("CR as the last byte of a piece: got %q", got)
	}
	// One byte more and it is two pieces.
	if got, cuts := scanAll(t, strings.NewReader(full+"b"), 15); len(got) != 2 || !cuts[0] || cuts[1] {
		t.Errorf("a longer line: got %q, cut %v", got, cuts)
	}
}

func TestHead_TrimsARuneOnlyWhereTheWindowCutIt(t *testing.T) {
	short := bufio.NewReaderSize(strings.NewReader("abc\xD0"), BufferSize)
	if head := Head(short); len(head) != 4 || !IsBinary(head) {
		t.Errorf("a file that ends inside a character must keep that byte: %q", head)
	}
	exact := bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", SniffSize-1)+"\xD0"), BufferSize)
	if head := Head(exact); len(head) != SniffSize || !IsBinary(head) {
		t.Errorf("a file of exactly the window that ends inside a character must keep that byte: %d bytes", len(head))
	}
	long := bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", SniffSize-1)+"яяя"), BufferSize)
	if head := Head(long); len(head) != SniffSize-1 || IsBinary(head) {
		t.Errorf("a character cut by the window is dropped: %d bytes", len(head))
	}
}
