// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package filesystem

import (
	"fmt"
	"os"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/errkind"
)

// ErrNotRegularFile is returned for a directory, FIFO, socket or device.
var ErrNotRegularFile = errkind.New(errkind.Filesystem, "not a regular file")

// OpenRegular opens path for reading; a FIFO or device would block or never end, so only regular files pass.
func OpenRegular(path string) (*os.File, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is %w", path, ErrNotRegularFile)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	return f, info, nil
}
