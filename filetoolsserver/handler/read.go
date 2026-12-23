// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/textstream"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (h *Handler) HandleReadTextFile(ctx context.Context, req *mcp.CallToolRequest, input ReadTextFileInput) (*mcp.CallToolResult, ReadTextFileOutput, error) {
	v := h.ValidatePath(input.Path)
	if !v.Ok() {
		return v.Result, ReadTextFileOutput{}, nil
	}

	encResult, err := h.resolveEncoding(ctx, input.Encoding, v.Path)
	if err != nil {
		return errorResult(err.Error()), ReadTextFileOutput{}, nil
	}

	rng := readRange{
		offset:      input.Offset,
		limit:       input.Limit,
		paged:       input.Offset != nil || input.Limit != nil,
		lineNumbers: input.LineNumbers,
		maxBytes:    h.wholeReadLimit,
		sniffBinary: input.Encoding == "",
	}
	if input.MaxCharacters != nil && *input.MaxCharacters > 0 {
		rng.maxCharacters = *input.MaxCharacters
	}
	read, err := readTextStream(v.Path, encResult, rng)
	if err != nil {
		// Not an error: the model asked what is in the file, and "a binary" is the answer.
		if errors.Is(err, ErrBinaryFile) {
			return &mcp.CallToolResult{}, binaryReadOutput(v.Path, encResult), nil
		}
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), ReadTextFileOutput{}, nil
	}
	content, totalLines, fileSizeBytes := read.content, read.totalLines, read.size
	startLine, endLine, lineEndings := read.startLine, read.endLine, read.lineEndings

	// maxCharacters counts runes, not bytes, and cuts on a rune boundary.
	truncated := false
	nextOffset := 0
	if read.firstPart {
		truncated, nextOffset = true, endLine+1
		if read.cutInLine {
			content += fmt.Sprintf("\n\n[TRUNCATED inside line %d, which is longer than %d bytes. File has %d lines, %d bytes. Continue with offset=%d, or search the line with grep_text_files.]",
				endLine, firstPartBytes, totalLines, fileSizeBytes, nextOffset)
		} else {
			content += fmt.Sprintf("\n[TRUNCATED after line %d: the text is too large for one result. File has %d lines, %d bytes. Continue with offset=%d and a limit.]",
				endLine, totalLines, fileSizeBytes, nextOffset)
		}
	}
	if rng.maxCharacters > 0 && utf8.RuneCountInString(content) > rng.maxCharacters {
		runeCount := 0
		byteIdx := 0
		for byteIdx < len(content) && runeCount < rng.maxCharacters {
			_, size := utf8.DecodeRuneInString(content[byteIdx:])
			byteIdx += size
			runeCount++
		}
		content = content[:byteIdx]
		content += fmt.Sprintf("\n\n[TRUNCATED at %d characters. File has %d lines, %d bytes. Use offset/limit for specific ranges.]",
			rng.maxCharacters, totalLines, fileSizeBytes)
		truncated = true
	}

	output := ReadTextFileOutput{
		Content:       content,
		TotalLines:    totalLines,
		FileSizeBytes: fileSizeBytes,
		StartLine:     startLine,
		EndLine:       endLine,
		Truncated:     truncated,
		NextOffset:    nextOffset,
		ContentHash:   read.hash,
	}
	if encResult.autoDetected {
		output.DetectedEncoding = encResult.detectedEncoding
		output.EncodingConfidence = encResult.encodingConfidence
	}
	var hints []string
	if lineEndings.Style == LineEndingMixed {
		hints = append(hints, fmt.Sprintf(
			`This file has MIXED line endings (%d CRLF, %d LF) — tell the user, and use manage_line_endings action="convert" to normalise it.`,
			lineEndings.CRLFCount, lineEndings.LFCount))
	}
	// Never on a fallback: the file is utf-8 only because detection gave up, and the hint would send the model to tools that cannot read it.
	if !encResult.fromFallback && read.validUTF8 && read.nonASCII && !read.bom.HasBOM {
		if hint := h.plainUTF8HintOnce(v.Path); hint != "" {
			hints = append(hints, hint)
		}
	}
	if encResult.fallbackHint != "" {
		hints = append(hints, encResult.fallbackHint)
	} else if encResult.autoDetected && encoding.IsUTF8(encResult.name) && !read.validUTF8 {
		// Also when detection was sure: it reads samples, and the bad bytes may lie between them.
		hints = append(hints, undetectedLegacyHint)
	}
	// Only a large text held whole is measured: the text, and the two copies the SDK makes to send it.
	if held := int64(len(read.content)); held >= largeFileFrom {
		if warning := measureMemory("read_text_file", input.Path, fileSizeBytes, uint64(held)*3, "in memory").warning(); warning != "" {
			hints = append(hints, warning)
		}
	} else if fileSizeBytes >= largeFileFrom {
		slog.Info("large file operation", "operation", "read_text_file", "path", input.Path, "size", fileSizeBytes, "how", "streamed", "returnedBytes", held)
	}
	output.Hint = strings.Join(hints, " ")

	return &mcp.CallToolResult{}, output, nil
}

// binaryReadOutput answers a read of a binary file: what it is, and how to decode it anyway.
func binaryReadOutput(path string, enc encodingResult) ReadTextFileOutput {
	out := ReadTextFileOutput{Binary: true}
	if info, err := os.Stat(path); err == nil {
		out.FileSizeBytes = info.Size()
	}
	where := ""
	if head, err := readFileHead(path, textstream.SniffSize); err == nil {
		if at := bytes.IndexByte(head, 0); at >= 0 {
			where = fmt.Sprintf(", first NUL byte at offset %d", at)
		}
	}
	out.Content = fmt.Sprintf("[Binary file, not text: %d bytes%s. Nothing was decoded. "+
		"If it is UTF-16 or UTF-32 text without a BOM, read it again with encoding set (utf-16-le, utf-16-be, utf-32-le, utf-32-be); "+
		"any explicit encoding forces decoding.]", out.FileSizeBytes, where)
	if enc.autoDetected {
		out.DetectedEncoding = enc.detectedEncoding
		out.EncodingConfidence = enc.encodingConfidence
	}
	return out
}
