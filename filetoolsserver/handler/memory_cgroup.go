// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// cgroupHeadroom is what the process's memory cgroup and its ancestors still allow: the least of limit minus usage, zero when one is used up.
// procCgroup is the text of /proc/self/cgroup, mount the cgroup mount point. limited is false when no level sets a limit.
// No build tag, so the test runs on every platform; only the Linux probe calls it.
func cgroupHeadroom(procCgroup, mount string) (headroom uint64, limited bool) {
	for line := range strings.Lines(procCgroup) {
		// "0::/path" is cgroup v2; "N:cpu,memory:/path" is the v1 memory controller.
		fields := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(fields) != 3 {
			continue
		}
		base, limitFile, usageFile, cacheKey := mount, "memory.max", "memory.current", "inactive_file"
		switch {
		case fields[0] == "0" && fields[1] == "":
		case slices.Contains(strings.Split(fields[1], ","), "memory"):
			base, limitFile, usageFile, cacheKey = filepath.Join(mount, "memory"), "memory.limit_in_bytes", "memory.usage_in_bytes", "total_inactive_file"
		default:
			continue
		}
		// A limit on any ancestor binds too, so walk up to the mount; a level that is not there is skipped.
		for rel := path.Clean("/" + fields[2]); ; rel = path.Dir(rel) {
			dir := filepath.Join(base, filepath.FromSlash(rel))
			limit, okLimit := readUintFile(filepath.Join(dir, limitFile))
			used, okUsed := readUintFile(filepath.Join(dir, usageFile))
			if okLimit && okUsed {
				// Usage counts page cache the kernel gives back on demand; the working set, as kubelet takes it, leaves the inactive part out.
				used -= min(used, statValue(filepath.Join(dir, "memory.stat"), cacheKey))
				left := uint64(0)
				if limit > used {
					left = limit - used
				}
				if !limited || left < headroom {
					headroom, limited = left, true
				}
			}
			if rel == "/" {
				break
			}
		}
	}
	return headroom, limited
}

// readUintFile reads one number; "max" (no limit) and anything unreadable report false.
func readUintFile(name string) (uint64, bool) {
	data, err := os.ReadFile(name)
	if err != nil {
		return 0, false
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	return value, err == nil
}

// statValue reads one "key value" line of a memory.stat file, 0 when it is not there.
func statValue(name, key string) uint64 {
	data, err := os.ReadFile(name)
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(data)) {
		if fields := strings.Fields(line); len(fields) == 2 && fields[0] == key {
			value, _ := strconv.ParseUint(fields[1], 10, 64)
			return value
		}
	}
	return 0
}
