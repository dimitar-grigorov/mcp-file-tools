// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

// Package textstream reads text files as decoded UTF-8 streams, so a tool's memory follows what it returns rather than the file size.
package textstream

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"golang.org/x/text/transform"
)

const (
	// SniffSize is how much decoded text the binary sniff looks at: enough for a text header over a binary payload.
	SniffSize = 8192

	// BufferSize is the read buffer every stream uses; it must hold SniffSize for Peek.
	BufferSize = 64 * 1024
)

// NewReader returns r decoded to UTF-8. utf-8 and ascii pass through untouched, invalid bytes included.
func NewReader(r io.Reader, charset string) (*bufio.Reader, error) {
	if encoding.IsUTF8(charset) {
		return bufio.NewReaderSize(r, BufferSize), nil
	}
	enc, ok := encoding.Get(charset)
	if !ok {
		return nil, fmt.Errorf("unsupported encoding: %s", charset)
	}
	// The transformer pulls 4 KB at a time, so the source gets its own buffer.
	src := bufio.NewReaderSize(r, BufferSize)
	return bufio.NewReaderSize(transform.NewReader(src, enc.NewDecoder()), BufferSize), nil
}

// NewWriter returns a writer that encodes UTF-8 into charset; Close flushes the encoder, not w.
func NewWriter(w io.Writer, charset string) (io.WriteCloser, error) {
	if encoding.IsUTF8(charset) {
		return nopCloser{w}, nil
	}
	enc, ok := encoding.Get(charset)
	if !ok {
		return nil, fmt.Errorf("unsupported encoding: %s", charset)
	}
	return transform.NewWriter(w, enc.NewEncoder()), nil
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

// Head returns up to SniffSize bytes of decoded text without consuming them. A rune the window cut is dropped; one the file itself ends in is kept, as the invalid text it is.
func Head(br *bufio.Reader) []byte {
	// One byte past the window tells a rune the window cut from one the file ends in.
	head, _ := br.Peek(SniffSize + 1)
	if len(head) <= SniffSize {
		return head
	}
	head = head[:SniffSize]
	return head[:len(head)-PartialTail(head)]
}

// HasNUL reports a NUL character in decoded text: the one mark of a binary file that no text carries.
func HasNUL(decoded []byte) bool {
	return bytes.IndexByte(decoded, 0) >= 0
}

// IsBinary classifies decoded text for a search: a NUL, invalid UTF-8, or dense control characters.
func IsBinary(decoded []byte) bool {
	if !utf8.Valid(decoded) {
		return true
	}
	controlCount, runeCount := 0, 0
	for len(decoded) > 0 {
		r, size := utf8.DecodeRune(decoded)
		decoded = decoded[size:]
		runeCount++
		if r == 0 {
			return true
		}
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			controlCount++
		}
	}
	return runeCount > 0 && controlCount*10 >= runeCount
}

// PartialTail is the length of an incomplete UTF-8 sequence at the end of p, 0 when p ends on a whole rune.
func PartialTail(p []byte) int {
	for i := 1; i <= len(p) && i < utf8.UTFMax; i++ {
		if b := p[len(p)-i]; utf8.RuneStart(b) {
			if !utf8.FullRune(p[len(p)-i:]) {
				return i
			}
			return 0
		}
	}
	return 0
}

// UTF8Validator is a streaming utf8.Valid: write the bytes, then ask.
type UTF8Validator struct {
	carry    []byte // an incomplete sequence left by the previous chunk
	invalid  bool
	nonASCII bool
}

func (v *UTF8Validator) Write(p []byte) (int, error) {
	n := len(p)
	if !v.nonASCII {
		v.nonASCII = slices.ContainsFunc(p, func(b byte) bool { return b >= utf8.RuneSelf })
	}
	if v.invalid {
		return n, nil
	}
	if len(v.carry) > 0 {
		for len(p) > 0 && !utf8.FullRune(v.carry) {
			v.carry = append(v.carry, p[0])
			p = p[1:]
		}
		if !utf8.FullRune(v.carry) {
			return n, nil
		}
		if !utf8.Valid(v.carry) {
			v.invalid = true
			return n, nil
		}
		v.carry = v.carry[:0]
	}
	tail := PartialTail(p)
	if !utf8.Valid(p[:len(p)-tail]) {
		v.invalid = true
		return n, nil
	}
	v.carry = append(v.carry, p[len(p)-tail:]...)
	return n, nil
}

// Valid reports whether everything written so far is whole, valid UTF-8.
func (v *UTF8Validator) Valid() bool {
	return !v.invalid && len(v.carry) == 0
}

// NonASCII reports whether anything written so far was outside ASCII.
func (v *UTF8Validator) NonASCII() bool {
	return v.nonASCII
}

// Lines splits decoded text on LF and CRLF, handing out lines without their terminator. A lone CR is text, as in read_text_file, so line numbers agree.
type Lines struct {
	r    *bufio.Reader
	max  int
	line []byte
	next []byte // bytes of a rune the segment cap cut in half
}

// NewLines scans br; a line longer than max bytes comes out in segments of at most max.
func NewLines(br *bufio.Reader, max int) *Lines {
	return &Lines{r: br, max: max}
}

// Next returns the next line, valid until the following call. cut means the line went past max and continues in the next segment.
func (s *Lines) Next() (line []byte, cut bool, err error) {
	s.line = append(s.line[:0], s.next...)
	s.next = s.next[:0]
	for {
		if _, err := s.r.Peek(1); err != nil {
			if err == io.EOF && len(s.line) > 0 {
				return s.line, false, nil
			}
			return nil, false, err
		}
		buf, _ := s.r.Peek(s.r.Buffered())
		// Two bytes past the room, so a terminator right after a line of exactly max bytes ends it.
		room := s.max - len(s.line)
		if len(buf) > room+2 {
			buf = buf[:room+2]
		}
		i := bytes.IndexByte(buf, '\n')
		end := i
		if i > 0 && buf[i-1] == '\r' {
			end--
		}
		if i < 0 || end > room {
			buf = buf[:min(len(buf), room)]
			s.line = append(s.line, buf...)
			_, _ = s.r.Discard(len(buf))
			if len(s.line) >= s.max {
				// A full line is cut only when more of it follows: not at the end of the file or of the line.
				if next, err := s.r.Peek(2); (err == io.EOF && len(next) == 0) || bytes.HasPrefix(next, []byte("\n")) || string(next) == "\r\n" {
					continue
				}
				tail := PartialTail(s.line)
				s.next = append(s.next, s.line[len(s.line)-tail:]...)
				return s.line[:len(s.line)-tail], true, nil
			}
			continue
		}
		s.line = append(s.line, buf[:end]...)
		_, _ = s.r.Discard(i + 1)
		if i == 0 {
			s.line = bytes.TrimSuffix(s.line, []byte("\r")) // the CR came with the previous buffer
		}
		return s.line, false, nil
	}
}
