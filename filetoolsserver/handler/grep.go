// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/filesystem"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/textstream"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/workpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultMaxMatches = 1000

	outputModeContent = "content"
	outputModeFiles   = "files_with_matches"
	outputModeCount   = "count"
)

// grepOptions is the resolved per-search policy handed to each worker.
type grepOptions struct {
	re            *regexp.Regexp
	mode          string
	matchesOnly   bool
	contextBefore int
	contextAfter  int
	encoding      string
	fallback      string // configured default, when detection decides nothing
	perFileLimit  int    // 0 = unlimited: count mode must see the whole file
}

// fileHits is one file's outcome; matches is filled in content mode only.
type fileHits struct {
	matches  []GrepMatch
	count    int
	binary   bool           // skipped: not text
	unopened bool           // not a file that could be opened, so not a searched one
	context  map[int]string // by line number: the lines around the matches, one string however many matches show it
}

// before returns up to n lines that precede line, oldest first. Called for the matches a page returns, not for the ones offset skips.
func (h fileHits) before(line, n int) []string {
	var out []string
	for at := line - 1; at >= 1 && len(out) < n; at-- {
		text, ok := h.context[at]
		if !ok {
			break
		}
		out = append(out, text)
	}
	slices.Reverse(out)
	return out
}

// after is before for the lines that follow.
func (h fileHits) after(line, n int) []string {
	var out []string
	for at := line + 1; len(out) < n; at++ {
		text, ok := h.context[at]
		if !ok {
			break
		}
		out = append(out, text)
	}
	return out
}

// HandleGrep searches for a pattern in files with encoding support.
func (h *Handler) HandleGrep(ctx context.Context, req *mcp.CallToolRequest, input GrepInput) (*mcp.CallToolResult, GrepOutput, error) {
	if input.Pattern != "" && len(input.Patterns) > 0 {
		return errorResult("pattern and patterns cannot be used together"), GrepOutput{}, nil
	}
	if input.Pattern == "" && len(input.Patterns) == 0 {
		return errorResult("pattern or patterns is required"), GrepOutput{}, nil
	}
	if len(input.Paths) == 0 {
		return errorResult("paths is required"), GrepOutput{}, nil
	}
	if input.Include != "" && len(input.Includes) > 0 {
		return errorResult("include and includes cannot be used together"), GrepOutput{}, nil
	}
	if input.Exclude != "" && len(input.Excludes) > 0 {
		return errorResult("exclude and excludes cannot be used together"), GrepOutput{}, nil
	}
	includes := input.Includes
	if input.Include != "" {
		includes = []string{input.Include}
	}
	excludes := input.Excludes
	if input.Exclude != "" {
		excludes = []string{input.Exclude}
	}
	includes = expandBasenameGlobs(includes)
	excludes = expandBasenameGlobs(excludes)
	mode := input.OutputMode
	if mode == "" {
		mode = outputModeContent
	}
	if mode != outputModeContent && mode != outputModeFiles && mode != outputModeCount {
		return errorResult(fmt.Sprintf("invalid outputMode %q: use %q, %q or %q",
			input.OutputMode, outputModeContent, outputModeFiles, outputModeCount)), GrepOutput{}, nil
	}
	patterns := input.Patterns
	if input.Pattern != "" {
		patterns = []string{input.Pattern}
	}
	if slices.Contains(patterns, "") {
		return errorResult("patterns contains an empty pattern, which matches every line"), GrepOutput{}, nil
	}
	re, err := compilePattern(anyOf(patterns), input.CaseSensitive)
	if err != nil {
		return errorResult(namePatternError(patterns, input.CaseSensitive, err)), GrepOutput{}, nil
	}
	maxMatches := input.MaxMatches
	if maxMatches <= 0 {
		maxMatches = defaultMaxMatches
	}
	offset := max(input.Offset, 0)
	searchEncoding, encodingHint := resolveGrepEncoding(input.Encoding)
	opts := grepOptions{
		re:          re,
		mode:        mode,
		matchesOnly: input.MatchesOnly,
		encoding:    searchEncoding,
		fallback:    h.fallbackEncoding(),
	}
	switch mode {
	case outputModeContent:
		opts.contextBefore = input.ContextBefore
		opts.contextAfter = input.ContextAfter
		// One past the page end, so a single file overflowing still reports truncation.
		opts.perFileLimit = offset + maxMatches + 1
	case outputModeFiles:
		opts.perFileLimit = 1 // stop reading the moment the file qualifies
	}
	files, skipped := h.collectFiles(ctx, input.Paths, includes, excludes, gitignoreDefault(input.RespectGitignore))
	// Without this a mistyped path reads as "not found anywhere".
	if len(skipped) == len(input.Paths) {
		return errorResult("nothing was searched: " + strings.Join(skipped, "; ")), GrepOutput{}, nil
	}
	hint := encodingHint
	if len(skipped) > 0 {
		hint = strings.TrimSpace(hint + " Not searched: " + strings.Join(skipped, "; ") + ".")
	}
	if len(files) == 0 {
		return &mcp.CallToolResult{}, GrepOutput{Matches: []GrepMatch{}, FilesSearched: 0, Hint: hint}, nil
	}
	output := h.searchFiles(ctx, files, opts, maxMatches, offset)
	output.Hint = hint
	if output.Truncated {
		output.NextOffset = offset + maxMatches
	}
	return &mcp.CallToolResult{}, output, nil
}

