// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBuildVersion(t *testing.T) {
	for _, tc := range []struct{ ldflags, module, want string }{
		{"4.7.0", "v4.6.0", "4.7.0"},
		{"v4.7.0", "", "4.7.0"},
		{"dev", "v4.7.0", "4.7.0"},
		{"dev", "(devel)", "dev"},
		{"dev", "", "dev"},
		{"dev", "v4.7.1-0.20261224101112-295b7d2abcde", "dev"},
		{"dev", "v4.7.0+dirty", "dev"},
	} {
		info := &debug.BuildInfo{Main: debug.Module{Version: tc.module}}
		if got := buildVersion(tc.ldflags, info); got != tc.want {
			t.Errorf("buildVersion(%q, %q) = %q, want %q", tc.ldflags, tc.module, got, tc.want)
		}
	}
	if got := buildVersion("dev", nil); got != "dev" {
		t.Errorf("without build info: %q", got)
	}
}

// The other tests call handlers in process; this one starts the binary as a client does.
func TestBinaryOverStdio(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "server")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-ldflags=-X main.version=9.8.7", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	for _, flag := range []string{"--help", "-h"} {
		out, err := exec.Command(bin, flag).Output()
		if err != nil || !strings.HasPrefix(string(out), "mcp-file-tools 9.8.7") || !strings.Contains(string(out), "Usage:") {
			t.Errorf("%s: %v, %q", flag, err, out)
		}
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "a.pas")
	if err := os.WriteFile(file, []byte("// \xcf\xf0\xe8\xe2\xe5\xf2, \xf1\xe2\xff\xf2\r\n"), 0o644); err != nil { // "Привет, свят"
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.Command(bin, dir)
	cmd.Env = append(os.Environ(), "MCP_NO_UPDATE_CHECK=1")
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if got := session.InitializeResult().ServerInfo.Version; got != "9.8.7" {
		t.Errorf("server version = %q, want the ldflags one", got)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 20 {
		t.Errorf("got %d tools, want 20", len(tools.Tools))
	}

	call := func(tool string, args map[string]any, want string) {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		text := ""
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text += tc.Text
			}
		}
		if res.IsError || !strings.Contains(text, want) {
			t.Errorf("%s: want %q in %s", tool, want, text)
		}
	}
	call("detect_encoding", map[string]any{"path": file}, "windows-1251")
	call("read_text_file", map[string]any{"path": file}, "Привет, свят")
	call("grep_text_files", map[string]any{"paths": []string{dir}, "pattern": "свят"}, "a.pas")
	call("edit_file", map[string]any{"path": file, "edits": []map[string]any{{"oldText": "Привет", "newText": "Здравей"}}}, "Здравей")

	if got, _ := os.ReadFile(file); string(got) != "// \xc7\xe4\xf0\xe0\xe2\xe5\xe9, \xf1\xe2\xff\xf2\r\n" {
		t.Errorf("file after the edit: % x", got)
	}
}
