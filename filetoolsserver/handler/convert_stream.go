// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/textstream"
	textEncoding "golang.org/x/text/encoding"
	"golang.org/x/text/transform"
)

// undecodableError says the source bytes are not the encoding they were read as; converting would write U+FFFD in their place.
type undecodableError struct {
	path, charset string
	line, column  int
}

func (e *undecodableError) Error() string {
	return fmt.Sprintf("%s has bytes that are not valid %s, first at line %d, column %d; nothing written. Pass the file's real encoding as from",
		e.path, e.charset, e.line, e.column)
}

// errOutputDiffers ends a probe: the converted bytes are not the bytes already in the file.
var errOutputDiffers = errors.New("converted output differs from the file")

// convertStream decodes f, the open file at path, from source and writes it to out as target, in one pass and constant memory.
// same reports that the output equals the file's current bytes. Nothing is validated when both sides are utf-8 and the BOM stays: the bytes are copied as they are.
// A probe stops with errOutputDiffers at the first byte that differs, so a conversion that changes nothing is known before anything is staged.
func convertStream(f *os.File, path string, sourceBOMSize int, source, target string, targetBOM []byte, out io.Writer, probe bool) (same bool, err error) {
	info, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("failed to read file: %w", err)
	}
	// f is the handle the encoding and the BOM were read from: reopening the path could convert a different file with their answers.
	// Section readers give each pass, and the comparison, its own position in it.
	body := func() io.Reader {
		return io.NewSectionReader(f, int64(sourceBOMSize), max(info.Size()-int64(sourceBOMSize), 0))
	}
	src := body()
	orig := io.NewSectionReader(f, 0, info.Size())

	decoded, err := textstream.NewReader(src, source)
	if err != nil {
		return false, err
	}

	sink := &compareWriter{w: out, orig: bufio.NewReaderSize(orig, textstream.BufferSize), equal: true, stopOnDifference: probe}
	if _, err := sink.Write(targetBOM); err != nil {
		return false, err
	}
	encoded, err := textstream.NewWriter(sink, target)
	if err != nil {
		return false, err
	}

	scan := newConvertScan(source, target)
	// utf-8 to utf-8 copies the bytes unchecked only while it changes nothing; a BOM added or dropped is a rewrite of a file that must be utf-8.
	if len(targetBOM) != sourceBOMSize {
		scan.validate = true
	}
	buf := make([]byte, textstream.BufferSize)
	carried := 0
	for {
		n, readErr := decoded.Read(buf[carried:])
		data := buf[:carried+n]
		// A rune cut by the buffer waits for its other half, except at the end of the file.
		chunk := data
		if readErr == nil {
			chunk = data[:len(data)-textstream.PartialTail(data)]
		}
		scan.scan(chunk)
		if scan.clean() {
			if _, err := encoded.Write(chunk); err != nil {
				if errors.Is(err, errOutputDiffers) {
					return false, errOutputDiffers
				}
				return false, fmt.Errorf("failed to encode to %s: %w", target, err)
			}
		}
		carried = copy(buf, data[len(chunk):])
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return false, fmt.Errorf("failed to decode from %s: %w", source, readErr)
		}
	}

	badLine, badColumn := scan.badLine, scan.badColumn
	if literal := replacementBytes(canonicalCharset(source)); scan.invalid == 0 && scan.replaced > 0 && literal != nil {
		// The source can spell U+FFFD itself, so each one is traced back to the bytes it came from.
		if badLine, badColumn, err = firstUndecodable(body(), source, literal); err != nil {
			return false, fmt.Errorf("failed to decode from %s: %w", source, err)
		}
	}
	if scan.invalid > 0 || (scan.replaced > 0 && badLine > 0) {
		return false, &undecodableError{path: path, charset: source, line: badLine, column: badColumn}
	}
	if scan.unsupported.Total > 0 {
		return false, &scan.unsupported
	}
	if err := encoded.Close(); err != nil {
		if errors.Is(err, errOutputDiffers) {
			return false, errOutputDiffers
		}
		return false, fmt.Errorf("failed to encode to %s: %w", target, err)
	}
	if probe && !sink.same() {
		return false, errOutputDiffers
	}
	return sink.same(), nil
}

// convertScan reads the decoded text on its way to the encoder: where it is, what did not decode, what the target cannot hold.
type convertScan struct {
	validate   bool                  // false for utf-8 to utf-8 with the BOM left as it is
	utf8Source bool                  // pass-through: a bad byte shows as a width-1 error, a real U+FFFD as three bytes
	encoder    *textEncoding.Encoder // nil when the target holds every character
	known      []uint8               // per BMP rune: 0 untested, 1 encodable, 2 not

	line, column       int
	invalid            int // bytes that are not utf-8, in a utf-8 source
	replaced           int // U+FFFD out of a decoder; whether the source spelled them itself is the caller's to find out
	badLine, badColumn int
	unsupported        encoding.UnsupportedError
}

func newConvertScan(source, target string) *convertScan {
	s := &convertScan{line: 1, column: 1, utf8Source: encoding.IsUTF8(source)}
	s.validate = !(s.utf8Source && encoding.IsUTF8(target))
	s.unsupported.Charset = target
	// utf-16, utf-32 and gb18030 hold every character too, so only the other targets are probed.
	if enc, ok := encoding.Get(target); ok && !encoding.IsUTF8(target) && !holdsEveryCharacter(target) {
		s.encoder = enc.NewEncoder()
		s.known = make([]uint8, 1<<16)
	}
	return s
}

func holdsEveryCharacter(name string) bool {
	switch canonicalCharset(name) {
	case "utf-16-le", "utf-16-be", "utf-32-le", "utf-32-be", "gb18030":
		return true
	}
	return false
}