// resolveGrepEncoding falls back to per-file detection on an unknown name, rather than failing the search, and says so.
func resolveGrepEncoding(requested string) (string, string) {
	if _, ok := encoding.Canonical(requested); ok || requested == "" {
		return requested, ""
	}
	// Phrased as an instruction because models relay instructions and ignore trivia.
	return "", fmt.Sprintf(
		"Encoding %q is not supported, so each file's encoding was auto-detected instead — tell the user. "+
			"Call list_encodings for the supported names.", requested)
}

func compilePattern(pattern string, caseSensitive *bool) (*regexp.Regexp, error) {
	if caseSensitive != nil && !*caseSensitive {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}

// anyOf folds patterns into one alternation — the search stays single-pattern code, RE2 walks each line once, and grouping stops a pattern's own "a|b" swallowing the next.
func anyOf(patterns []string) string {
	if len(patterns) == 1 {
		return patterns[0]
	}
	return "(?:" + strings.Join(patterns, ")|(?:") + ")"
}

// namePatternError says which pattern is bad; the alternation's own error points into a string the caller never wrote.
func namePatternError(patterns []string, caseSensitive *bool, err error) string {
	for _, p := range patterns {
		if _, e := compilePattern(p, caseSensitive); e != nil {
			return fmt.Sprintf("invalid regex pattern %q: %v", p, e)
		}
	}
	return fmt.Sprintf("invalid regex pattern: %v", err)
}

// collectFiles lists the files to search, and names each given path that could not be searched, with the reason.
func (h *Handler) collectFiles(ctx context.Context, paths, includes, excludes []string, gitignore bool) (files, skipped []string) {
	seen := make(map[string]bool)
	allowedDirs := h.ResolvedAllowedDirs()
	for _, path := range paths {
		select {
		case <-ctx.Done():
			return files, skipped
		default:
		}
		v := h.ValidatePath(path)
		if !v.Ok() {
			skipped = append(skipped, fmt.Sprintf("%s (%v)", path, v.Err))
			continue
		}
		info, err := os.Stat(v.Path)
		if os.IsNotExist(err) {
			skipped = append(skipped, path+" (does not exist)")
			continue
		}
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("%s (%v)", path, err))
			continue
		}
		if info.IsDir() {
			opts := filesystem.Options{
				AllowedDirs:      allowedDirs,
				RespectGitignore: gitignore,
				OnError: func(p string, _ int, err error) error {
					slog.Debug("skipping path due to error", "path", p, "error", err)
					return nil
				},
			}
			_ = filesystem.Walk(ctx, v.Path, opts, func(e filesystem.Entry) (filesystem.Action, error) {
				if e.IsDir() {
					return filesystem.Continue, nil
				}
				if shouldIncludeFile(e.Path, includes, excludes) && !seen[e.Path] {
					seen[e.Path] = true
					files = append(files, e.Path)
				}
				return filesystem.Continue, nil
			})
		} else if shouldIncludeFile(v.Path, includes, excludes) && !seen[v.Path] {
			seen[v.Path] = true
			files = append(files, v.Path)
		}
	}
	return files, skipped
}

