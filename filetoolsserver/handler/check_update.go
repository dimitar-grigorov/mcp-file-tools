// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"time"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/install"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/updater"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CheckUpdateInput is the input for check_for_updates.
type CheckUpdateInput struct {
	Force bool `json:"force,omitempty"`
}

// CheckUpdateOutput returns current and latest version info.
type CheckUpdateOutput struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	UpdateMessage  string `json:"updateMessage,omitempty"`
	Changes        string `json:"changes,omitempty"`
	InstallMethod  string `json:"installMethod"`
}

// NewCheckUpdateHandler: cached result by default (max 1 GitHub API call per 30 min); force=true bypasses it.
func (h *Handler) NewCheckUpdateHandler(version string) mcp.ToolHandlerFor[CheckUpdateInput, CheckUpdateOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, input CheckUpdateInput) (*mcp.CallToolResult, CheckUpdateOutput, error) {
		h.updateNotice.Store(&noticeDelivered) // this result tells it
		env := h.installEnv(req.Session)
		msg := updater.Check(ctx, version, input.Force, env)
		changes := ""
		if msg != "" {
			changes = updater.Changes(ctx, version)
		}
		latest := updater.CachedLatestVersion()
		if latest == "" {
			latest = version
		}

		return &mcp.CallToolResult{}, CheckUpdateOutput{
			CurrentVersion: version,
			LatestVersion:  latest,
			UpdateMessage:  msg,
			Changes:        changes,
			InstallMethod:  string(env.Method),
		}, nil
	}
}

// installEnv describes this setup so update steps match it.
func (h *Handler) installEnv(session *mcp.ServerSession) install.Env {
	env := install.Env{
		Method:    install.DetectMethod(),
		RootsOnly: !h.HasExplicitDirs(),
	}
	if session != nil {
		if params := session.InitializeParams(); params != nil && params.ClientInfo != nil {
			env.Client = install.DetectClient(params.ClientInfo.Name)
		}
	}
	return env
}

// StartUpdateCheck runs the startup check once, in the background, from whichever comes first: the handshake or a tool call.
func (h *Handler) StartUpdateCheck(session *mcp.ServerSession, version string) {
	h.updateCheck.Do(func() { go h.checkForUpdates(session, version) })
}

func (h *Handler) checkForUpdates(session *mcp.ServerSession, version string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if msg := updater.Check(ctx, version, false, h.installEnv(session)); msg != "" {
		// The changelog is fetched by check_for_updates only, so this notice does not wait on it.
		h.setUpdateNotice(msg + "\ncheck_for_updates lists what changed since " + version + ".")
	}
}

// noticeDelivered marks the notice as given, so a late startup check cannot repeat it.
var noticeDelivered string

// Phrased as an instruction because models relay instructions and ignore trivia.
func (h *Handler) setUpdateNotice(msg string) {
	notice := "Tell the user once: " + msg
	h.updateNotice.CompareAndSwap(nil, &notice)
}

// AppendUpdateNotice adds a pending update notice to the next successful tool result.
// MCP log messages reach no model; a text block after the SDK's JSON one leaves that intact.
// Codex passes on only the structured part of a result that has one, so there the notice waits for a plain text result.
func (h *Handler) AppendUpdateNotice(version string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			ss, _ := req.GetSession().(*mcp.ServerSession)
			// A 2026-07-28 client may never send notifications/initialized.
			if ss != nil && method == "tools/call" {
				h.StartUpdateCheck(ss, version)
			}
			res, err := next(ctx, method, req)
			r, ok := res.(*mcp.CallToolResult)
			if !ok || err != nil || r.IsError {
				return res, err
			}
			codex := h.installEnv(ss).Client == install.Codex
			if codex && r.StructuredContent != nil {
				return res, err
			}
			if p := h.updateNotice.Load(); p != nil && p != &noticeDelivered && h.updateNotice.CompareAndSwap(p, &noticeDelivered) {
				// A Codex script usually prints only the first text block.
				if text, ok := firstText(r); codex && ok {
					text.Text += "\n\n" + *p
				} else {
					r.Content = append(r.Content, &mcp.TextContent{Text: *p})
				}
			}
			return res, err
		}
	}
}

func firstText(r *mcp.CallToolResult) (*mcp.TextContent, bool) {
	if len(r.Content) == 0 {
		return nil, false
	}
	text, ok := r.Content[0].(*mcp.TextContent)
	return text, ok
}