// clean reports that nothing so far stops the conversion, so the text may go on to the encoder.
func (s *convertScan) clean() bool {
	return s.invalid == 0 && s.unsupported.Total == 0
}

func (s *convertScan) scan(p []byte) {
	if !s.validate {
		return
	}
	for len(p) > 0 {
		if b := p[0]; b < utf8.RuneSelf {
			p = p[1:]
			if b == '\n' {
				s.line++
				s.column = 1
			} else {
				s.column++
			}
			continue
		}
		r, size := utf8.DecodeRune(p)
		p = p[size:]
		switch {
		case r == utf8.RuneError && size == 1:
			s.invalid++
			s.markBad()
		case r == utf8.RuneError && !s.utf8Source:
			s.replaced++
			s.markBad()
		}
		if s.encoder != nil && !(r == utf8.RuneError && size == 1) && !s.encodable(r) {
			s.unsupported.Total++
			if len(s.unsupported.Runes) < maxUnsupportedReported {
				s.unsupported.Runes = append(s.unsupported.Runes, encoding.UnsupportedRune{
					Char:   string(r),
					Code:   fmt.Sprintf("U+%04X", r),
					Line:   s.line,
					Column: s.column,
				})
			}
		}
		s.column++
	}
}

// maxUnsupportedReported mirrors the cap encoding.Encode puts on the characters it names.
const maxUnsupportedReported = 10

func (s *convertScan) markBad() {
	if s.badLine == 0 {
		s.badLine, s.badColumn = s.line, s.column
	}
}

// encodable tests one rune against the target, remembering the answer: a file repeats a small alphabet.
func (s *convertScan) encodable(r rune) bool {
	if int(r) < len(s.known) && s.known[r] != 0 {
		return s.known[r] == 1
	}
	_, err := s.encoder.Bytes([]byte(string(r)))
	if int(r) < len(s.known) {
		s.known[r] = 1
		if err != nil {
			s.known[r] = 2
		}
	}
	return err == nil
}

// replacementBytes is how an encoding spells U+FFFD itself, nil when it cannot; utf-8 is told apart by rune width instead.
func replacementBytes(canonical string) []byte {
	switch canonical {
	case "utf-16-le":
		return []byte{0xFD, 0xFF}
	case "utf-16-be":
		return []byte{0xFF, 0xFD}
	case "utf-32-le":
		return []byte{0xFD, 0xFF, 0x00, 0x00}
	case "utf-32-be":
		return []byte{0x00, 0x00, 0xFF, 0xFD}
	case "gb18030":
		return []byte{0x84, 0x31, 0xA4, 0x37}
	}
	return nil
}

// firstUndecodable finds the first U+FFFD the decoder made up, as opposed to one the source spells with literal; line 0 when there is none.
// It decodes one character per call to see which bytes each came from: matching the byte pattern anywhere in the file
// is wrong, since in gb18030 it also occurs across two other characters. Slow, and only run on a file that decodes to U+FFFD.
func firstUndecodable(f io.Reader, source string, literal []byte) (line, column int, err error) {
	enc, ok := encoding.Get(source)
	if !ok {
		return 0, 0, fmt.Errorf("unsupported encoding: %s", source)
	}
	decoder := enc.NewDecoder()
	buf := make([]byte, textstream.BufferSize)
	var out [utf8.UTFMax]byte
	line, column = 1, 1
	filled, atEOF := 0, false
	for !atEOF {
		n, readErr := io.ReadFull(f, buf[filled:])
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			return 0, 0, readErr
		}
		atEOF = readErr != nil
		data := buf[:filled+n]
		for len(data) > 0 {
			// Room for three bytes: U+FFFD fills it, so it always comes out alone with exactly its own source bytes.
			nDst, nSrc, terr := decoder.Transform(out[:3], data, atEOF)
			if nDst == 0 && terr == transform.ErrShortDst {
				nDst, nSrc, terr = decoder.Transform(out[:], data, atEOF)
			}
			if string(out[:nDst]) == "\uFFFD" && !bytes.Equal(data[:nSrc], literal) {
				return line, column, nil
			}
			for _, r := range string(out[:nDst]) {
				if r == '\n' {
					line, column = line+1, 1
				} else {
					column++
				}
			}
			data = data[nSrc:]
			if terr != nil && terr != transform.ErrShortDst && terr != transform.ErrShortSrc {
				return 0, 0, terr
			}
			// A character cut by the buffer waits for the rest of it.
			if terr == transform.ErrShortSrc || (nDst == 0 && nSrc == 0) {
				break
			}
		}
		filled = copy(buf, data)
	}
	return 0, 0, nil
}

// compareWriter passes bytes on to w while checking them against the file being replaced.
type compareWriter struct {
	w                io.Writer
	orig             *bufio.Reader
	equal            bool
	stopOnDifference bool
	scratch          []byte
}

func (c *compareWriter) Write(p []byte) (int, error) {
	if c.equal && len(p) > 0 {
		if cap(c.scratch) < len(p) {
			c.scratch = make([]byte, len(p))
		}
		got := c.scratch[:len(p)]
		if _, err := io.ReadFull(c.orig, got); err != nil || !bytes.Equal(got, p) {
			c.equal = false
		}
	}
	if !c.equal && c.stopOnDifference {
		return 0, errOutputDiffers
	}
	return c.w.Write(p)
}

// same reports that everything written matched the original and the original has nothing left.
func (c *compareWriter) same() bool {
	if !c.equal {
		return false
	}
	_, err := c.orig.ReadByte()
	return err == io.EOF
}