// expandBasenameGlobs expands {a,b} alternatives and drops a leading "**/", which models send out of habit.
func expandBasenameGlobs(patterns []string) []string {
	if len(patterns) == 0 {
		return patterns
	}
	out := make([]string, 0, len(patterns))
	for _, p := range patterns {
		for _, e := range expandBraces(p) {
			out = append(out, strings.TrimPrefix(e, "**/"))
		}
	}
	return out
}

// shouldIncludeFile matches patterns against the basename.
func shouldIncludeFile(path string, includes, excludes []string) bool {
	base := filepath.Base(path)
	for _, pattern := range excludes {
		if matched, _ := filepath.Match(pattern, base); matched {
			return false
		}
	}
	if len(includes) == 0 {
		return true
	}
	for _, pattern := range includes {
		if matched, _ := filepath.Match(pattern, base); matched {
			return true
		}
	}
	return false
}

// searchFiles runs bounded-concurrent, committing in file order so a truncated result is the same on every run.
func (h *Handler) searchFiles(ctx context.Context, files []string, opts grepOptions, maxMatches, offset int) GrepOutput {
	out := GrepOutput{Matches: []GrepMatch{}}
	skip, taken := offset, 0

	// take reports whether the page is still open after admitting one more result.
	take := func(admit func()) bool {
		if skip > 0 {
			skip--
			return true
		}
		if taken >= maxMatches {
			out.Truncated = true
			return false
		}
		admit()
		taken++
		return true
	}

	unopened := 0
	stats := workpool.RunOrdered(ctx, files, workpool.Options{},
		func(ctx context.Context, _ int, path string) fileHits {
			if ctx.Err() != nil {
				return fileHits{}
			}
			return searchSingleFile(ctx, path, opts)
		},
		func(_ int, hits fileHits) bool {
			if hits.binary {
				out.BinaryFilesSkipped++
			}
			if hits.unopened {
				unopened++
			}
			if hits.count == 0 {
				return true
			}
			out.FilesMatched++
			switch opts.mode {
			case outputModeFiles:
				path := hits.matches[0].Path
				return take(func() { out.Files = append(out.Files, path) })
			case outputModeCount:
				c := GrepFileCount{Path: hits.matches[0].Path, Count: hits.count}
				return take(func() { out.Counts = append(out.Counts, c) })
			}
			for _, m := range hits.matches {
				admit := func() {
					m.Before = hits.before(m.Line, opts.contextBefore)
					m.After = hits.after(m.Line, opts.contextAfter)
					out.Matches = append(out.Matches, m)
				}
				if !take(admit) {
					return false
				}
			}
			return true
		})

	// Only the committed files were accounted for; a full page stops the rest.
	out.FilesSearched = stats.Committed - unopened

	// totalMatches is what the page holds: lines, or paths, or the summed counts.
	out.TotalMatches = taken
	if opts.mode == outputModeCount {
		out.TotalMatches = 0
		for _, c := range out.Counts {
			out.TotalMatches += c.Count
		}
	}
	return out
}

