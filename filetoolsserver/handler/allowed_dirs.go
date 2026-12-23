// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"log/slog"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HandleListAllowedDirectories lists all directories accessible to this server
func (h *Handler) HandleListAllowedDirectories(ctx context.Context, req *mcp.CallToolRequest, input ListAllowedDirectoriesInput) (*mcp.CallToolResult, ListAllowedDirectoriesOutput, error) {
	dirs := h.GetAllowedDirectories()
	output := ListAllowedDirectoriesOutput{Directories: dirs}

	slog.Debug("list_allowed_directories response", "count", len(dirs), "dirs", dirs)

	if len(dirs) == 0 {
		output.Message = "No allowed directories, so every file operation will fail: " + h.noDirsReason + ". " +
			"Set " + config.EnvAllowedDirs + " (for the Claude Code plugin under \"env\" in ~/.claude/settings.json, " +
			"for the Codex plugin in the environment Codex runs in), or pass the folders as arguments in the " +
			"server's own entry. Then restart the client."
	}

	return &mcp.CallToolResult{}, output, nil
}
