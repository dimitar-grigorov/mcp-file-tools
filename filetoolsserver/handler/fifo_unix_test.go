// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

//go:build unix

package handler

import (
	"context"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Opening a FIFO nobody writes to blocks forever.
func TestFIFODoesNotHang(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("cannot make a FIFO here: %v", err)
	}
	h := NewHandler([]string{dir})
	ctx := context.Background()

	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, out, _ := h.HandleTree(ctx, nil, TreeInput{Path: dir, ShowEncoding: true}); !strings.Contains(out.Tree, "pipe") {
			t.Errorf("tree = %q", out.Tree)
		}
		if res, _, _ := h.HandleDetectEncoding(ctx, nil, DetectEncodingInput{Path: fifo}); !res.IsError {
			t.Error("detect_encoding took a FIFO for a file")
		}
		if res, _, _ := h.HandleReadTextFile(ctx, nil, ReadTextFileInput{Path: fifo}); !res.IsError {
			t.Error("read_text_file took a FIFO for a file")
		}
		if res, _, _ := h.HandleDetectLineEndings(ctx, nil, DetectLineEndingsInput{Path: fifo, Encoding: "utf-8"}); !res.IsError {
			t.Error("manage_line_endings took a FIFO for a file")
		}
		if res, _, _ := h.HandleCopyFile(ctx, nil, CopyFileInput{Source: fifo, Destination: filepath.Join(dir, "copy")}); !res.IsError {
			t.Error("copy_file took a FIFO for a file")
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a tool hangs on a FIFO")
	}
}
