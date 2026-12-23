// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

//go:build unix

package handler

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A temp file is created through the umask, so under the usual 022 a rewrite used to take group write away.
func TestRewritesKeepGroupWriteUnderUmask(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	ctx := context.Background()

	tools := map[string]func(h *Handler, path string) (*mcp.CallToolResult, string){
		"write_file": func(h *Handler, path string) (*mcp.CallToolResult, string) {
			r, _, _ := h.HandleWriteFile(ctx, nil, WriteFileInput{Path: path, Content: "new\n"})
			return r, path
		},
		"edit_file": func(h *Handler, path string) (*mcp.CallToolResult, string) {
			r, _, _ := h.HandleEditFile(ctx, nil, EditFileInput{Path: path, Edits: []EditOperation{{OldText: "old", NewText: "new"}}})
			return r, path
		},
		"manage_line_endings": func(h *Handler, path string) (*mcp.CallToolResult, string) {
			r, _, _ := h.HandleChangeLineEndings(ctx, nil, ChangeLineEndingsInput{Path: path, Style: "lf"})
			return r, path
		},
		"copy_file": func(h *Handler, path string) (*mcp.CallToolResult, string) {
			r, _, _ := h.HandleCopyFile(ctx, nil, CopyFileInput{Source: path, Destination: path + ".copy"})
			return r, path + ".copy"
		},
	}
	for name, call := range tools {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			h := NewHandler([]string{dir})
			path := filepath.Join(dir, "shared.txt")
			if err := os.WriteFile(path, []byte("old\r\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0o664); err != nil {
				t.Fatal(err)
			}
			result, written := call(h, path)
			if result.IsError {
				t.Fatalf("call failed: %s", hashResultText(result))
			}
			info, err := os.Stat(written)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o664 {
				t.Errorf("mode = %o, want 664", info.Mode().Perm())
			}
		})
	}
}

// A new file still gets what the umask leaves of the default mode.
func TestHandleWriteFile_NewFileFollowsUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "new.txt")
	if result, _, _ := h.HandleWriteFile(context.Background(), nil, WriteFileInput{Path: path, Content: "x"}); result.IsError {
		t.Fatalf("write failed: %s", hashResultText(result))
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := DefaultFileMode &^ 0o077; info.Mode().Perm() != want {
		t.Errorf("mode = %o, want %o", info.Mode().Perm(), want)
	}
}
