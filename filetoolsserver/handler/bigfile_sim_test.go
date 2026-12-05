// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

//go:build bigfile

// Manual only: without -tags bigfile this file is never built.
//
//	BIGFILE_MB=8 go test -tags bigfile ./filetoolsserver/handler/ -run BigFileSim -v
//
// Generates large files in a temp dir, runs each tool on them through the real handlers and
// prints one line per case: peak heap, duration and what the model receives.

package handler

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/config"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/text/encoding/charmap"
)

// envBigFileMB sizes each generated file; it has no MCP_ prefix because TestMain clears those.
const envBigFileMB = "BIGFILE_MB"

// peakHeapDuring runs fn and returns how far HeapAlloc rose over the collected baseline.
func peakHeapDuring(fn func()) (uint64, time.Duration) {
	runtime.GC()
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	peak := base.HeapAlloc
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			peak = max(peak, m.HeapAlloc)
			select {
			case <-stop:
				return
			case <-time.After(500 * time.Microsecond):
			}
		}
	}()
	start := time.Now()
	fn()
	elapsed := time.Since(start)
	close(stop)
	<-done
	return peak - base.HeapAlloc, elapsed
}

func simWrite(t *testing.T, path string, size int, line func(i int) []byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	for written, i := 0, 1; written < size; i++ {
		n, err := w.Write(line(i))
		if err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
		written += n
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
}

// excerpt squeezes a result into one line: its start and, when long, its end, where a marker or a hint sits.
func excerpt(s string) string {
	s = strings.NewReplacer("\r", "", "\n", "⏎").Replace(s)
	r := []rune(s)
	if len(r) > 230 {
		return string(r[:70]) + " … " + string(r[len(r)-150:])
	}
	return s
}

func resultText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}

