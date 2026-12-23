// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/textstream"
)

const tempFileSuffixBytes = 16

// rewriteFile replaces a file's contents, keeping its permissions (DefaultFileMode if absent).
func rewriteFile(path string, data []byte) error {
	return atomicWriteFile(path, data, getFileMode(path))
}

// rewriteFileFrom is rewriteFile for content that fill streams instead of holding.
// Staging a large file takes a while: a call cancelled meanwhile is not committed.
func rewriteFileFrom(ctx context.Context, path string, fill func(w io.Writer) error) error {
	return atomicWriteFrom(path, getFileMode(path), func(w io.Writer) (bool, string, error) {
		if err := fill(w); err != nil {
			return false, "", err
		}
		if err := ctx.Err(); err != nil {
			return false, "", err
		}
		return true, "", nil
	})
}

// copyOpenFileFrom copies f into w starting at offset and closes it, before the caller renames over its path.
// The handle is the one the caller inspected, so what it saw is what is copied.
func copyOpenFileFrom(w io.Writer, f *os.File, offset int64) error {
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	_, err := io.Copy(w, f)
	return err
}

// atomicWriteFile writes data atomically using temp file + rename.
func atomicWriteFile(path string, data []byte, mode os.FileMode) error {
	return atomicWriteWithBackup(path, data, mode, "")
}

// atomicWriteWithBackup writes data atomically, staging the backup as a copy so
// the target is never absent and the previous backup lives until the new one lands.
func atomicWriteWithBackup(path string, data []byte, mode os.FileMode, backupPath string) error {
	return atomicWriteFrom(path, mode, func(w io.Writer) (bool, string, error) {
		if _, err := w.Write(data); err != nil {
			return false, "", fmt.Errorf("failed to write temp file: %w", err)
		}
		return true, backupPath, nil
	})
}

// atomicWriteFrom streams fill's output into a temp file beside path and renames it over path, so the new content never has to sit in memory.
// fill returns commit=false to leave path untouched, and may name a backup to stage as a copy first. Its error comes back unwrapped.
func atomicWriteFrom(path string, mode os.FileMode, fill func(w io.Writer) (commit bool, backupPath string, err error)) (err error) {
	tempPath, err := generateTempPath(path)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("failed to write temp file: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			f.Close()
			os.Remove(tempPath)
		}
	}()

	w := bufio.NewWriterSize(f, textstream.BufferSize)
	commit, backupPath, err := fill(w)
	if err != nil || !commit {
		return err
	}
	// Flushed to disk before the rename, so a crash never leaves a short file under the real name.
	if err = w.Flush(); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("failed to write temp file: %w", err)
	}

	if backupPath != "" {
		if err = backupCopy(path, backupPath); err != nil {
			return fmt.Errorf("failed to create backup: %w", err)
		}
	}

	// A failed rename leaves the original in place, so the backup still matches it.
	if err = renameOver(tempPath, path); err != nil {
		return fmt.Errorf("failed to rename temp file: %w", err)
	}
	committed = true

	syncParentDir(path)
	return nil
}

// renameOver renames temp over path. On Windows it fails while an antivirus, an indexer or an editor has path open, so it is tried again for about half a second.
// It gives up as soon as path is no longer the file it was: whoever held it has saved something, and temp was made from the text before that.
func renameOver(temp, path string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(temp, path)
	}
	before, statErr := os.Stat(path)
	err := os.Rename(temp, path)
	// Without a target to compare with, or with a read-only one, waiting cannot help.
	if err == nil || statErr != nil || isReadOnly(before.Mode()) {
		return err
	}
	for wait := 10 * time.Millisecond; wait <= 320*time.Millisecond && heldOpen(err); wait *= 2 {
		time.Sleep(wait)
		now, statErr := os.Stat(path)
		if statErr != nil || !os.SameFile(before, now) || now.Size() != before.Size() || !now.ModTime().Equal(before.ModTime()) {
			return fmt.Errorf("another program changed the file meanwhile, nothing was written; read it again: %w", err)
		}
		if err = os.Rename(temp, path); err == nil {
			return nil
		}
	}
	return err
}

// heldOpen reports the two Windows errors a rename gives while another handle is open on the target.
func heldOpen(err error) bool {
	const accessDenied, sharingViolation = syscall.Errno(5), syscall.Errno(32)
	return errors.Is(err, accessDenied) || errors.Is(err, sharingViolation)
}

// backupCopy copies path to backupPath, preserving permissions and modification time.
func backupCopy(path, backupPath string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return copyFile(path, backupPath, info.Mode().Perm(), info.ModTime())
}

// syncParentDir persists the entry a rename just created. Best effort: the rename already succeeded.
func syncParentDir(path string) {
	if err := syncDir(filepath.Dir(path)); err != nil {
		slog.Debug("failed to sync directory after rename", "path", path, "error", err)
	}
}

// generateTempPath returns a random sibling of target, so the rename stays on one filesystem and is atomic.
func generateTempPath(target string) (string, error) {
	randBytes := make([]byte, tempFileSuffixBytes)
	if _, err := rand.Read(randBytes); err != nil {
		return "", fmt.Errorf("failed to generate temp filename: %w", err)
	}
	return fmt.Sprintf("%s.%s.tmp", target, hex.EncodeToString(randBytes)), nil
}
