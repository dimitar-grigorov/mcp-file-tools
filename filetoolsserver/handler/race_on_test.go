// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

//go:build race

package handler

// raceBuild: under -race sync.Pool drops items at random, so regexp allocates a matcher per call and a bound on what grep allocated says nothing.
const raceBuild = true