// grepLineCap is the longest line searched whole in memory, which covers real minified files; only a line past it is searched in pieces.
// A variable so that tests can reach the piece path without a 64 MiB line.
var grepLineCap = 64 << 20

// grepPieceOverlap is how much of a piece is left to be searched with the next one: a match starting in it is found there, whole.
// Known limits of a line past grepLineCap: a match longer than this can be missed at a cut, matches that touch each other across a cut can come out shifted,
// and a match that is itself not reported, because it starts on the one character of left context (^ab|b with that character an a)
// or ends at the cut under an end anchor, hides a real shorter one inside it.
const grepPieceOverlap = 64 << 10

// maxGrepTextBytes caps a line handed back as text, before or after.
const maxGrepTextBytes = 4096

// looksAtItsEnd reports a pattern that asks what follows a match ($, \z, \b, \B): at the end of a cut piece the answer would be wrong.
func looksAtItsEnd(re *regexp.Regexp) bool {
	tree, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		return true
	}
	var walk func(*syntax.Regexp) bool
	walk = func(node *syntax.Regexp) bool {
		switch node.Op {
		case syntax.OpEndLine, syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
			return true
		}
		return slices.ContainsFunc(node.Sub, walk)
	}
	return walk(tree)
}

// searchSingleFile streams one file; outside content mode it only counts, building nothing to discard.
func searchSingleFile(ctx context.Context, path string, opts grepOptions) fileHits {
	f, info, err := openRegular(path)
	if err != nil {
		return fileHits{unopened: true}
	}
	defer f.Close()

	br, name := openGrepText(ctx, f, info.Size(), opts.encoding, opts.fallback)
	if ctx.Err() != nil {
		return fileHits{} // the detection was cut short, so the encoding is a guess
	}
	// Decode first: UTF-16 text is full of NUL bytes, so classify the decoded head.
	// The head alone decides, so every output mode and page size skips the same files.
	head := textstream.Head(br)
	if len(head) == 0 {
		return fileHits{}
	}
	if textstream.IsBinary(head) {
		return fileHits{binary: true}
	}
	content := opts.mode == outputModeContent
	all := content && opts.matchesOnly // every occurrence; otherwise a line is one hit

	lines := textstream.NewLines(br, grepLineCap)
	var hits fileHits
	before := newLineRing(opts.contextBefore)
	afterUntil := 0 // the last line still owed to a match as trailing context
	lineNum := 1
	full := false

	// State of a line past grepLineCap, which comes in pieces. search is carry joined to the piece; carry starts with lookbehind bytes of left context.
	var carry, joined, lineStart []byte
	continued := false // this piece is not the first of its line
	base := 0          // byte offset of search[0] in the line
	lookbehind := 0
	endMatters := -1 // looksAtItsEnd, worked out at the first cut: 0 no, 1 yes
	lineHit := false // outside matchesOnly a line counts once, however many pieces it comes in
	for {
		line, cut, err := lines.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fileHits{}
		}
		search := line
		if continued {
			joined = append(append(joined[:0], carry...), line...)
			search = joined
		}

		// Context is whole lines: a later piece of a long line is not the next line.
		if lineNum <= afterUntil && !continued {
			if _, kept := hits.context[lineNum]; !kept {
				hits.context[lineNum] = clipLine(line, 0)
			}
		}
		// The page is full; read on only until the last matches have their trailing context.
		if full && lineNum >= afterUntil {
			break
		}

		// A cut piece reports only the matches that start before its last grepPieceOverlap bytes; the next piece finds the rest whole.
		ownTo, dropAtEnd := len(search)+1, false
		if cut {
			ownTo = runeStartAtOrBefore(search, max(len(search)-grepPieceOverlap, lookbehind))
			if endMatters < 0 {
				endMatters = 0
				if looksAtItsEnd(opts.re) {
					endMatters = 1
				}
			}
			dropAtEnd = endMatters == 1
		}
		if !full && (all || !lineHit) {
			want := 1
			if all {
				want = max(opts.perFileLimit-hits.count, 0)
			}
			locs := pieceMatches(opts.re, search, lookbehind, ownTo, dropAtEnd, want)
			if len(locs) > 0 {
				lineHit = true
			}
			switch {
			case len(locs) == 0:
			case !content:
				// The path is all the caller needs, so carry it on a bare match.
				if hits.count == 0 {
					hits.matches = []GrepMatch{{Path: path}}
				}
				hits.count++
			default:
				if hits.context == nil {
					hits.context = map[int]string{}
				}
				before.keep(hits.context)
				// Capped so that a huge contextAfter cannot overflow the line number.
				afterUntil = lineNum + min(max(opts.contextAfter, 0), math.MaxInt-lineNum)
				for _, loc := range locs {
					text := clipLine(search, loc[0])
					// A piece is not the line: the marks also stand for what the line holds before and after it.
					if base > 0 && !strings.HasPrefix(text, "…") {
						text = "…" + text
					}
					if cut && !strings.HasSuffix(text, "…") {
						text += "…"
					}
					if opts.matchesOnly {
						text = clipLine(search[loc[0]:loc[1]], 0)
					}
					hits.matches = append(hits.matches, GrepMatch{
						Path:     path,
						Line:     lineNum,
						Column:   base + loc[0] + 1,
						Text:     text,
						Encoding: name,
					})
					hits.count++
				}
			}
			if opts.perFileLimit > 0 && hits.count >= opts.perFileLimit {
				if !content || afterUntil <= lineNum {
					break
				}
				full = true
			}
		}

		if !cut {
			if content {
				if continued {
					before.push(lineNum, lineStart)
				} else {
					before.push(lineNum, line)
				}
			}
			lineNum++
			continued, base, lookbehind, lineHit = false, 0, 0, false
			continue
		}
		if !continued && content && opts.contextBefore > 0 {
			lineStart = append(lineStart[:0], line[:min(len(line), maxGrepTextBytes+utf8.UTFMax)]...)
		}
		// The next piece starts where this one stopped reporting, with one character before it so that ^ and \b see real text.
		from := runeStartAtOrBefore(search, ownTo-1)
		base += from
		lookbehind = ownTo - from
		carry = append(carry[:0], search[from:]...)
		continued = true
	}
	return hits
}

