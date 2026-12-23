// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/security"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HandleMoveFile moves or renames a file or directory.
func (h *Handler) HandleMoveFile(ctx context.Context, req *mcp.CallToolRequest, input MoveFileInput) (*mcp.CallToolResult, MoveFileOutput, error) {
	src, dst := h.ValidateMoveSourceDest(input.Source, input.Destination)
	if !src.Ok() {
		return src.Result, MoveFileOutput{}, nil
	}
	if !dst.Ok() {
		return dst.Result, MoveFileOutput{}, nil
	}
	// An edit under way would bring the old name back.
	defer h.fileLocks.lock(src.Path, dst.Path)()

	srcInfo, err := os.Lstat(src.Path)
	if os.IsNotExist(err) {
		return errorResult(fmt.Sprintf("source does not exist: %s", input.Source)), MoveFileOutput{}, nil
	}

	// A destination that is the source under another case is the one thing this rename may replace.
	rename := renameNoReplace
	// Lstat counts a dangling symlink as present.
	if dstInfo, err := os.Lstat(dst.Path); err == nil {
		// The validated path carries the old spelling, so the new name comes from the request.
		newName := filepath.Base(security.Unquote(input.Destination))
		if caseOnlyRename(src.Path, dst.Path, newName, srcInfo, dstInfo) {
			dst.Path = filepath.Join(filepath.Dir(src.Path), newName)
			rename = os.Rename
		} else {
			return errorResult(fmt.Sprintf("destination already exists: %s", input.Destination)), MoveFileOutput{}, nil
		}
	} else if !os.IsNotExist(err) {
		return errorResult(fmt.Sprintf("failed to inspect destination: %v", err)), MoveFileOutput{}, nil
	}

	if r := cancelled(ctx); r != nil {
		return r, MoveFileOutput{}, nil
	}

	if err := rename(src.Path, dst.Path); errors.Is(err, os.ErrExist) {
		// Created after the check above.
		return errorResult(fmt.Sprintf("destination already exists: %s", input.Destination)), MoveFileOutput{}, nil
	} else if err != nil {
		return errorResult(fmt.Sprintf("failed to move file: %v", err)), MoveFileOutput{}, nil
	}

	message := fmt.Sprintf("Successfully moved %s to %s", input.Source, input.Destination)
	return &mcp.CallToolResult{}, MoveFileOutput{Message: message}, nil
}

// caseOnlyRename reports a rename that changes only the case of the name, where the destination found is the source itself and not a hard link to it in another folder.
// Not on Linux, where a hard link differing in case is another entry and renaming onto it does nothing.
func caseOnlyRename(srcPath, dstPath, newName string, srcInfo, dstInfo os.FileInfo) bool {
	if runtime.GOOS == "linux" || srcInfo == nil || !os.SameFile(srcInfo, dstInfo) {
		return false
	}
	srcDir, err := os.Stat(filepath.Dir(srcPath))
	if err != nil {
		return false
	}
	dstDir, err := os.Stat(filepath.Dir(dstPath))
	if err != nil || !os.SameFile(srcDir, dstDir) {
		return false
	}
	oldName := filepath.Base(srcPath)
	return oldName != newName && strings.EqualFold(oldName, newName)
}
