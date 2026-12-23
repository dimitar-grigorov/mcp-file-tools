// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"strings"
	"testing"
)

// The reason is otherwise only on stderr, which neither the model nor a Codex user sees.
func TestListAllowedDirectories_EmptySaysWhy(t *testing.T) {
	h := NewHandler(nil, WithNoDirsReason("refusing working directory /: too broad"))
	_, out, err := h.HandleListAllowedDirectories(context.Background(), nil, ListAllowedDirectoriesInput{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"refusing working directory /: too broad", "MCP_FILE_TOOLS_ALLOWED_DIRS", "Claude Code", "Codex"} {
		if !strings.Contains(out.Message, want) {
			t.Errorf("message lacks %q: %s", want, out.Message)
		}
	}
	if strings.Contains(out.Message, "stderr") {
		t.Errorf("message points at stderr: %s", out.Message)
	}

	h = NewHandler([]string{t.TempDir()})
	if _, out, _ = h.HandleListAllowedDirectories(context.Background(), nil, ListAllowedDirectoriesInput{}); out.Message != "" {
		t.Errorf("message with a folder allowed: %s", out.Message)
	}
}
