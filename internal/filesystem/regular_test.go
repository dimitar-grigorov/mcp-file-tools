// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package filesystem

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenRegular(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := OpenRegular(dir); !errors.Is(err, ErrNotRegularFile) {
		t.Errorf("a directory: %v, want ErrNotRegularFile", err)
	}
	if _, _, err := OpenRegular(filepath.Join(dir, "none")); !os.IsNotExist(err) {
		t.Errorf("a missing file: %v, want not-exist", err)
	}
}
