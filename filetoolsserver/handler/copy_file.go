// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HandleCopyFile copies a file to a new location.
func (h *Handler) HandleCopyFile(ctx context.Context, req *mcp.CallToolRequest, input CopyFileInput) (*mcp.CallToolResult, CopyFileOutput, error) {
	src, dst := h.ValidateSourceDest(input.Source, input.Destination)
	if !src.Ok() {
		return src.Result, CopyFileOutput{}, nil
	}
	if !dst.Ok() {
		return dst.Result, CopyFileOutput{}, nil
	}
	defer h.fileLocks.lock(dst.Path)()

	srcInfo, err := os.Stat(src.Path)
	if os.IsNotExist(err) {
		return errorResult(fmt.Sprintf("source does not exist: %s", input.Source)), CopyFileOutput{}, nil
	}
	if err != nil {
		return errorResult(fmt.Sprintf("failed to access source: %v", err)), CopyFileOutput{}, nil
	}

	if srcInfo.IsDir() {
		return errorResult("source is a directory, only files can be copied"), CopyFileOutput{}, nil
	}

	if _, err := os.Stat(dst.Path); err == nil {
		return errorResult(fmt.Sprintf("destination already exists: %s", input.Destination)), CopyFileOutput{}, nil
	}

	if r := cancelled(ctx); r != nil {
		return r, CopyFileOutput{}, nil
	}

	if err := copyFile(src.Path, dst.Path, srcInfo.Mode().Perm(), srcInfo.ModTime()); errors.Is(err, os.ErrExist) {
		// Created after the check above.
		return errorResult(fmt.Sprintf("destination already exists: %s", input.Destination)), CopyFileOutput{}, nil
	} else if err != nil {
		return errorResult(fmt.Sprintf("failed to copy file: %v", err)), CopyFileOutput{}, nil
	}

	message := fmt.Sprintf("Successfully copied %s to %s", input.Source, input.Destination)
	return &mcp.CallToolResult{}, CopyFileOutput{Message: message}, nil
}
