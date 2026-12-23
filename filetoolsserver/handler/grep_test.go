// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/config"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHandleGrep_SimpleMatch(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	// Create test file
	testFile := filepath.Join(tempDir, "test.txt")
	content := "line one\nline two with pattern\nline three"
	os.WriteFile(testFile, []byte(content), 0644)

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "pattern",
		Paths:   []string{testFile},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	if output.TotalMatches != 1 {
		t.Errorf("expected 1 match, got %d", output.TotalMatches)
	}
	if output.Matches[0].Line != 2 {
		t.Errorf("expected match on line 2, got %d", output.Matches[0].Line)
	}
}

func TestHandleGrep_CaseInsensitive(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	testFile := filepath.Join(tempDir, "test.txt")
	content := "Hello World\nHELLO WORLD\nhello world"
	os.WriteFile(testFile, []byte(content), 0644)

	caseSensitive := false
	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern:       "hello",
		Paths:         []string{testFile},
		CaseSensitive: &caseSensitive,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	if output.TotalMatches != 3 {
		t.Errorf("expected 3 matches (case-insensitive), got %d", output.TotalMatches)
	}
}

func TestHandleGrep_WithContext(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	testFile := filepath.Join(tempDir, "test.txt")
	content := "line 1\nline 2\nMATCH\nline 4\nline 5"
	os.WriteFile(testFile, []byte(content), 0644)

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern:       "MATCH",
		Paths:         []string{testFile},
		ContextBefore: 2,
		ContextAfter:  2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	if len(output.Matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(output.Matches))
	}

	match := output.Matches[0]
	if len(match.Before) != 2 {
		t.Errorf("expected 2 lines before, got %d", len(match.Before))
	}
	if len(match.After) != 2 {
		t.Errorf("expected 2 lines after, got %d", len(match.After))
	}
}

