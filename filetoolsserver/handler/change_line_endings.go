// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"strings"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// eolConverter rewrites line endings per code unit as the bytes stream through: 1 byte wide for the ASCII-transparent encodings, 2 for UTF-16, 4 for UTF-32.
// It counts on the way, so the same pass over io.Discard answers what the file has. The input must be BOM-free.
type eolConverter struct {
	w            io.Writer
	width        int
	littleEndian bool
	crlf         bool // target style

	unit      []byte // a code unit split across writes
	pendingCR bool   // a CR waiting to learn whether an LF follows
	info      LineEndingInfo
	sawNUL    bool
	size      int64
	err       error
}

func newEOLConverter(w io.Writer, targetStyle string, width int, littleEndian bool) *eolConverter {
	return &eolConverter{w: w, width: width, littleEndian: littleEndian, crlf: targetStyle == LineEndingCRLF}
}

func (c *eolConverter) Write(p []byte) (int, error) {
	n := len(p)
	c.size += int64(n)
	if c.width == 1 {
		c.writeBytes(p)
		return n, c.err
	}
	for len(c.unit) > 0 && len(p) > 0 {
		c.unit = append(c.unit, p[0])
		p = p[1:]
		if len(c.unit) == c.width {
			c.writeUnit(c.unit)
			c.unit = c.unit[:0]
		}
	}
	for ; len(p) >= c.width; p = p[c.width:] {
		c.writeUnit(p[:c.width])
	}
	c.unit = append(c.unit, p...)
	return n, c.err
}

// writeBytes is the 1-byte path, copying the text between line breaks in runs.
func (c *eolConverter) writeBytes(p []byte) {
	if !c.sawNUL && bytes.IndexByte(p, 0) >= 0 {
		c.sawNUL = true
	}
	for len(p) > 0 {
		if c.pendingCR {
			c.pendingCR = false
			if p[0] == '\n' {
				c.info.CRLFCount++
				c.lineBreak()
				p = p[1:]
				continue
			}
			c.put([]byte{'\r'}) // a lone CR is not a line break here
		}
		i := bytes.IndexAny(p, "\r\n")
		if i < 0 {
			c.put(p)
			return
		}
		c.put(p[:i])
		if p[i] == '\r' {
			c.pendingCR = true
		} else {
			c.info.LFCount++
			c.lineBreak()
		}
		p = p[i+1:]
	}
}

func (c *eolConverter) writeUnit(unit []byte) {
	var value uint32
	switch {
	case c.width == 2 && c.littleEndian:
		value = uint32(binary.LittleEndian.Uint16(unit))
	case c.width == 2:
		value = uint32(binary.BigEndian.Uint16(unit))
	case c.littleEndian:
		value = binary.LittleEndian.Uint32(unit)
	default:
		value = binary.BigEndian.Uint32(unit)
	}
	if c.pendingCR {
		c.pendingCR = false
		if value == '\n' {
			c.info.CRLFCount++
			c.lineBreak()
			return
		}
		c.put(c.encode('\r'))
	}
	switch value {
	case '\r':
		c.pendingCR = true
	case '\n':
		c.info.LFCount++
		c.lineBreak()
	default:
		c.put(unit)
	}
}

// encode spells one ASCII character as a code unit.
func (c *eolConverter) encode(ch byte) []byte {
	unit := make([]byte, c.width)
	if c.littleEndian {
		unit[0] = ch
	} else {
		unit[c.width-1] = ch
	}
	return unit
}

func (c *eolConverter) lineBreak() {
	if c.crlf {
		c.put(c.encode('\r'))
	}
	c.put(c.encode('\n'))
}

func (c *eolConverter) put(p []byte) {
	if c.err == nil && len(p) > 0 {
		_, c.err = c.w.Write(p)
	}
}

// finish flushes a trailing CR and reports a write error or a file that is not whole code units.
func (c *eolConverter) finish() error {
	if c.pendingCR {
		c.pendingCR = false
		c.put(c.encode('\r'))
	}
	if c.err != nil {
		return c.err
	}
	if len(c.unit) > 0 {
		return fmt.Errorf("truncated data: %d bytes is not a whole number of %d-byte code units", c.size, c.width)
	}
	return nil
}

