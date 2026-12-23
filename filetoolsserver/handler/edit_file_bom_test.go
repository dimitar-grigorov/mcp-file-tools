// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The BOM is no part of line 1: an edit that starts there matches as on any other line, and the BOM stays.
func TestHandleEditFile_BOMIsNotPartOfFirstLine(t *testing.T) {
	const original = "\uFEFFfirst line\r\nsecond line\r\n"
	const want = "\uFEFFFIRST\r\nsecond line\r\n"
	inputs := map[string]EditFileInput{
		"patch hunk at line 1":       {Patch: "--- a\n+++ a\n@@ -1,2 +1,2 @@\n-first line\n+FIRST\n second line\n"},
		"whitespace-flexible edit":   {Edits: []EditOperation{{OldText: "  first line\nsecond line", NewText: "FIRST\nsecond line"}}},
		"oldText carrying the BOM":   {Edits: []EditOperation{{OldText: "\uFEFFfirst line", NewText: "\uFEFFFIRST"}}},
		"patch lines carrying a BOM": {Patch: "--- a\n+++ a\n@@ -1,2 +1,2 @@\n-\uFEFFfirst line\n+\uFEFFFIRST\n second line\n"},
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			h := NewHandler([]string{dir})
			path := filepath.Join(dir, "bom.txt")
			if err := os.WriteFile(path, []byte(original), 0644); err != nil {
				t.Fatal(err)
			}
			input.Path = path
			result, _, _ := h.HandleEditFile(context.Background(), nil, input)
			if result.IsError {
				t.Fatalf("edit failed: %s", hashResultText(result))
			}
			if strings.Contains(hashResultText(result), "\uFEFF") {
				t.Errorf("the diff shows the BOM as text of line 1: %q", hashResultText(result))
			}
			if got, _ := os.ReadFile(path); string(got) != want {
				t.Errorf("file = %q, want %q", got, want)
			}
		})
	}
}

// A legacy encoding named for a file with a UTF-8 BOM would put single bytes under that BOM.
func TestHandleEditFile_ExplicitEncodingAgainstBOMIsRefused(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "bom.txt")
	original := []byte("\uFEFFname = 'Петър'\n")
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}

	result, _, _ := h.HandleEditFile(context.Background(), nil, EditFileInput{
		Path: path, Encoding: "windows-1251", Edits: []EditOperation{{OldText: "name", NewText: "име"}},
	})
	if !result.IsError || !strings.Contains(hashResultText(result), "BOM") {
		t.Errorf("want a refusal naming the BOM, got error=%v %q", result.IsError, hashResultText(result))
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, original) {
		t.Errorf("file = %q, want it untouched", got)
	}

	// The encoding the BOM stands for is no conflict.
	result, _, _ = h.HandleEditFile(context.Background(), nil, EditFileInput{
		Path: path, Encoding: "utf-8", Edits: []EditOperation{{OldText: "name", NewText: "име"}},
	})
	if got, _ := os.ReadFile(path); result.IsError || string(got) != "\uFEFFиме = 'Петър'\n" {
		t.Errorf("utf-8 edit: error=%v %q, file %q", result.IsError, hashResultText(result), got)
	}
}
