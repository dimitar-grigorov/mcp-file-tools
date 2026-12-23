// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type noticeOut struct {
	OK bool `json:"ok"`
}

// noticeServer has a tool with structured output, one with text only and one that fails; texts returns the text blocks of a call.
func noticeServer(t *testing.T, client string) (h *Handler, texts func(tool string) []string) {
	t.Helper()
	h = NewHandler([]string{t.TempDir()})
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil)
	server.AddReceivingMiddleware(h.AppendUpdateNotice("dev"))
	mcp.AddTool(server, &mcp.Tool{Name: "ok"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, noticeOut, error) {
		return nil, noticeOut{OK: true}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "text"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "diff"}}}, nil, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "fail"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return errorResult("boom"), nil, nil
	})

	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := server.Connect(context.Background(), t1, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: client, Version: "0"}, nil).Connect(context.Background(), t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })

	return h, func(tool string) []string {
		t.Helper()
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range res.Content {
			out = append(out, c.(*mcp.TextContent).Text)
		}
		return out
	}
}

// The notice rides once on the next good result, after the JSON block clients parse.
func TestAppendUpdateNotice(t *testing.T) {
	h, texts := noticeServer(t, "c")

	if got := texts("ok"); len(got) != 1 {
		t.Fatalf("nothing pending, got %q", got)
	}
	// This server has no InitializedHandler, so only the tool call could have started it.
	started := true
	h.updateCheck.Do(func() { started = false })
	if !started {
		t.Error("a tool call did not start the update check")
	}
	h.setUpdateNotice("v2 is out")
	if got := texts("fail"); len(got) != 1 {
		t.Fatalf("an error result keeps its message alone, got %q", got)
	}
	if got := texts("ok"); len(got) != 2 || got[0] != `{"ok":true}` || got[1] != "Tell the user once: v2 is out" {
		t.Fatalf("got %q, want the JSON block then the notice", got)
	}
	if got := texts("ok"); len(got) != 1 {
		t.Fatalf("notice repeated: %q", got)
	}
	h.setUpdateNotice("late startup check")
	if got := texts("ok"); len(got) != 1 {
		t.Fatalf("a check after delivery repeated it: %q", got)
	}
}

// Codex drops the text of a result with structured content, so the notice must not be spent on one.
func TestAppendUpdateNotice_CodexWaitsForText(t *testing.T) {
	h, texts := noticeServer(t, "codex-mcp-client")
	h.setUpdateNotice("v2 is out")
	if got := texts("ok"); len(got) != 1 {
		t.Fatalf("notice spent on a structured result: %q", got)
	}
	if got := texts("text"); len(got) != 1 || got[0] != "diff\n\nTell the user once: v2 is out" {
		t.Fatalf("got %q, want the notice inside the text", got)
	}
	if got := texts("text"); len(got) != 1 || got[0] != "diff" {
		t.Fatalf("notice repeated: %q", got)
	}
}

// check_for_updates answers the question itself, so the startup notice must not follow it.
func TestCheckForUpdatesSettlesNotice(t *testing.T) {
	h := NewHandler([]string{t.TempDir()})
	if _, _, err := h.NewCheckUpdateHandler("dev")(context.Background(), &mcp.CallToolRequest{}, CheckUpdateInput{}); err != nil {
		t.Fatal(err)
	}
	h.setUpdateNotice("v2 is out")
	if h.updateNotice.Load() != &noticeDelivered {
		t.Fatal("startup notice queued after check_for_updates already ran")
	}
}