func TestHandleGrep_DirectorySearch(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	// Create multiple files
	os.WriteFile(filepath.Join(tempDir, "file1.txt"), []byte("findme here"), 0644)
	os.WriteFile(filepath.Join(tempDir, "file2.txt"), []byte("no match"), 0644)
	os.WriteFile(filepath.Join(tempDir, "file3.txt"), []byte("also findme"), 0644)

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "findme",
		Paths:   []string{tempDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	if output.TotalMatches != 2 {
		t.Errorf("expected 2 matches across files, got %d", output.TotalMatches)
	}
	if output.FilesSearched != 3 {
		t.Errorf("expected 3 files searched, got %d", output.FilesSearched)
	}
	if output.FilesMatched != 2 {
		t.Errorf("expected 2 files matched, got %d", output.FilesMatched)
	}
}

func TestHandleGrep_IncludePattern(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	os.WriteFile(filepath.Join(tempDir, "file.txt"), []byte("findme"), 0644)
	os.WriteFile(filepath.Join(tempDir, "file.pas"), []byte("findme"), 0644)

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "findme",
		Paths:   []string{tempDir},
		Include: "*.pas",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	if output.TotalMatches != 1 {
		t.Errorf("expected 1 match (only .pas), got %d", output.TotalMatches)
	}
}

func TestHandleGrep_ExcludePattern(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	os.WriteFile(filepath.Join(tempDir, "file.txt"), []byte("findme"), 0644)
	os.WriteFile(filepath.Join(tempDir, "file.bak"), []byte("findme"), 0644)

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "findme",
		Paths:   []string{tempDir},
		Exclude: "*.bak",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	if output.TotalMatches != 1 {
		t.Errorf("expected 1 match (excluded .bak), got %d", output.TotalMatches)
	}
}

func TestHandleGrep_MultipleIncludes(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	for _, name := range []string{"form.pas", "form.dfm", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(tempDir, name), []byte("findme"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern:  "findme",
		Paths:    []string{tempDir},
		Includes: []string{"*.pas", "*.dfm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || output.TotalMatches != 2 {
		t.Fatalf("got error=%v matches=%d, want success with 2 matches", result.IsError, output.TotalMatches)
	}
}

func TestHandleGrep_MultipleExcludes(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	for _, name := range []string{"keep.txt", "old.bak", "scratch.tmp"} {
		if err := os.WriteFile(filepath.Join(tempDir, name), []byte("findme"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern:  "findme",
		Paths:    []string{tempDir},
		Excludes: []string{"*.bak", "*.tmp"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || output.TotalMatches != 1 {
		t.Fatalf("got error=%v matches=%d, want success with 1 match", result.IsError, output.TotalMatches)
	}
}

func TestHandleGrep_RejectsSingularAndPluralPatterns(t *testing.T) {
	h := NewHandler([]string{t.TempDir()})
	tests := []struct {
		name  string
		input GrepInput
		want  string
	}{
		{"include", GrepInput{Include: "*.pas", Includes: []string{"*.dfm"}}, "include and includes cannot be used together"},
		{"exclude", GrepInput{Exclude: "*.bak", Excludes: []string{"*.tmp"}}, "exclude and excludes cannot be used together"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.input.Pattern = "findme"
			tc.input.Paths = h.ResolvedAllowedDirs()
			result, _, err := h.HandleGrep(context.Background(), nil, tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if !result.IsError {
				t.Fatal("expected tool error")
			}
			got := result.Content[0].(*mcp.TextContent).Text
			if got != tc.want {
				t.Fatalf("error = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHandleGrep_MaxMatches(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	// Create file with many matches
	content := ""
	for range 100 {
		content += "match line\n"
	}
	os.WriteFile(filepath.Join(tempDir, "test.txt"), []byte(content), 0644)

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern:    "match",
		Paths:      []string{tempDir},
		MaxMatches: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	if output.TotalMatches != 10 {
		t.Errorf("expected 10 matches (max), got %d", output.TotalMatches)
	}
	if !output.Truncated {
		t.Error("expected truncated to be true")
	}
}

func TestHandleGrep_CP1251Encoding(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	testFile := filepath.Join(tempDir, "test.pas")
	// CP1251 bytes for "Привет" (Russian "Hello")
	cp1251Bytes := []byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2}
	os.WriteFile(testFile, cp1251Bytes, 0644)

	// Search for Cyrillic pattern (will be auto-detected)
	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern:  "Привет",
		Paths:    []string{tempDir},
		Includes: []string{"*.pas", "*.dfm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	if output.TotalMatches != 1 {
		t.Errorf("expected 1 match with encoding detection, got %d", output.TotalMatches)
	}
}

func TestHandleGrep_MaxMatchesMultipleFiles(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	// Create many files, each with a match
	for i := range 50 {
		path := filepath.Join(tempDir, fmt.Sprintf("file%03d.txt", i))
		os.WriteFile(path, []byte("match line\n"), 0644)
	}

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern:    "match",
		Paths:      []string{tempDir},
		MaxMatches: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Error("expected success")
	}
	if output.TotalMatches != 5 {
		t.Errorf("expected 5 matches (max), got %d", output.TotalMatches)
	}
	if !output.Truncated {
		t.Error("expected truncated to be true")
	}
}

func TestHandleGrep_InvalidRegex(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	result, _, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "[invalid",
		Paths:   []string{tempDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Error("expected error for invalid regex")
	}
}

func TestHandleGrep_MissingPattern(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	result, _, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Paths: []string{tempDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Error("expected error for missing pattern")
	}
}

func TestHandleGrep_MissingPaths(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	result, _, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Error("expected error for missing paths")
	}
}

func TestHandleGrep_CRLFHasNoTrailingCR(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	testFile := filepath.Join(tempDir, "test.txt")
	os.WriteFile(testFile, []byte("line one\r\nline two with pattern\r\nline three\r\n"), 0644)

	_, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern:       "pattern",
		Paths:         []string{testFile},
		ContextBefore: 1,
		ContextAfter:  1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(output.Matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(output.Matches))
	}
	match := output.Matches[0]
	if match.Text != "line two with pattern" {
		t.Errorf("Text = %q, want %q", match.Text, "line two with pattern")
	}
	if len(match.Before) != 1 || match.Before[0] != "line one" {
		t.Errorf("Before = %q, want [\"line one\"]", match.Before)
	}
	if len(match.After) != 1 || match.After[0] != "line three" {
		t.Errorf("After = %q, want [\"line three\"]", match.After)
	}
}

// The line grep reports is the offset read_text_file takes.
func TestHandleGrep_LineNumbersMatchRead(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	testFile := filepath.Join(tempDir, "test.txt")
	os.WriteFile(testFile, []byte("one\rstill one\r\ntwo\nthe pattern\r"), 0644)

	_, output, err := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "pattern", Paths: []string{testFile}})
	if err != nil {
		t.Fatal(err)
	}
	if len(output.Matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(output.Matches))
	}
	limit := 1
	_, read, err := h.HandleReadTextFile(context.Background(), nil, ReadTextFileInput{Path: testFile, Offset: &output.Matches[0].Line, Limit: &limit})
	if err != nil {
		t.Fatal(err)
	}
	if read.Content != "the pattern\r" {
		t.Errorf("read at grep's line %d = %q", output.Matches[0].Line, read.Content)
	}
}

func TestHandleGrep_SkipsBinaryFiles(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	// Create binary file with null bytes
	binaryContent := []byte{0x00, 0x01, 0x02, 'f', 'i', 'n', 'd', 'm', 'e'}
	os.WriteFile(filepath.Join(tempDir, "binary.bin"), binaryContent, 0644)

	// Create text file
	os.WriteFile(filepath.Join(tempDir, "text.txt"), []byte("findme"), 0644)

	result, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "findme",
		Paths:   []string{tempDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Errorf("expected success, got error")
	}
	// Should only find in text file, not binary
	if output.TotalMatches != 1 {
		t.Errorf("expected 1 match (skipping binary), got %d", output.TotalMatches)
	}
}

func TestHandleGrep_SkipsControlHeavyFiles(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})

	// No NUL bytes, but dense control characters: still binary.
	blob := []byte("findme")
	for i := range 200 {
		blob = append(blob, byte(1+i%8))
	}
	os.WriteFile(filepath.Join(tempDir, "blob.bin"), blob, 0644)
	os.WriteFile(filepath.Join(tempDir, "text.txt"), []byte("findme"), 0644)

	_, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "findme",
		Paths:   []string{tempDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	if output.TotalMatches != 1 {
		t.Errorf("expected 1 match (skipping control-heavy file), got %d", output.TotalMatches)
	}
}

// grep used a hardcoded utf-8 fallback, so cp1251 shops matched nothing here.
func TestHandleGrep_UsesConfiguredDefaultEncoding(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unit1.pas")

	enc, _ := encoding.Get("cp1251")
	body, err := encoding.Encode("  ShowMessage('Здравей');\n", enc, "cp1251")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0644); err != nil {
		t.Fatal(err)
	}

	h := NewHandler([]string{dir}, WithConfig(&config.Config{
		DefaultEncoding: "cp1251",
	}))
	_, out, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "Здравей", Paths: []string{path},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.TotalMatches == 0 {
		t.Errorf("no match for Cyrillic in a cp1251 file with MCP_DEFAULT_ENCODING=cp1251")
	}
}

// Built-in Grep glob habits: {a,b} alternatives and a leading **/.
func TestHandleGrep_IncludeBracesAndDoubleStarPrefix(t *testing.T) {
	tempDir := t.TempDir()
	h := NewHandler([]string{tempDir})
	for _, f := range []string{"a.ts", "b.tsx", "c.js"} {
		os.WriteFile(filepath.Join(tempDir, f), []byte("hit\n"), 0644)
	}

	_, output, err := h.HandleGrep(context.Background(), nil, GrepInput{
		Pattern: "hit", Paths: []string{tempDir}, Includes: []string{"**/*.{ts,tsx}"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if output.FilesMatched != 2 {
		t.Errorf("filesMatched = %d, want 2: %+v", output.FilesMatched, output)
	}
}

// patternsFixture writes one file whose lines each match a different pattern.
func patternsFixture(t *testing.T) (string, string) {
	t.Helper()
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "test.txt")
	if err := os.WriteFile(path, []byte("alpha here\nnothing\nbravo here\ncharlie here\n"), 0644); err != nil {
		t.Fatal(err)
	}
	return tempDir, path
}

func TestHandleGrep_Patterns(t *testing.T) {
	tempDir, path := patternsFixture(t)
	h := NewHandler([]string{tempDir})
	caseInsensitive := false

	tests := []struct {
		name     string
		input    GrepInput
		want     int
		wantText []string
	}{
		{"any of", GrepInput{Patterns: []string{"alpha", "charlie"}}, 2, []string{"alpha", "charlie"}},
		// Without the grouping, "alpha|bravo" + "charlie" would parse as "alpha|bravocharlie".
		{"alternation inside a pattern", GrepInput{Patterns: []string{"alpha|bravo", "charlie"}}, 3, nil},
		{"case insensitive", GrepInput{Patterns: []string{"ALPHA", "CHARLIE"}, CaseSensitive: &caseInsensitive}, 2, nil},
		{"one entry behaves like pattern", GrepInput{Patterns: []string{"bravo"}}, 1, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.input.Paths = []string{path}
			tc.input.MatchesOnly = tc.wantText != nil
			result, output, err := h.HandleGrep(context.Background(), nil, tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if result.IsError {
				t.Fatalf("unexpected error: %s", result.Content[0].(*mcp.TextContent).Text)
			}
			if output.TotalMatches != tc.want {
				t.Fatalf("totalMatches = %d, want %d: %+v", output.TotalMatches, tc.want, output.Matches)
			}
			// matchesOnly tells which pattern hit.
			for i, want := range tc.wantText {
				if output.Matches[i].Text != want {
					t.Errorf("match %d text = %q, want %q", i, output.Matches[i].Text, want)
				}
			}
		})
	}
}

func TestHandleGrep_PatternsRejected(t *testing.T) {
	tempDir, path := patternsFixture(t)
	h := NewHandler([]string{tempDir})

	tests := []struct {
		name  string
		input GrepInput
		want  string
	}{
		{"both", GrepInput{Pattern: "alpha", Patterns: []string{"bravo"}}, "pattern and patterns cannot be used together"},
		{"neither", GrepInput{}, "pattern or patterns is required"},
		{"empty entry", GrepInput{Patterns: []string{"alpha", ""}}, "patterns contains an empty pattern, which matches every line"},
		{"invalid is named", GrepInput{Patterns: []string{"alpha", "charlie("}}, `invalid regex pattern "charlie("`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.input.Paths = []string{path}
			result, _, err := h.HandleGrep(context.Background(), nil, tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if !result.IsError {
				t.Fatal("expected tool error")
			}
			got := result.Content[0].(*mcp.TextContent).Text
			if !strings.HasPrefix(got, tc.want) {
				t.Fatalf("error = %q, want prefix %q", got, tc.want)
			}
		})
	}
}

// A mistyped path answered "0 matches", which reads as "not found anywhere".
func TestHandleGrep_UnsearchablePaths(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler([]string{dir})
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")

	res, _, err := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "needle", Paths: []string{missing}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Error("a search of nothing but a missing path should be an error")
	}

	res, out, err := h.HandleGrep(context.Background(), nil, GrepInput{Pattern: "needle", Paths: []string{missing, dir}})
	if err != nil || res.IsError {
		t.Fatalf("one good path is enough: %v %+v", err, res)
	}
	if len(out.Matches) != 1 || !strings.Contains(out.Hint, "missing") {
		t.Errorf("matches=%d hint=%q, want 1 match and the skipped path named", len(out.Matches), out.Hint)
	}
}
