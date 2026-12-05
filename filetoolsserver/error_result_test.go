// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package filetoolsserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A zero output on an error read as fact: a missing file answered fileSizeBytes 0, get_file_info isFile false.
func TestErrorResultsCarryNoStructuredContent(t *testing.T) {
	dir := t.TempDir()
	cs := sessionIn(t, dir)
	missing := jsonPath(filepath.Join(dir, "missing.txt"))
	for _, tc := range []struct{ tool, args string }{
		{"read_text_file", `{"path":` + missing + `}`},
		{"get_file_info", `{"path":` + missing + `}`},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tc.tool, Arguments: json.RawMessage(tc.args)})
		if err != nil {
			t.Fatalf("%s: %v", tc.tool, err)
		}
		if !res.IsError {
			t.Errorf("%s on a missing file: IsError = false", tc.tool)
		}
		if res.StructuredContent != nil {
			t.Errorf("%s error carries structuredContent %v", tc.tool, res.StructuredContent)
		}
	}
}
