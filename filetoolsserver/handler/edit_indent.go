// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

// Placing newText over lines that match oldText in all but whitespace.
// The edit is read as a change from oldText to newText: a line it keeps stays as the file has it, a line it adds is moved to the file's indentation.

import (
	"math"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
)

const (
	thoroughMatchBudget = 1_000_000 // line pairs compared before the matcher may skip frequent lines
	maxConvertedIndent  = 1000      // a longer run of tabs or spaces is left as sent
)

// placeLines returns the lines that replace block when an edit turns oldLines into newLines.
func placeLines(oldLines, newLines, block []string) []string {
	inFile := matchLines(trimLines(oldLines), trimLines(block))
	inOld := matchLines(newLines, oldLines)
	refs := indentRefs(oldLines, block, inFile)
	// A model often drops the indentation of the first line only; that line then guides none but the lines sent without any.
	indented := refs
	if first := refs[0]; len(refs) > 1 && first.line == 0 && first.sent == "" && first.file != "" {
		indented = refs[1:]
	}
	rate := rateOf(indented)

	placed := make([]string, len(newLines))
	at := 0 // where in oldLines the current line belongs
	for i, line := range newLines {
		if inOld[i] >= 0 {
			at = inOld[i]
		}
		switch {
		case inOld[i] >= 0 && inFile[at] >= 0:
			placed[i] = block[inFile[at]]
		case strings.TrimSpace(line) == "":
			placed[i] = ""
		case getLeadingWhitespace(line) != "":
			placed[i] = reindent(line, indented, rate, at)
		case i == 0:
			placed[i] = getLeadingWhitespace(block[0]) + line
		default:
			placed[i] = reindent(line, refs, rate, at)
		}
		at++
	}
	return placed
}

// matchLines pairs equal lines of a and b in order: for each line of a its index in b, or -1.
// The shared start and end pair first: among repeated lines an edit then keeps its place, and only the middle is left to search.
func matchLines(a, b []string) []int {
	pairs := make([]int, len(a))
	for i := range pairs {
		pairs[i] = -1
	}
	head := 0
	for head < min(len(a), len(b)) && a[head] == b[head] {
		pairs[head] = head
		head++
	}
	endA, endB := len(a), len(b)
	for endA > head && endB > head && a[endA-1] == b[endB-1] {
		endA, endB = endA-1, endB-1
		pairs[endA] = endB
	}
	a, b = a[head:endA], b[head:endB]
	if len(a) == 0 || len(b) == 0 {
		return pairs
	}
	skipFrequent := len(a) > thoroughMatchBudget/len(b)
	for _, m := range difflib.NewMatcherWithJunk(a, b, skipFrequent, nil).GetMatchingBlocks() {
		for k := range m.Size {
			pairs[head+m.A+k] = head + m.B + k
		}
	}
	return pairs
}

// indentRef is one line's indentation as oldText sent it and as the file has it.
type indentRef struct {
	line       int
	sent, file string
}

func indentRefs(oldLines, block []string, inFile []int) []indentRef {
	var refs []indentRef
	for i, line := range oldLines {
		if inFile[i] >= 0 && strings.TrimSpace(line) != "" {
			refs = append(refs, indentRef{i, getLeadingWhitespace(line), getLeadingWhitespace(block[inFile[i]])})
		}
	}
	if refs == nil { // a similarity match need not share a line
		refs = []indentRef{{0, getLeadingWhitespace(oldLines[0]), getLeadingWhitespace(block[0])}}
	}
	return refs
}

// reindent moves line from the edit's indentation to the file's, by the ref indented most like it, the nearest to position at on a tie.
func reindent(line string, refs []indentRef, rate indentRate, at int) string {
	indent := getLeadingWhitespace(line)
	var best indentRef
	bestShared, bestApart, bestAway := 0, math.MaxInt, 0
	for _, ref := range refs {
		shared := 0
		for shared < min(len(indent), len(ref.sent)) && indent[shared] == ref.sent[shared] {
			shared++
		}
		apart, away := len(indent)+len(ref.sent)-2*shared, max(ref.line-at, at-ref.line)
		if apart < bestApart || apart == bestApart && away < bestAway {
			best, bestShared, bestApart, bestAway = ref, shared, apart, away
		}
	}
	less, more := rate.convert(best.sent[bestShared:]), rate.convert(indent[bestShared:])
	return best.file[:max(0, len(best.file)-len(less))] + more + line[len(indent):]
}

// indentRate is set when the edit indents with tabs and the file with spaces, or the reverse: how many of one stand for how many of the other.
type indentRate struct {
	sent, file         int
	sentUnit, fileUnit string
}

// rateOf reads the rate off the smallest step in depth between neighbouring refs, starting from column 0.
func rateOf(refs []indentRef) indentRate {
	var rate indentRate
	var prev indentRef
	for _, ref := range refs {
		sent, file := len(ref.sent)-len(prev.sent), len(ref.file)-len(prev.file)
		if sent < 0 {
			sent, file = -sent, -file
		}
		if sent > 0 && file > 0 && (rate.sent == 0 || sent <= rate.sent) {
			sentUnit, fileUnit := (ref.sent + prev.sent)[:1], (ref.file + prev.file)[:1]
			if sentUnit != fileUnit {
				rate = indentRate{sent, file, sentUnit, fileUnit}
			}
		}
		prev = ref
	}
	return rate
}

// convert puts a run of the edit's tabs or spaces in the file's; anything else stays as sent.
func (r indentRate) convert(s string) string {
	if r.sent == 0 || strings.Trim(s, r.sentUnit) != "" || max(len(s), r.file) > maxConvertedIndent || len(s)*r.file%r.sent != 0 {
		return s
	}
	return strings.Repeat(r.fileUnit, len(s)*r.file/r.sent)
}

func getLeadingWhitespace(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}
