// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HandleDetectEncoding detects the encoding of a file
func (h *Handler) HandleDetectEncoding(ctx context.Context, req *mcp.CallToolRequest, input DetectEncodingInput) (*mcp.CallToolResult, DetectEncodingOutput, error) {
	v := h.ValidatePath(input.Path)
	if !v.Ok() {
		return v.Result, DetectEncodingOutput{}, nil
	}

	// With no mode asked for, the answer is what the other tools will decode the file with.
	detect := func() (encoding.DetectionResult, error) { return encoding.DetectForUse(ctx, v.Path) }
	if input.Mode != "" {
		detect = func() (encoding.DetectionResult, error) { return encoding.DetectFromFile(v.Path, input.Mode) }
	}
	result, err := detect()
	if err != nil {
		return errorResult(err.Error()), DetectEncodingOutput{}, nil
	}

	if result.Charset == "" {
		// No verdict is exactly when a caller needs somewhere to go next, so the refusal carries the ranking.
		message := "could not detect encoding."
		if alternatives := encoding.FormatCandidates(detectionCandidates(ctx, v.Path, input.Mode)); alternatives != "" {
			message += " Other candidates: " + alternatives + "."
		}
		return errorResult(message), DetectEncodingOutput{}, nil
	}

	output := DetectEncodingOutput{
		Encoding:   result.Charset,
		Confidence: result.Confidence,
		HasBOM:     result.HasBOM,
	}
	if inDoubt(result) {
		output.Candidates = rankedCandidates(detectionCandidates(ctx, v.Path, input.Mode), result.Charset)
	}

	return &mcp.CallToolResult{}, output, nil
}

// inDoubt: a low-confidence guess, or a charset the registry cannot read.
// Anything else is settled, and ranking costs a second detection pass.
func inDoubt(result encoding.DetectionResult) bool {
	if result.HasBOM {
		return false
	}
	if result.Confidence < encoding.HighConfidenceThreshold {
		return true
	}
	_, supported := encoding.Get(result.Charset)
	return !supported
}

// detectionCandidates ranks over the bytes the detection in that mode decided on; no mode is the detection the other tools use.
func detectionCandidates(ctx context.Context, path, mode string) []encoding.Candidate {
	if mode == "" {
		ranked, _ := encoding.CandidatesForUse(ctx, path)
		return ranked
	}
	ranked, _ := encoding.CandidatesFromFile(path, mode)
	return ranked
}

// rankedCandidates is nil when the detector's one answer is the one reported.
func rankedCandidates(ranked []encoding.Candidate, detected string) []EncodingCandidate {
	if ranked == nil {
		return nil
	}
	if len(ranked) == 1 && encoding.SameCharset(ranked[0].Charset, detected) {
		return nil
	}

	out := make([]EncodingCandidate, 0, len(ranked))
	for _, candidate := range ranked {
		out = append(out, EncodingCandidate{
			Encoding:   candidate.Charset,
			Confidence: candidate.Confidence,
		})
	}
	return out
}
