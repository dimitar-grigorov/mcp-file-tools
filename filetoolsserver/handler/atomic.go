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

// rewriteTarget is the file one call is about to replace: its lock is held and it is opened once, so what the tool checked is what gets replaced.
type rewriteTarget struct {
	path   string
	file   *os.File    // nil when path does not exist yet
	info   os.FileInfo // nil likewise
	unlock func()
}

// rewriteOptions is what a tool asks of commit besides the new content.
type rewriteOptions struct {
	expectedHash  string // contentHash the file must still have right before it is replaced; empty skips the check
	forceWritable bool   // replace a read-only file, which stays read-only
	backupPath    string // gets a copy of the old content first, unless something is already there
}

const readOnlyStop = "file is read-only — STOP, do NOT retry and do NOT attempt to change file attributes. "

// errReadOnly is the answer of every rewriting tool that has no forceWritable.
var errReadOnly = errors.New(readOnlyStop + "Tell the user: they can make it writable, or skip this file")

// openTarget waits for path's lock and opens the file; a folder, FIFO or device is refused. Without mustExist a missing file is a target to create.
func (h *Handler) openTarget(path string, mustExist bool) (*rewriteTarget, error) {
	t := &rewriteTarget{path: path, unlock: h.fileLocks.lock(path)}
	f, _, err := openRegular(path)
	if err == nil {
		// Of the handle, so the size and mode are those of the file that is read.
		if t.info, err = f.Stat(); err != nil {
			f.Close()
		}
		t.file = f
	}
	if err != nil && (mustExist || !os.IsNotExist(err)) {
		t.unlock()
		return nil, err
	}
	return t, nil
}

func (t *rewriteTarget) close() {
	t.closeFile()
	t.unlock()
}

func (t *rewriteTarget) closeFile() {
	if t.file != nil {
		t.file.Close()
	}
}

// readOnly reports a file its owner may not write.
func (t *rewriteTarget) readOnly() bool {
	return t.info != nil && isReadOnly(t.info.Mode())
}

// commit stages what fill writes in a temp file and renames it over the target, which keeps its mode.
// Nothing is replaced when fill fails, the call was cancelled meanwhile or a check refuses. The error is worded for the model as it is.
func (t *rewriteTarget) commit(ctx context.Context, opts rewriteOptions, fill func(w io.Writer) error) error {
	if t.readOnly() && !opts.forceWritable {
		return errReadOnly
	}
	mode := DefaultFileMode
	if t.info != nil {
		mode = t.info.Mode().Perm()
	}
	// refused is a check's answer, which needs no "failed to write file" in front.
	var refused error
	err := stageAndLand(t.path, mode, fill, func(tempPath string) error {
		// Staging a large file takes a while: a call cancelled meanwhile is not committed.
		if err := ctx.Err(); err != nil {
			return err
		}
		// Windows does not rename over a file this process still holds open.
		t.closeFile()
		// Checked last, right before the rename, to keep the window for another writer small.
		if refused = checkExpectedHashOfFile(opts.expectedHash, t.path); refused != nil {
			return refused
		}
		if t.info != nil {
			if err := restoreMode(tempPath, mode); err != nil {
				return err
			}
		}
		if opts.backupPath != "" {
			if err := backupCopy(t.path, opts.backupPath); errors.Is(err, os.ErrExist) {
				refused = errBackupExists(opts.backupPath)
				return refused
			} else if err != nil {
				return fmt.Errorf("failed to create backup: %w", err)
			}
		}
		// Windows does not rename over a read-only file either. The temp file has the old mode, so the flag is back after the rename.
		if t.readOnly() {
			if err := os.Chmod(t.path, mode|0200); err != nil {
				return fmt.Errorf("failed to clear read-only flag: %w", err)
			}
		}
		// A failed rename leaves the original in place, so the backup still matches it.
		if err := renameOver(tempPath, t.path); err != nil {
			if t.readOnly() {
				_ = os.Chmod(t.path, mode)
			}
			return fmt.Errorf("failed to rename temp file: %w", err)
		}
		return nil
	})
	if refused != nil {
		return refused
	}
	if err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	return nil
}

// stageAndLand streams fill's output into a temp file beside path, so the new content never has to sit in memory, and has land rename it into place.
func stageAndLand(path string, mode os.FileMode, fill func(w io.Writer) error, land func(tempPath string) error) error {
	tempPath, err := generateTempPath(path)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if os.IsNotExist(err) {
		return fmt.Errorf("folder %s does not exist; create it with create_directory first", filepath.Dir(path))
	}
	if err != nil {
		return fmt.Errorf("failed to write temp file: %w", err)
	}
	landed := false
	defer func() {
		if !landed {
			f.Close()
			os.Remove(tempPath)
		}
	}()

	w := bufio.NewWriterSize(f, textstream.BufferSize)
	if err = fill(w); err != nil {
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
	if err = land(tempPath); err != nil {
		return err
	}
	landed = true
	syncParentDir(path)
	return nil
}

// restoreMode gives the staged file the exact mode: creating it went through the umask, which takes group write away.
func restoreMode(tempPath string, mode os.FileMode) error {
	// On Windows the read-only flag is all there is, and creating the file set it.
	if runtime.GOOS == "windows" {
		return nil
	}
	return os.Chmod(tempPath, mode)
}

// copyFileFrom copies f into w starting at offset. The handle is the one the caller inspected, so what it saw is what is copied.
func copyFileFrom(w io.Writer, f *os.File, offset int64) error {
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	_, err := io.Copy(w, f)
	return err
}

// fileHead reads the first n bytes of an open file without moving its position; a shorter file is not an error.
func fileHead(f *os.File, n int) ([]byte, error) {
	head := make([]byte, n)
	read, err := f.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return head[:read], nil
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

// errBackupExists refuses to replace a backup: a repeat run would put an already converted file over the only copy of the original.
func errBackupExists(backupPath string) error {
	return fmt.Errorf("backup %s already exists and may be the only copy of the original. NOTHING was changed. The file may already be converted: read it before retrying, and move the backup aside only if it is not", backupPath)
}

// backupCopy copies path to backupPath, preserving permissions and modification time.
func backupCopy(path, backupPath string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return copyFile(path, backupPath, info.Mode().Perm(), info.ModTime())
}

// copyFile copies src to dst, which must not exist: a file that appeared there meanwhile is not replaced.
func copyFile(src, dst string, mode os.FileMode, modTime time.Time) error {
	srcFile, _, err := openRegular(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()
	return stageAndLand(dst, mode, func(w io.Writer) error {
		_, err := io.Copy(w, srcFile)
		return err
	}, func(tempPath string) error {
		if err := errors.Join(restoreMode(tempPath, mode), os.Chtimes(tempPath, modTime, modTime)); err != nil {
			return err
		}
		return renameNoReplace(tempPath, dst)
	})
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