// convertWideLineEndings rewrites line endings per code unit, 2 bytes wide for UTF-16 and 4 for UTF-32. Data must be BOM-free.
func convertWideLineEndings(data []byte, targetStyle string, width int, littleEndian bool) ([]byte, error) {
	var out bytes.Buffer
	out.Grow(len(data))
	c := newEOLConverter(&out, targetStyle, width, littleEndian)
	_, _ = c.Write(data)
	if err := c.finish(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// HandleChangeLineEndings converts line endings in a file to the specified style.
func (h *Handler) HandleChangeLineEndings(ctx context.Context, req *mcp.CallToolRequest, input ChangeLineEndingsInput) (*mcp.CallToolResult, ChangeLineEndingsOutput, error) {
	v := h.ValidatePath(input.Path)
	if !v.Ok() {
		return v.Result, ChangeLineEndingsOutput{}, nil
	}
	defer h.fileLocks.lock(v.Path)()

	style := strings.ToLower(input.Style)
	if style != LineEndingLF && style != LineEndingCRLF {
		return errorResult("style must be \"lf\" or \"crlf\""), ChangeLineEndingsOutput{}, nil
	}

	encResult, err := h.resolveEncoding(ctx, input.Encoding, v.Path)
	if err != nil {
		return errorResult(err.Error()), ChangeLineEndingsOutput{}, nil
	}

	// One handle for the BOM, the counting pass and the rewrite: what was checked is what is rewritten.
	f, head, err := openWithHead(v.Path, 4)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), ChangeLineEndingsOutput{}, nil
	}
	defer f.Close()
	fileInfo, err := f.Stat()
	if err != nil {
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), ChangeLineEndingsOutput{}, nil
	}

	// UTF-16 and UTF-32 need code units; every other registered encoding is ASCII-transparent, so its line breaks are the bytes themselves.
	canonical, _ := encoding.Canonical(encResult.name)
	width := codeUnitWidth(canonical)
	bom := bomPrefix(head, canonical)
	convert := func(w io.Writer) (*eolConverter, error) {
		c := newEOLConverter(w, style, width, strings.HasSuffix(canonical, "-le"))
		_, err := io.Copy(c, io.NewSectionReader(f, int64(len(bom)), max(fileInfo.Size()-int64(len(bom)), 0)))
		return c, err
	}

	// A first pass that writes nothing: most calls end here, and every refusal comes before a temp file exists.
	counted, err := convert(io.Discard)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), ChangeLineEndingsOutput{}, nil
	}
	info := counted.info
	originalStyle := determineStyle(info.CRLFCount, info.LFCount)

	if originalStyle == style || originalStyle == LineEndingNone {
		return &mcp.CallToolResult{}, ChangeLineEndingsOutput{
			Message:       fmt.Sprintf("File already uses %s line endings, no changes needed", style),
			OriginalStyle: originalStyle,
			NewStyle:      style,
			LinesChanged:  0,
		}, nil
	}

	var linesChanged int
	if style == LineEndingLF {
		linesChanged = info.CRLFCount
	} else {
		linesChanged = info.LFCount
	}

	// A rewrite at the wrong width corrupts the file: a BOM of another width, or a NUL in 8-bit text, says it would be.
	if _, fileBOM := splitBOM(head); fileBOM.HasBOM && fileBOM.Type != canonical && (width > 1 || codeUnitWidth(fileBOM.Type) > 1) {
		return errorResult(checkBOMConflict(fileBOM, encResult.name).Error()), ChangeLineEndingsOutput{}, nil
	}
	if width == 1 && counted.sawNUL {
		return errorResult(fmt.Sprintf("file has NUL bytes, so it is not %s text; pass encoding if it is UTF-16 or UTF-32 without a BOM", encResult.name)), ChangeLineEndingsOutput{}, nil
	}
	if err := counted.finish(); err != nil {
		return errorResult(fmt.Sprintf("failed to convert %s line endings: %v", canonical, err)), ChangeLineEndingsOutput{}, nil
	}

	if r := cancelled(ctx); r != nil {
		return r, ChangeLineEndingsOutput{}, nil
	}

	err = rewriteFileFrom(ctx, v.Path, func(w io.Writer) error {
		defer f.Close() // gone before the rename over it
		if _, err := w.Write(bom); err != nil {
			return err
		}
		c, err := convert(w)
		if err != nil {
			return err
		}
		return c.finish()
	})
	if err != nil {
		return errorResult(fmt.Sprintf("failed to write file: %v", err)), ChangeLineEndingsOutput{}, nil
	}

	return &mcp.CallToolResult{}, ChangeLineEndingsOutput{
		Message:       fmt.Sprintf("Converted %s from %s to %s (%d lines changed)", input.Path, originalStyle, style, linesChanged),
		OriginalStyle: originalStyle,
		NewStyle:      style,
		LinesChanged:  linesChanged,
	}, nil
}

// codeUnitWidth is the byte width of one code unit: 2 for UTF-16, 4 for UTF-32, 1 for the rest.
func codeUnitWidth(canonical string) int {
	switch {
	case strings.HasPrefix(canonical, "utf-16-"):
		return 2
	case strings.HasPrefix(canonical, "utf-32-"):
		return 4
	}
	return 1
}

// bomPrefix returns the leading BOM bytes when they match the given encoding.
func bomPrefix(data []byte, canonical string) []byte {
	result, found := encoding.DetectBOM(data)
	if !found || result.Charset != canonical {
		return nil
	}
	return data[:encoding.BOMSize(result.Charset)]
}