// runeStartAtOrBefore steps back from at to the start of the character there; on bytes that are not utf-8 it stays at at.
func runeStartAtOrBefore(p []byte, at int) int {
	if at <= 0 {
		return 0
	}
	if at >= len(p) {
		return len(p)
	}
	for i := at; i >= 0 && i > at-utf8.UTFMax; i-- {
		if utf8.RuneStart(p[i]) {
			return i
		}
	}
	return at
}

// pieceMatches returns up to want matches, in order; want 0 means all of them.
// A match belongs to the piece when it starts at or after lookbehind and before ownTo; one that ends at the end of the piece is dropped when dropAtEnd.
func pieceMatches(re *regexp.Regexp, search []byte, lookbehind, ownTo int, dropAtEnd bool, want int) [][]int {
	var locs [][]int
	if lookbehind == 0 && want == 1 {
		if loc := re.FindIndex(search); loc != nil {
			locs = [][]int{loc}
		}
	} else {
		n := -1
		if want > 0 {
			n = want + lookbehind // room for the matches inside the left context, which are not this piece's
		}
		locs = re.FindAllIndex(search, n)
	}
	kept := locs[:0]
	for _, loc := range locs {
		if loc[0] >= ownTo || (want > 0 && len(kept) == want) {
			break
		}
		if loc[0] < lookbehind || (dropAtEnd && loc[1] == len(search)) {
			continue
		}
		kept = append(kept, loc)
	}
	return kept
}

