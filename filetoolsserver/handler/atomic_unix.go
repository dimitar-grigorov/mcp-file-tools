// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

//go:build !windows

package handler

import (
	"errors"
	"os"
)

// syncDir flushes a directory entry so a completed rename survives a crash.
func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// renameNoReplaceFallback serves a filesystem without a rename that refuses an existing destination. A hard link never replaces one;
// for a folder or a link, or where hard links are missing too, only the check is left, and a destination created right after it is lost.
func renameNoReplaceFallback(from, to string) error {
	if info, err := os.Lstat(from); err == nil && info.Mode().IsRegular() {
		err := os.Link(from, to)
		if err == nil {
			return os.Remove(from)
		}
		if errors.Is(err, os.ErrExist) {
			return err
		}
	}
	if _, err := os.Lstat(to); err == nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrExist}
	}
	return os.Rename(from, to)
}
