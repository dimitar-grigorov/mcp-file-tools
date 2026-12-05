// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/workpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HandleReadMultipleFiles reads files concurrently. A failure on one file is
// reported in its own result rather than failing the batch.
func (h *Handler) HandleReadMultipleFiles(ctx context.Context, req *mcp.CallToolRequest, input ReadMultipleFilesInput) (*mcp.CallToolResult, ReadMultipleFilesOutput, error) {
	if len(input.Paths) == 0 {
		return errorResult("paths array is required and must contain at least one path"), ReadMultipleFilesOutput{}, nil
	}
	results := make([]FileReadResult, len(input.Paths))

	// Every path gets a result even under cancellation, hence DispatchAfterCancel.
	workpool.RunOrdered(ctx, input.Paths, workpool.Options{DispatchAfterCancel: true},
		func(ctx context.Context, _ int, path string) FileReadResult {
			if ctx.Err() != nil {
				return FileReadResult{
					Path:      path,
					Error:     "operation cancelled",
					ErrorCode: ErrCodeOperationFailed,
				}
			}
			return h.readSingleFile(ctx, path, input.Encoding)
		},
		func(idx int, result FileReadResult) bool {
			results[idx] = result
			return true
		})

	var successCount, errorCount int
	var errorSummary []string
	for _, r := range results {
		if r.Error != "" {
			errorCount++
			errorSummary = append(errorSummary, fmt.Sprintf("%s: %s", r.Path, r.Error))
		} else {
			successCount++
		}
	}

	return &mcp.CallToolResult{}, ReadMultipleFilesOutput{
		Results:      results,
		SuccessCount: successCount,
		ErrorCount:   errorCount,
		Errors:       errorSummary,
	}, nil
}

// readSingleFile reads a single file with optional encoding.
func (h *Handler) readSingleFile(ctx context.Context, path, requestedEncoding string) FileReadResult {
	result := FileReadResult{Path: path}

	v := h.ValidatePath(path)
	if !v.Ok() {
		// No path here: a validation error's own message is the useful one.
		result.Error, result.ErrorCode = mapOperationError(v.Err, "", ErrCodeInvalidPath)
		return result
	}

	encResult, err := h.resolveEncoding(ctx, requestedEncoding, v.Path)
	if err != nil {
		result.Error = err.Error()
		result.ErrorCode = ErrCodeEncoding
		return result
	}

	read, err := readTextStream(v.Path, encResult, readRange{maxBytes: math.MaxInt64, sniffBinary: requestedEncoding == ""})
	if err != nil {
		if errors.Is(err, ErrBinaryFile) {
			result.Error, result.ErrorCode = mapOperationError(err, "", ErrCodeIO)
			return result
		}
		result.Error, result.ErrorCode = mapOperationError(
			fmt.Errorf("failed to read file: %w", err), v.Path, ErrCodeIO)
		return result
	}

	result.Content = read.content
	result.ContentHash = read.hash
	if encResult.autoDetected {
		result.DetectedEncoding = encResult.detectedEncoding
		result.EncodingConfidence = encResult.encodingConfidence
		result.Hint = encResult.fallbackHint
		// As read_text_file: detection reads samples, and the bad bytes may lie between them.
		if result.Hint == "" && encoding.IsUTF8(encResult.name) && !read.validUTF8 {
			result.Hint = undetectedLegacyHint
		}
	}

	return result
}
