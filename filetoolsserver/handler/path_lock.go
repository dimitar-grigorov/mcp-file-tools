// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"hash/fnv"
	"slices"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"
)

// pathLocks makes calls that change the same file take turns. A client may send several at once; two edits would both read the old text,
// and the second to write would erase the first while both report success.
// A fixed set of locks picked by the path's hash, so nothing is kept per file; two files that share one only wait for each other.
type pathLocks [64]sync.Mutex

// lock waits for the locks of the given validated paths and returns their unlock. They are taken in index order, so two calls cannot wait on each other.
func (l *pathLocks) lock(paths ...string) func() {
	var picked []uint32
	for _, p := range paths {
		sum := fnv.New32a()
		// Windows and macOS name one file in several ways: by case, and macOS also by composed or decomposed letters.
		_, _ = sum.Write([]byte(norm.NFC.String(strings.ToLower(p))))
		picked = append(picked, sum.Sum32()%uint32(len(l)))
	}
	slices.Sort(picked)
	picked = slices.Compact(picked)
	for _, i := range picked {
		l[i].Lock()
	}
	return func() {
		for _, i := range picked {
			l[i].Unlock()
		}
	}
}
