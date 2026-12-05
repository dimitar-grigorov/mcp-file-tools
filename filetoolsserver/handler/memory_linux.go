// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

//go:build linux

package handler

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// systemAvailableMemory is MemAvailable plus free swap, or what the cgroup still allows when that is less.
func systemAvailableMemory() (uint64, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	defer f.Close()

	var available uint64
	found := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 || (fields[0] != "MemAvailable:" && fields[0] != "SwapFree:") {
			continue
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		available += kb * 1024
		found = found || fields[0] == "MemAvailable:"
	}
	if !found {
		return 0, false
	}

	// A container sees the host's meminfo; its own limit is in the cgroup the process belongs to, or one above it.
	if data, err := os.ReadFile("/proc/self/cgroup"); err == nil {
		if left, limited := cgroupHeadroom(string(data), "/sys/fs/cgroup"); limited {
			available = min(available, left)
		}
	}
	return available, true
}
