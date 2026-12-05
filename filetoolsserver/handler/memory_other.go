// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

//go:build !windows && !linux

package handler

// systemAvailableMemory is unknown here, so nothing is ever held back on its account.
func systemAvailableMemory() (uint64, bool) { return 0, false }
