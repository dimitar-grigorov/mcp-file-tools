// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// oldText differs from the file only in whitespace: newText must land at the file's indentation, the lines it shares with oldText untouched.
func TestApplyEdits_FlexibleIndent(t *testing.T) {
	tests := []struct{ name, content, oldText, newText, want string }{
		{
			name:    "nested lines keep their depth",
			content: "  if A then \n  begin\n    Foo;\n    Bar;\n  end;\n",
			oldText: "  if A then\n  begin\n    Foo;\n    Bar;\n  end;",
			newText: "  if A then\n  begin\n    Foo;\n    Baz;\n  end;",
			want:    "  if A then \n  begin\n    Foo;\n    Baz;\n  end;\n",
		},
		{
			name:    "lines past the end of oldText",
			content: "    begin\n      Foo;\n    end;\n",
			oldText: "begin\n  Foo;\nend;",
			newText: "begin\n  Foo;\nend;\nif A then\n  Bar;",
			want:    "    begin\n      Foo;\n    end;\n    if A then\n      Bar;\n",
		},
		{
			name:    "both texts drop the first indentation",
			content: "    Foo; \n    Bar;\n",
			oldText: "Foo;\n    Bar;",
			newText: "Foo;\n    Bar;\n    Baz;",
			want:    "    Foo; \n    Bar;\n    Baz;\n",
		},
		{
			name:    "newText alone drops the first indentation",
			content: "    Foo; \n    Bar;\n",
			oldText: "    Foo;\n    Bar;",
			newText: "Baz;\n    Bar;",
			want:    "    Baz;\n    Bar;\n",
		},
		{
			name:    "whole block moved out",
			content: "    Foo; \n      Bar;\n",
			oldText: "    Foo;\n      Bar;",
			newText: "  Foo;\n    Bar;",
			want:    "  Foo;\n    Bar;\n",
		},
		{
			name:    "moved out further than the file is indented",
			content: "  Foo; \n  Bar;\n",
			oldText: "      Foo;\n      Bar;",
			newText: "      Foo;\nBar;",
			want:    "  Foo; \nBar;\n",
		},
		{
			name:    "two changes with an untouched line between",
			content: "  A; \n  B; \n    C; \n  D;\n",
			oldText: "A;\nB;\n  C;\nD;",
			newText: "A1;\nB;\n  C;\nD1;",
			want:    "  A1;\n  B; \n    C; \n  D1;\n",
		},
		{
			name:    "uneven file indentation follows the line replaced",
			content: "  A; \n   B;\n  C;\n",
			oldText: "A;\nB;\nC;",
			newText: "A;\nB1;\nC;",
			want:    "  A; \n   B1;\n  C;\n",
		},
		{
			name:    "line appended at the level of a first line sent trimmed",
			content: "  begin \n    Foo;\n",
			oldText: "begin\n    Foo;",
			newText: "begin\n    Foo;\nend;",
			want:    "  begin \n    Foo;\n  end;\n",
		},
		{
			name:    "blank line sent with blanks",
			content: "    Foo; \n    Bar;\n",
			oldText: "Foo;\nBar;",
			newText: "Foo;\n  \nBar;",
			want:    "    Foo; \n\n    Bar;\n",
		},
		{
			name:    "tabs sent for spaces, from another depth",
			content: "      begin\n        Foo;\n      end;\n",
			oldText: "\tbegin\n\t\tFoo;\n\tend;",
			newText: "\tbegin\n\t\tif A then\n\t\t\tFoo;\n\tend;",
			want:    "      begin\n        if A then\n          Foo;\n      end;\n",
		},
		{
			name:    "same text changes nothing",
			content: "  begin \n\n      Foo;\t\n  end;\n",
			oldText: "begin\n\n  Foo;\nend;",
			newText: "begin\n\n  Foo;\nend;",
			want:    "  begin \n\n      Foo;\t\n  end;\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := applyEdits(tt.content, []EditOperation{{OldText: tt.oldText, NewText: tt.newText}})
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Hundreds of equal lines between two changes: they keep the file's trailing blanks too.
func TestApplyEdits_FlexibleKeepsRepeatedLines(t *testing.T) {
	middle := strings.Repeat("  end; \n", 300)
	sent := strings.ReplaceAll(middle, " \n", "\n")
	got, _, err := applyEdits("  A;\n"+middle+"  B;\n", []EditOperation{{OldText: "  A;\n" + sent + "  B;", NewText: "  A1;\n" + sent + "  B1;"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "  A1;\n" + middle + "  B1;\n"; got != want {
		t.Errorf("the untouched lines changed: %d bytes, want %d", len(got), len(want))
	}
}

// The matched block may have more or fewer lines than oldText, so depth cannot go by line number.
func TestApplyEdits_SimilarityIndent(t *testing.T) {
	threshold := 0.7
	content := "    begin\n      // note\n      Foo;\n      Bar;\n    end;\n"
	got, _, err := applyEdits(content, []EditOperation{{
		OldText: "begin\n  Foo;\n  Bar;\nend;", NewText: "begin\n  Foo;\n  Baz;\nend;", Similarity: &threshold,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "    begin\n      Foo;\n      Baz;\n    end;\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestApplyPatch_FlexibleIndent(t *testing.T) {
	content := "  begin \n    Foo;\n  end;\n"
	got, err := applyPatch(content, "--- a\n+++ a\n@@ -1,3 +1,4 @@\n begin\n   Foo;\n+  Bar;\n end;\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "  begin \n    Foo;\n    Bar;\n  end;\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A CP1251 file with CRLF and trailing blanks, through the whole tool: only the changed line may differ on disk.
func TestHandleEditFile_FlexibleKeepsOtherBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unit1.pas")
	before := "  if A then \r\n  begin\r\n    S := '\xCD\xE5';\t\r\n    Foo;\r\n  end;\r\n\r\n"
	after := "  if A then \r\n  begin\r\n    S := '\xCD\xE5';\t\r\n    S := '\xC4\xE0';\r\n  end;\r\n\r\n"
	if err := os.WriteFile(path, []byte(before), 0644); err != nil {
		t.Fatal(err)
	}
	res, _, err := NewHandler([]string{dir}).HandleEditFile(context.Background(), nil, EditFileInput{
		Path: path, Encoding: "windows-1251",
		Edits: []EditOperation{{
			OldText: "if A then\nbegin\n  S := 'Не';\n  Foo;\nend;",
			NewText: "if A then\nbegin\n  S := 'Не';\n  S := 'Да';\nend;",
		}},
	})
	if err != nil || res.IsError {
		t.Fatalf("err %v, result %+v", err, res)
	}
	if got, _ := os.ReadFile(path); string(got) != after {
		t.Errorf("got %q, want %q", got, after)
	}
}

// Every mistake a model makes with whitespace, against every kind of edit: the result must be the edit made on the file's own lines.
func TestApplyEdits_FlexibleIndentMatrix(t *testing.T) {
	blocks := []struct {
		name, unit string
		lines      []string
	}{
		{"delphi", "  ", []string{"  if A then ", "  begin", "    Foo;\t", "", "    if B then", "      Bar;", "  end;"}},
		{"go", "\t", []string{"\tif a { ", "\t\tfoo()", "\t\tfor {", "\t\t\tbar()", "\t\t}", "\t}"}},
		{"repeated lines", "  ", []string{"    begin ", "      Foo;", "    end;", "    begin", "      Foo;", "    end;"}},
		{"ends shallower", "  ", []string{"      Foo; ", "      Bar;", "    end;", "  end;"}},
	}
	mistakes := []struct {
		name string
		send func(i int, line, unit string) string
	}{
		{"trailing blanks dropped", func(_ int, l, _ string) string { return l }},
		{"too deep", func(_ int, l, unit string) string { return unit + l }},
		{"too shallow", func(_ int, l, unit string) string { return strings.TrimPrefix(l, unit) }},
		{"first line trimmed", func(i int, l, _ string) string {
			if i == 0 {
				return strings.TrimSpace(l)
			}
			return l
		}},
		{"tabs for spaces or the reverse", func(_ int, l, unit string) string {
			other := "\t"
			if unit == "\t" {
				other = "    "
			}
			indent := getLeadingWhitespace(l)
			return strings.ReplaceAll(indent, unit, other) + l[len(indent):]
		}},
	}
	edits := []struct {
		name string
		edit func(line, unit string) []string // what replaces the line
	}{
		{"nothing", func(l, _ string) []string { return []string{l} }},
		{"replace", func(l, _ string) []string { return []string{getLeadingWhitespace(l) + "New;"} }},
		{"insert after", func(l, _ string) []string { return []string{l, getLeadingWhitespace(l) + "New;"} }},
		{"insert blank and line", func(l, _ string) []string { return []string{l, "", getLeadingWhitespace(l) + "New;"} }},
		{"wrap", func(l, unit string) []string {
			return []string{getLeadingWhitespace(l) + "if New then", unit + strings.TrimRight(l, " \t")}
		}},
		{"delete", func(string, string) []string { return nil }},
	}

	for _, b := range blocks {
		for _, m := range mistakes {
			send := func(lines []string) string {
				sent := make([]string, len(lines))
				for i, l := range lines {
					if l = strings.TrimRight(l, " \t"); l != "" {
						l = m.send(i, l, b.unit)
					}
					sent[i] = l
				}
				return strings.Join(sent, "\n")
			}
			for _, e := range edits {
				for at, line := range b.lines {
					if line == "" || at == 0 && e.name == "delete" { // a trimmed first line would hide the depth of the new one
						continue
					}
					edited := slices.Concat(b.lines[:at], e.edit(line, b.unit), b.lines[at+1:])
					content := "top\n" + strings.Join(b.lines, "\n") + "\nbottom \n"
					want := "top\n" + strings.Join(edited, "\n") + "\nbottom \n"
					got, _, err := applyEdits(content, []EditOperation{{OldText: send(b.lines), NewText: send(edited)}})
					if err != nil || got != want {
						t.Errorf("%s, %s, %s at line %d:\ngot  %q\nwant %q\nerr %v", b.name, m.name, e.name, at+1, got, want, err)
					}
				}
			}
		}
	}
}
