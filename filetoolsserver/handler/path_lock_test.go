// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Without the per-file lock most of these edits report success and are lost.
func TestParallelEditsOfOneFileAllLand(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	path := filepath.Join(dir, "unit.pas")
	const edits = 24
	var text strings.Builder
	for i := range edits {
		fmt.Fprintf(&text, "line%02d = old\n", i)
	}
	if err := os.WriteFile(path, []byte(text.String()), 0644); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range edits {
		wg.Go(func() {
			res, _, err := h.HandleEditFile(context.Background(), nil, EditFileInput{
				Path:  path,
				Edits: []EditOperation{{OldText: fmt.Sprintf("line%02d = old", i), NewText: fmt.Sprintf("line%02d = new", i)}},
			})
			if err != nil || res.IsError {
				t.Errorf("edit %d failed: %v %s", i, err, hashResultText(res))
			}
		})
	}
	wg.Wait()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(got), "= new"); n != edits {
		t.Errorf("%d of %d edits are in the file", n, edits)
	}
}

// A move or a BOM change beside an edit: whichever comes first, neither may undo the other.
func TestParallelChangesOfOneFileKeepEachOther(t *testing.T) {
	for i := range 20 {
		dir := t.TempDir()
		h := NewHandler([]string{dir})
		path, moved := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
		if err := os.WriteFile(path, []byte(strings.Repeat("text\n", 2000)), 0644); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			_, _, _ = h.HandleManageLineEndings(context.Background(), nil, ManageLineEndingsInput{Path: path, Action: "convert", Style: "crlf"})
		})
		if i%2 == 0 {
			wg.Go(func() {
				res, _, _ := h.HandleManageBom(context.Background(), nil, ManageBomInput{Path: path, Action: "add", Encoding: "utf-8"})
				if res.IsError {
					t.Errorf("add BOM: %s", hashResultText(res))
				}
			})
			wg.Wait()
			got, err := os.ReadFile(path)
			if err != nil || !strings.HasPrefix(string(got), "\uFEFF") || !strings.Contains(string(got), "\r\n") {
				t.Fatalf("round %d lost a change: err=%v starts %q", i, err, got[:min(len(got), 12)])
			}
			continue
		}
		wg.Go(func() {
			res, _, _ := h.HandleMoveFile(context.Background(), nil, MoveFileInput{Source: path, Destination: moved})
			if res.IsError {
				t.Errorf("move: %s", hashResultText(res))
			}
		})
		wg.Wait()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("round %d: the moved file came back under its old name", i)
		}
	}
}
