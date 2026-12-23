// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bufio"
	"context"
	"io"
	"strings"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/text/transform"
)

// LineEndingStyle constants for line ending types.
const (
	LineEndingCRLF  = "crlf"
	LineEndingLF    = "lf"
	LineEndingMixed = "mixed"
	LineEndingNone  = "none"
)

// maxInconsistentLines is how many minority-style lines a detect lists; the rest are counted, so a huge mixed file costs no memory.
const maxInconsistentLines = 1000

// LineEndingInfo holds detected line ending information.
type LineEndingInfo struct {
	Style     string // "crlf", "lf", "mixed", or "none"
	CRLFCount int
	LFCount   int // LF not preceded by CR
}

// DetectLineEndings analyzes data and returns line ending information; generic so text is counted without a copy.
func DetectLineEndings[T string | []byte](data T) LineEndingInfo {
	info := LineEndingInfo{}

	for i := 0; i < len(data); i++ {
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			info.CRLFCount++
			i++ // skip the \n
		} else if data[i] == '\n' {
			info.LFCount++
		}
	}

	info.Style = determineStyle(info.CRLFCount, info.LFCount)
	return info
}

// determineStyle returns the line ending style based on counts.
func determineStyle(crlfCount, lfCount int) string {
	switch {
	case crlfCount == 0 && lfCount == 0:
		return LineEndingNone
	case crlfCount > 0 && lfCount == 0:
		return LineEndingCRLF
	case crlfCount == 0 && lfCount > 0:
		return LineEndingLF
	default:
		return LineEndingMixed
	}
}

// ConvertLineEndings rewrites text to targetStyle. Anything other than "crlf"
// is treated as LF, and mixed input comes out uniform either way.
func ConvertLineEndings(text string, targetStyle string) string {
	hasCRLF := strings.Contains(text, "\r\n")

	if targetStyle == LineEndingCRLF {
		if !hasCRLF {
			return strings.ReplaceAll(text, "\n", "\r\n")
		}
		// Collapse first, so already-CRLF lines do not become CRCRLF.
		normalized := strings.ReplaceAll(text, "\r\n", "\n")
		return strings.ReplaceAll(normalized, "\n", "\r\n")
	}

	if !hasCRLF {
		return text
	}
	return strings.ReplaceAll(text, "\r\n", "\n")
}

// HandleDetectLineEndings detects line ending style and returns inconsistent line numbers.
func (h *Handler) HandleDetectLineEndings(ctx context.Context, req *mcp.CallToolRequest, input DetectLineEndingsInput) (*mcp.CallToolResult, DetectLineEndingsOutput, error) {
	v := h.ValidatePath(input.Path)
	if !v.Ok() {
		return v.Result, DetectLineEndingsOutput{}, nil
	}

	encResult, err := h.resolveEncoding(ctx, input.Encoding, v.Path)
	if err != nil {
		return errorResult(err.Error()), DetectLineEndingsOutput{}, nil
	}

	f, _, err := openRegular(v.Path)
	if err != nil {
		return errorResult("failed to open file: " + err.Error()), DetectLineEndingsOutput{}, nil
	}
	defer f.Close()

	// Scan decoded UTF-8: UTF-16 has a 00 between CR and LF.
	var src io.Reader = f
	if !encoding.IsUTF8(encResult.name) {
		src = transform.NewReader(f, encResult.encoder.NewDecoder())
	}

	// Which style is the minority is known only at the end, so the first lines of each are kept and the rest counted.
	var crlfLines, lfLines []int
	crlfCount, lfCount := 0, 0

	br := bufio.NewReader(src)
	lineNum := 1
	prevWasCR := false
	sawAny := false
	lastWasNewline := false

	for {
		b, err := br.ReadByte()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errorResult("failed to read file: " + err.Error()), DetectLineEndingsOutput{}, nil
		}
		sawAny = true
		lastWasNewline = (b == '\n')

		if b == '\n' {
			if prevWasCR {
				if crlfCount++; len(crlfLines) < maxInconsistentLines {
					crlfLines = append(crlfLines, lineNum)
				}
			} else if lfCount++; len(lfLines) < maxInconsistentLines {
				lfLines = append(lfLines, lineNum)
			}
			lineNum++
		}
		prevWasCR = (b == '\r')
	}

	style := determineStyle(crlfCount, lfCount)
	var inconsistentLines []int
	omitted := 0
	if style == LineEndingMixed {
		inconsistentLines, omitted = lfLines, lfCount-len(lfLines)
		if crlfCount < lfCount {
			inconsistentLines, omitted = crlfLines, crlfCount-len(crlfLines)
		}
	}

	// Total lines: a trailing terminator does not open a new line, and an empty file
	// has none. Matches read_text_file's countLines so both tools agree.
	totalLines := crlfCount + lfCount
	if sawAny && !lastWasNewline {
		totalLines++ // last line has no terminator
	}

	// Marshal as [] rather than null.
	if inconsistentLines == nil {
		inconsistentLines = []int{}
	}

	return &mcp.CallToolResult{}, DetectLineEndingsOutput{
		Style:                    style,
		TotalLines:               totalLines,
		InconsistentLines:        inconsistentLines,
		InconsistentLinesOmitted: omitted,
	}, nil
}