// lineRing keeps the last size lines in buffers it reuses, so leading context costs nothing on lines that never match.
type lineRing struct {
	size  int
	bufs  [][]byte // grows as lines arrive, so a huge size costs nothing on a short file
	nums  []int    // line number per buffer
	next  int      // the oldest line once the ring is full
	fresh int      // lines pushed since keep last ran
}

func newLineRing(size int) *lineRing {
	return &lineRing{size: size}
}

func (r *lineRing) push(num int, line []byte) {
	if r.size <= 0 {
		return
	}
	// Only the part that could be handed back is kept.
	line = line[:min(len(line), maxGrepTextBytes+utf8.UTFMax)]
	if len(r.bufs) < r.size {
		r.bufs = append(r.bufs, append([]byte(nil), line...))
		r.nums = append(r.nums, num)
		r.fresh++
		return
	}
	r.bufs[r.next] = append(r.bufs[r.next][:0], line...)
	r.nums[r.next] = num
	r.next = (r.next + 1) % len(r.bufs)
	r.fresh = min(r.fresh+1, len(r.bufs))
}

// keep turns the lines pushed since it last ran into text in dst; the older ones are there already, so dense matches stay linear.
func (r *lineRing) keep(dst map[int]string) {
	n := len(r.bufs)
	for k := 1; k <= r.fresh; k++ {
		i := ((r.next-k)%n + n) % n // the newest is just before next, also while the ring is still filling and next is 0
		if _, kept := dst[r.nums[i]]; !kept {
			dst[r.nums[i]] = clipLine(r.bufs[i], 0)
		}
	}
	r.fresh = 0
}

// clipLine returns line as text, cut to maxGrepTextBytes around byte offset at and marked with … where it was cut.
func clipLine(line []byte, at int) string {
	if len(line) <= maxGrepTextBytes {
		return validText(line)
	}
	start := max(0, min(at-maxGrepTextBytes/4, len(line)-maxGrepTextBytes))
	end := start + maxGrepTextBytes
	for start < end && !utf8.RuneStart(line[start]) {
		start++
	}
	for end < len(line) && end > start && !utf8.RuneStart(line[end]) {
		end--
	}
	text := validText(line[start:end])
	if start > 0 {
		text = "…" + text
	}
	if end < len(line) {
		text += "…"
	}
	return text
}

// validText is line as a string a JSON result can carry: a line of a file that is not utf-8 after all keeps its text, with U+FFFD for the rest.
func validText(line []byte) string {
	if utf8.Valid(line) {
		return string(line)
	}
	return strings.ToValidUTF8(string(line), "\uFFFD")
}

// openGrepText picks the search encoding and returns f decoded, falling back the same way reads do; the BOM is dropped so it can't shift line 1 columns or break ^ anchors.
func openGrepText(ctx context.Context, f *os.File, size int64, forcedEncoding, fallback string) (*bufio.Reader, string) {
	if fallback == "" {
		fallback = "utf-8"
	}
	name := canonicalCharset(forcedEncoding)
	if forcedEncoding == "" {
		name = detectGrepEncoding(ctx, f, size, fallback)
	}
	br, err := textstream.NewReader(f, name)
	if err != nil {
		name = fallback
		if br, err = textstream.NewReader(f, name); err != nil {
			br, _ = textstream.NewReader(f, "utf-8")
		}
	}
	if bom, _ := br.Peek(len(contentBOM)); string(bom) == contentBOM {
		_, _ = br.Discard(len(contentBOM))
	}
	return br, name
}

// detectGrepEncoding picks the search encoding from the sampled bytes; valid UTF-8 beats a weak guess.
func detectGrepEncoding(ctx context.Context, f *os.File, size int64, fallback string) string {
	detection, sampleUTF8, err := encoding.DetectSampleFromFile(ctx, f, size)
	if err != nil || detection.Charset == "" {
		return fallback
	}
	if detection.Confidence >= encoding.MinConfidenceThreshold || !sampleUTF8 {
		return detection.Charset
	}
	return fallback
}
