// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRenameNoReplace(t *testing.T) {
	dir := t.TempDir()
	// Past MAX_PATH, where a raw Windows call needs what os.Rename does for a path on its own.
	deep := filepath.Join(dir, strings.Repeat("d", 120), strings.Repeat("e", 120), strings.Repeat("f", 120))
	if err := os.MkdirAll(deep, 0755); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{dir, deep} {
		from, to := filepath.Join(where, "from.txt"), filepath.Join(where, "to.txt")
		if err := errors.Join(os.WriteFile(from, []byte("from"), 0644), os.WriteFile(to, []byte("to"), 0644)); err != nil {
			t.Fatal(err)
		}
		if err := renameNoReplace(from, to); !errors.Is(err, os.ErrExist) {
			t.Errorf("onto an existing file: err = %v, want one that is os.ErrExist", err)
		}
		if got, _ := os.ReadFile(to); string(got) != "to" {
			t.Errorf("existing destination = %q, want it untouched", got)
		}
		if _, err := os.Stat(from); err != nil {
			t.Errorf("the source should still be there: %v", err)
		}

		free := filepath.Join(where, "free.txt")
		if err := renameNoReplace(from, free); err != nil {
			t.Errorf("onto a free name: %v", err)
		}
		if got, _ := os.ReadFile(free); string(got) != "from" {
			t.Errorf("moved file = %q, want %q", got, "from")
		}
		if _, err := os.Stat(from); !os.IsNotExist(err) {
			t.Errorf("the old name should be gone: %v", err)
		}
	}

	folder, taken := filepath.Join(dir, "folder"), filepath.Join(dir, "taken")
	if err := errors.Join(os.Mkdir(folder, 0755), os.Mkdir(taken, 0755)); err != nil {
		t.Fatal(err)
	}
	// An empty folder is what os.Rename replaces on Unix.
	if err := renameNoReplace(folder, taken); !errors.Is(err, os.ErrExist) {
		t.Errorf("folder onto an existing folder: err = %v, want one that is os.ErrExist", err)
	}
	if err := renameNoReplace(folder, filepath.Join(dir, "renamed")); err != nil {
		t.Errorf("folder onto a free name: %v", err)
	}
}

// meanwhileCtx does, once, what another program might between a tool's last check and its write: the tools ask Done right before they write.
type meanwhileCtx struct {
	context.Context
	once *sync.Once
	do   func()
}

func (c meanwhileCtx) Done() <-chan struct{} {
	c.once.Do(c.do)
	return c.Context.Done()
}

func meanwhile(do func()) context.Context {
	return meanwhileCtx{Context: context.Background(), once: &sync.Once{}, do: do}
}

// A destination that appears after the tool looked is another program's file: copy and move leave it alone.
func TestCopyAndMoveKeepDestinationCreatedMeanwhile(t *testing.T) {
	tools := map[string]func(h *Handler, ctx context.Context, src, dst string) *mcp.CallToolResult{
		"copy_file": func(h *Handler, ctx context.Context, src, dst string) *mcp.CallToolResult {
			r, _, _ := h.HandleCopyFile(ctx, nil, CopyFileInput{Source: src, Destination: dst})
			return r
		},
		"move_file": func(h *Handler, ctx context.Context, src, dst string) *mcp.CallToolResult {
			r, _, _ := h.HandleMoveFile(ctx, nil, MoveFileInput{Source: src, Destination: dst})
			return r
		},
	}
	for name, call := range tools {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			h := NewHandler([]string{dir})
			src, dst := filepath.Join(dir, "src.txt"), filepath.Join(dir, "dst.txt")
			if err := os.WriteFile(src, []byte("ours"), 0644); err != nil {
				t.Fatal(err)
			}
			ctx := meanwhile(func() {
				if err := os.WriteFile(dst, []byte("theirs"), 0644); err != nil {
					t.Error(err)
				}
			})

			result := call(h, ctx, src, dst)
			if !result.IsError || !strings.Contains(hashResultText(result), "destination already exists") {
				t.Errorf("want \"destination already exists\", got error=%v %q", result.IsError, hashResultText(result))
			}
			if got, _ := os.ReadFile(dst); string(got) != "theirs" {
				t.Errorf("destination = %q, want the other program's %q", got, "theirs")
			}
			if got, _ := os.ReadFile(src); string(got) != "ours" {
				t.Errorf("source = %q, want it untouched", got)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 2 {
				t.Errorf("directory contains %v, want only source and destination", entries)
			}
		})
	}
}

// The check that no backup exists comes before the file is staged; one that appears after it is kept too.
func TestBackupCopy_KeepsBackupCreatedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	path, backup := filepath.Join(dir, "a.txt"), filepath.Join(dir, "a.txt.bak")
	if err := errors.Join(os.WriteFile(path, []byte("current"), 0644), os.WriteFile(backup, []byte("only copy"), 0644)); err != nil {
		t.Fatal(err)
	}
	if err := backupCopy(path, backup); !errors.Is(err, os.ErrExist) {
		t.Errorf("err = %v, want one that is os.ErrExist", err)
	}
	if got, _ := os.ReadFile(backup); string(got) != "only copy" {
		t.Errorf("backup = %q, want it untouched", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("directory contains %v, want no temp file left", entries)
	}
}