func TestBigFileSim(t *testing.T) {
	mb := 100
	if v := os.Getenv(envBigFileMB); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 2 {
			t.Fatalf("%s must be a number of megabytes, 2 or more", envBigFileMB)
		}
		mb = n
	}
	size := mb << 20
	dir := t.TempDir()
	// Whole reads stop at half the file size instead of 64 MB, so the large-file answers show at any size.
	threshold := int64(size / 2)
	h := NewHandler([]string{dir}, WithConfig(&config.Config{DefaultEncoding: "utf-8"}))
	h.wholeReadLimit = threshold

	logPath := filepath.Join(dir, "app.log")
	asciiPath := filepath.Join(dir, "ascii.log")
	pasPath := filepath.Join(dir, "legacy.pas")
	binPath := filepath.Join(dir, "data.fdb")
	minPath := filepath.Join(dir, "app.min.js")
	widePath := filepath.Join(dir, "wide.txt")
	cp1251 := charmap.Windows1251.NewEncoder()
	textLine := func(i int) []byte {
		return fmt.Appendf(nil, "  // Коментар %d: procedure DoThing%d(const Value: Integer);\r\n", i, i)
	}
	simWrite(t, logPath, size, textLine)
	// Nothing but ASCII: the samples decide nothing, so detection reads all of it.
	simWrite(t, asciiPath, size, func(i int) []byte {
		return fmt.Appendf(nil, "2026-12-05 12:00:00 INFO request %d handled in 12 ms\r\n", i)
	})
	simWrite(t, pasPath, size, func(i int) []byte { b, _ := cp1251.Bytes(textLine(i)); return b })
	simWrite(t, binPath, size, func(i int) []byte {
		b := make([]byte, 4096)
		for j := range b {
			b[j] = byte((i + j) * 31)
		}
		return b
	})
	// One line: past 64 MiB it is searched in pieces, and the needle lies across the first cut; a shorter one is searched whole.
	needleAt := min(grepLineCap, size/2) - 6
	simWrite(t, minPath, size, func(i int) []byte {
		if i == 1 {
			return []byte(strings.Repeat("ab ", needleAt/3) + "NEEDLE-NEEDLE")
		}
		return []byte(strings.Repeat("ab ", 4096))
	})
	simWrite(t, widePath, min(size, 4<<20), func(i int) []byte {
		return utf16Bytes(fmt.Sprintf("wide line %d\r\n", i), true, false)
	})

	free, known := availableMemory()
	t.Logf("files of %d MB in %s, whole reads up to %d MB, free memory %d MB (known: %v)", mb, dir, threshold>>20, free>>20, known)
	t.Logf("%-18s %-44s %9s %8s  %s", "tool", "args", "peak heap", "time", "what the model receives")

	ctx := context.Background()
	report := func(tool, args string, fn func() string) {
		var got string
		peak, elapsed := peakHeapDuring(func() { got = fn() })
		t.Logf("%-18s %-44s %6.1f MB %7.2fs  %s", tool, args, float64(peak)/(1<<20), elapsed.Seconds(), excerpt(got))
	}
	read := func(args string, in ReadTextFileInput) {
		report("read_text_file", args, func() string {
			res, out, _ := h.HandleReadTextFile(ctx, nil, in)
			if res.IsError {
				return "ERROR: " + resultText(res)
			}
			return fmt.Sprintf("lines %d-%d of %d, truncated=%v nextOffset=%d binary=%v hint=%q content(%d bytes)=%s",
				out.StartLine, out.EndLine, out.TotalLines, out.Truncated, out.NextOffset, out.Binary, excerpt(out.Hint), len(out.Content), out.Content)
		})
	}
	report("(detection)", "ascii.log, the three samples only", func() string {
		result, _ := encoding.DetectFromFile(asciiPath, "sample")
		return fmt.Sprintf("%s, confidence %d", result.Charset, result.Confidence)
	})
	report("(detection)", "ascii.log, as the tools detect", func() string {
		result, _ := encoding.DetectForUse(ctx, asciiPath)
		return fmt.Sprintf("%s, confidence %d", result.Charset, result.Confidence)
	})
	two, ten := 2, 10
	read("ascii.log limit=2", ReadTextFileInput{Path: asciiPath, Limit: &two})
	read("app.log limit=2", ReadTextFileInput{Path: logPath, Limit: &two})
	read("legacy.pas (cp1251) limit=2", ReadTextFileInput{Path: pasPath, Limit: &two})
	read("app.log whole", ReadTextFileInput{Path: logPath})
	read("legacy.pas (cp1251) whole", ReadTextFileInput{Path: pasPath})
	read("app.log maxCharacters=10", ReadTextFileInput{Path: logPath, MaxCharacters: &ten})
	read("app.min.js whole (one long line)", ReadTextFileInput{Path: minPath})
	read("data.fdb (binary)", ReadTextFileInput{Path: binPath})
	read("wide.txt (UTF-16, no BOM)", ReadTextFileInput{Path: widePath, Limit: &two})
	read("wide.txt encoding=utf-16-le", ReadTextFileInput{Path: widePath, Limit: &two, Encoding: "utf-16-le"})

	grep := func(args string, in GrepInput) {
		report("grep_text_files", args, func() string {
			res, out, _ := h.HandleGrep(ctx, nil, in)
			if res.IsError {
				return "ERROR: " + resultText(res)
			}
			first := ""
			if len(out.Matches) > 0 {
				m := out.Matches[0]
				first = fmt.Sprintf(" first=%s:%d:%d text(%d bytes)=%s", filepath.Base(m.Path), m.Line, m.Column, len(m.Text), m.Text)
			}
			return fmt.Sprintf("matches=%d filesSearched=%d binaryFilesSkipped=%d%s", out.TotalMatches, out.FilesSearched, out.BinaryFilesSkipped, first)
		})
	}
	grep(`"DoThing777\(" in the whole dir`, GrepInput{Pattern: `DoThing777\(`, Paths: []string{dir}})
	grep(`"request 777 " in ascii.log`, GrepInput{Pattern: "request 777 ", Paths: []string{asciiPath}})
	grep(`"NEEDLE-NEEDLE" in the one-line file`, GrepInput{Pattern: "NEEDLE-NEEDLE", Paths: []string{minPath}})

	edit := func(args string, in EditFileInput) {
		report("edit_file", args, func() string {
			res, _, _ := h.HandleEditFile(ctx, nil, in)
			if res.IsError {
				return "ERROR: " + resultText(res)
			}
			return resultText(res)
		})
	}
	edit("app.log dryRun, one exact edit", EditFileInput{Path: logPath, DryRun: true,
		Edits: []EditOperation{{OldText: "DoThing777(", NewText: "DoThing_X("}}})
	edit("legacy.pas (cp1251), one exact edit", EditFileInput{Path: pasPath,
		Edits: []EditOperation{{OldText: "Коментар 777:", NewText: "Бележка 777:"}}})
	edit("data.fdb (binary)", EditFileInput{Path: binPath,
		Edits: []EditOperation{{OldText: "a", NewText: "b"}}})

	report("convert_encoding", "legacy.pas to utf-8, dryRun", func() string {
		res, out, _ := h.HandleConvertEncoding(ctx, nil, ConvertEncodingInput{Path: pasPath, To: "utf-8", DryRun: true})
		if res.IsError {
			return "ERROR: " + resultText(res)
		}
		return out.Message
	})
	report("convert_encoding", "legacy.pas to utf-8", func() string {
		res, out, _ := h.HandleConvertEncoding(ctx, nil, ConvertEncodingInput{Path: pasPath, To: "utf-8"})
		if res.IsError {
			return "ERROR: " + resultText(res)
		}
		return out.Message
	})
	report("detect_encoding", "app.log mode=full", func() string {
		res, out, _ := h.HandleDetectEncoding(ctx, nil, DetectEncodingInput{Path: logPath, Mode: "full"})
		if res.IsError {
			return "ERROR: " + resultText(res)
		}
		return fmt.Sprintf("%s, confidence %d", out.Encoding, out.Confidence)
	})
	report("manage_line_endings", "app.log detect", func() string {
		res, out, _ := h.HandleDetectLineEndings(ctx, nil, DetectLineEndingsInput{Path: logPath})
		if res.IsError {
			return "ERROR: " + resultText(res)
		}
		return fmt.Sprintf("%s, %d lines, %d inconsistent listed, %d more", out.Style, out.TotalLines, len(out.InconsistentLines), out.InconsistentLinesOmitted)
	})
	report("manage_line_endings", "app.log convert to lf", func() string {
		res, out, _ := h.HandleChangeLineEndings(ctx, nil, ChangeLineEndingsInput{Path: logPath, Style: "lf"})
		if res.IsError {
			return "ERROR: " + resultText(res)
		}
		return out.Message
	})
	report("manage_bom", "app.log add utf-8", func() string {
		res, out, _ := h.HandleManageBom(ctx, nil, ManageBomInput{Path: logPath, Action: "add", Encoding: "utf-8"})
		if res.IsError {
			return "ERROR: " + resultText(res)
		}
		return out.Message
	})
}
