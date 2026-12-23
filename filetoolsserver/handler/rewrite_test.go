// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Every tool that rewrites a file answers a read-only one the same way, and leaves it as it was.
func TestRewritingToolsRefuseReadOnlyFile(t *testing.T) {
	ctx := context.Background()
	// "Привет" in windows-1251, so convert_encoding has something to convert.
	cyrillic := "\xcf\xf0\xe8\xe2\xe5\xf2\r\nsecond\n"
	tools := []struct {
		name    string
		content string
		call    func(h *Handler, path string) *mcp.CallToolResult
	}{
		{"write_file", "old\n", func(h *Handler, path string) *mcp.CallToolResult {
			r, _, _ := h.HandleWriteFile(ctx, nil, WriteFileInput{Path: path, Content: "new\n"})
			return r
		}},
		{"edit_file", "old\n", func(h *Handler, path string) *mcp.CallToolResult {
			r, _, _ := h.HandleEditFile(ctx, nil, EditFileInput{Path: path, Edits: []EditOperation{{OldText: "old", NewText: "new"}}})
			return r
		}},
		{"manage_bom add", "old\n", func(h *Handler, path string) *mcp.CallToolResult {
			r, _, _ := h.HandleManageBom(ctx, nil, ManageBomInput{Path: path, Action: "add", Encoding: "utf-8"})
			return r
		}},
		{"manage_bom strip", "\uFEFFold\n", func(h *Handler, path string) *mcp.CallToolResult {
			r, _, _ := h.HandleManageBom(ctx, nil, ManageBomInput{Path: path, Action: "strip"})
			return r
		}},
		{"manage_line_endings", "one\r\ntwo\r\n", func(h *Handler, path string) *mcp.CallToolResult {
			r, _, _ := h.HandleChangeLineEndings(ctx, nil, ChangeLineEndingsInput{Path: path, Style: "lf"})
			return r
		}},
		{"convert_encoding", cyrillic, func(h *Handler, path string) *mcp.CallToolResult {
			r, _, _ := h.HandleConvertEncoding(ctx, nil, ConvertEncodingInput{Path: path, From: "windows-1251", To: "utf-8"})
			return r
		}},
	}
	for _, tool := range tools {
		t.Run(tool.name, func(t *testing.T) {
			dir := t.TempDir()
			h := NewHandler([]string{dir})
			path := filepath.Join(dir, "locked.txt")
			if err := os.WriteFile(path, []byte(tool.content), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0444); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(path, 0644) })

			result := tool.call(h, path)
			if !result.IsError || !strings.Contains(hashResultText(result), "file is read-only — STOP") {
				t.Errorf("want the read-only refusal, got error=%v %q", result.IsError, hashResultText(result))
			}
			if strings.Contains(hashResultText(result), ".tmp") {
				t.Errorf("the answer names the temp file: %q", hashResultText(result))
			}
			if got, _ := os.ReadFile(path); string(got) != tool.content {
				t.Errorf("content = %q, want it untouched", got)
			}
			if info, err := os.Stat(path); err != nil || !isReadOnly(info.Mode()) {
				t.Errorf("the file should still be read-only: %v %v", info, err)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 1 {
				t.Errorf("directory contains %v, want only the file", entries)
			}
		})
	}
}

// forceWritable edits a read-only file and leaves it read-only.
func TestHandleEditFile_ForceWritableKeepsFileReadOnly(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "locked.txt")
	if err := os.WriteFile(path, []byte("old\n"), 0444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0644) })

	force := true
	result, output, _ := h.HandleEditFile(context.Background(), nil, EditFileInput{
		Path: path, Edits: []EditOperation{{OldText: "old", NewText: "new"}}, ForceWritable: &force,
	})
	if result.IsError || !output.ReadOnlyCleared {
		t.Fatalf("forced edit failed: %q cleared=%v", hashResultText(result), output.ReadOnlyCleared)
	}
	if got, _ := os.ReadFile(path); string(got) != "new\n" {
		t.Errorf("content = %q, want %q", got, "new\n")
	}
	if info, err := os.Stat(path); err != nil || !isReadOnly(info.Mode()) {
		t.Errorf("the file should still be read-only: %v %v", info, err)
	}
}

// A call cancelled while its content was being staged replaces nothing.
func TestCommit_CancelledWhileStagingLeavesFileUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	target, err := NewHandler([]string{dir}).openTarget(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer target.close()
	ctx, cancel := context.WithCancel(context.Background())
	err = target.commit(ctx, rewriteOptions{}, func(w io.Writer) error {
		cancel()
		_, err := w.Write([]byte("new"))
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Errorf("file = %q, want it untouched", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("directory contains %v, want no temp file left", entries)
	}
}
