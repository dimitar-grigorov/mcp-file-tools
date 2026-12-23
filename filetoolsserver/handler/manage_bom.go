// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The encodings encoding.BOMBytesFor knows, named for the error messages.
const bomEncodingNames = "utf-8, utf-16-le, utf-16-be, utf-32-le, utf-32-be"

// HandleManageBom detects, strips, or adds a Unicode BOM (Byte Order Mark).
func (h *Handler) HandleManageBom(ctx context.Context, req *mcp.CallToolRequest, input ManageBomInput) (*mcp.CallToolResult, ManageBomOutput, error) {
	v := h.ValidatePath(input.Path)
	if !v.Ok() {
		return v.Result, ManageBomOutput{}, nil
	}

	switch strings.ToLower(strings.TrimSpace(input.Action)) {
	case "detect":
		return h.bomDetect(v.Path)
	case "strip":
		defer h.fileLocks.lock(v.Path)()
		return h.bomStrip(ctx, v.Path)
	case "add":
		enc := strings.ToLower(input.Encoding)
		if enc == "" {
			return errorResult(`encoding is required for "add" action (` + bomEncodingNames + `)`), ManageBomOutput{}, nil
		}
		// An encoding has a BOM exactly when BOMBytesFor knows one for it.
		bom := encoding.BOMBytesFor(enc)
		if len(bom) == 0 {
			return errorResult(fmt.Sprintf("unsupported BOM encoding %q — valid: %s", enc, bomEncodingNames)), ManageBomOutput{}, nil
		}
		defer h.fileLocks.lock(v.Path)()
		return h.bomAdd(ctx, v.Path, enc, bom)
	}
	return errorResult(`action must be "detect", "strip", or "add"`), ManageBomOutput{}, nil
}

// bomDetect reads the first 4 bytes and checks for a BOM.
func (h *Handler) bomDetect(path string) (*mcp.CallToolResult, ManageBomOutput, error) {
	data, err := readFileHead(path, 4)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), ManageBomOutput{}, nil
	}

	result, found := encoding.DetectBOM(data)
	if !found {
		return &mcp.CallToolResult{}, ManageBomOutput{
			Message: "No BOM detected",
			HasBOM:  false,
			Changed: false,
		}, nil
	}

	return &mcp.CallToolResult{}, ManageBomOutput{
		Message:  fmt.Sprintf("BOM detected: %s (%d bytes)", result.Charset, encoding.BOMSize(result.Charset)),
		HasBOM:   true,
		BOMType:  result.Charset,
		BOMBytes: encoding.BOMSize(result.Charset),
		Changed:  false,
	}, nil
}

// bomStrip removes the BOM if present, otherwise returns a no-op result.
func (h *Handler) bomStrip(ctx context.Context, path string) (*mcp.CallToolResult, ManageBomOutput, error) {
	f, head, err := openWithHead(path, 4)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), ManageBomOutput{}, nil
	}

	defer f.Close()

	result, found := encoding.DetectBOM(head)
	if !found {
		return &mcp.CallToolResult{}, ManageBomOutput{
			Message: "No BOM found, nothing to strip",
			HasBOM:  false,
			Changed: false,
		}, nil
	}

	bomSize := encoding.BOMSize(result.Charset)

	if r := cancelled(ctx); r != nil {
		return r, ManageBomOutput{}, nil
	}

	// Streamed past the BOM: the change is at most four bytes, whatever the file's size.
	err = rewriteFileFrom(ctx, path, func(w io.Writer) error { return copyOpenFileFrom(w, f, int64(bomSize)) })
	if err != nil {
		return errorResult(fmt.Sprintf("failed to write file: %v", err)), ManageBomOutput{}, nil
	}

	return &mcp.CallToolResult{}, ManageBomOutput{
		Message:  fmt.Sprintf("Stripped %s BOM (%d bytes) from %s", result.Charset, bomSize, path),
		HasBOM:   false,
		BOMType:  result.Charset,
		BOMBytes: bomSize,
		Changed:  true,
	}, nil
}

// bomAdd prepends a BOM for the given encoding. Fails if a BOM already exists.
func (h *Handler) bomAdd(ctx context.Context, path string, enc string, bomBytes []byte) (*mcp.CallToolResult, ManageBomOutput, error) {
	f, head, err := openWithHead(path, 4)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to read file: %v", err)), ManageBomOutput{}, nil
	}
	defer f.Close()

	if existingResult, found := encoding.DetectBOM(head); found {
		return errorResult(fmt.Sprintf("file already has a %s BOM — strip it first if you want to change it", existingResult.Charset)), ManageBomOutput{}, nil
	}

	if r := cancelled(ctx); r != nil {
		return r, ManageBomOutput{}, nil
	}

	err = rewriteFileFrom(ctx, path, func(w io.Writer) error {
		if _, err := w.Write(bomBytes); err != nil {
			return err
		}
		return copyOpenFileFrom(w, f, 0)
	})
	if err != nil {
		return errorResult(fmt.Sprintf("failed to write file: %v", err)), ManageBomOutput{}, nil
	}

	return &mcp.CallToolResult{}, ManageBomOutput{
		Message:  fmt.Sprintf("Added %s BOM (%d bytes) to %s", enc, len(bomBytes), path),
		HasBOM:   true,
		BOMType:  enc,
		BOMBytes: len(bomBytes),
		Changed:  true,
	}, nil
}

// openWithHead opens path and reads its first n bytes from the handle the caller goes on to copy from:
// a second open could be a different file by then, and the BOM found in one would be cut from the other.
func openWithHead(path string, n int) (*os.File, []byte, error) {
	f, _, err := openRegular(path)
	if err != nil {
		return nil, nil, err
	}
	head := make([]byte, n)
	read, err := f.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		f.Close()
		return nil, nil, err
	}
	return f, head[:read], nil
}

// readFileHead reads up to n bytes from the beginning of a file.
func readFileHead(path string, n int) ([]byte, error) {
	f, _, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	buf := make([]byte, n)
	read, err := io.ReadFull(f, buf)
	// A file shorter than n, empty included, is not an error.
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	return buf[:read], nil
}
