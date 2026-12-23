// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// HandleConvertEncoding converts one file (path) or a batch (paths) to a target
// encoding. With dryRun it reports what would happen without touching anything.
func (h *Handler) HandleConvertEncoding(ctx context.Context, req *mcp.CallToolRequest, input ConvertEncodingInput) (*mcp.CallToolResult, ConvertEncodingOutput, error) {
	if input.To == "" {
		return errorResult("target encoding (to) is required"), ConvertEncodingOutput{}, nil
	}
	if input.Path != "" && len(input.Paths) > 0 {
		return errorResult("pass either path (one file) or paths (a batch), not both"), ConvertEncodingOutput{}, nil
	}

	batch := len(input.Paths) > 0
	paths := input.Paths
	if !batch {
		if input.Path == "" {
			return errorResult("path is required (or paths for a batch)"), ConvertEncodingOutput{}, nil
		}
		paths = []string{input.Path}
	}

	// Resolve the BOM policy and target encoding before anything mutates a file
	policy, err := parseBOMPolicy(input.BOM)
	if err != nil {
		return errorResult(err.Error()), ConvertEncodingOutput{}, nil
	}

	targetEncodingName := strings.ToLower(input.To)
	if _, ok := encoding.Get(targetEncodingName); !ok {
		return errorResult(fmt.Sprintf("unsupported target encoding: %s. Use list_encodings to see available encodings.", input.To)), ConvertEncodingOutput{}, nil
	}

	// A batch is the only slow case, so it is the only one worth reporting on.
	var progress *progressReporter
	if batch {
		progress = newProgressReporter(req, len(paths))
	}

	results := make([]ConvertFileResult, 0, len(paths))
	for i, p := range paths {
		if r := cancelled(ctx); r != nil {
			return r, ConvertEncodingOutput{}, nil
		}
		results = append(results, h.convertOne(ctx, p, input, policy, targetEncodingName))
		progress.step(ctx, i+1, filepath.Base(p))
	}

	output := ConvertEncodingOutput{
		TargetEncoding: targetEncodingName,
		DryRun:         input.DryRun,
	}

	// One file addressed by path keeps the flat, pre-batch output shape
	if !batch {
		r := results[0]
		if r.Error != "" {
			return errorResult(r.Error), ConvertEncodingOutput{}, nil
		}
		output.Message = r.Message
		output.SourceEncoding = r.SourceEncoding
		output.BackupPath = r.BackupPath
		output.HasBOM = r.HasBOM
		output.BOMType = r.BOMType
		output.Changed = r.Changed
		return &mcp.CallToolResult{}, output, nil
	}

	var changed, unchanged int
	for _, r := range results {
		switch {
		case r.Error != "":
			output.ErrorCount++
			output.Errors = append(output.Errors, fmt.Sprintf("%s: %s", r.Path, r.Error))
		case r.Changed:
			changed++
		default:
			unchanged++
		}
	}
	output.Results = results
	output.SuccessCount = changed + unchanged
	output.Changed = changed > 0

	verb := "converted"
	if input.DryRun {
		verb = "would convert"
	}
	output.Message = fmt.Sprintf("%d of %d files %s to %s", changed, len(results), verb, targetEncodingName)
	if unchanged > 0 {
		output.Message += fmt.Sprintf("; %d already %s", unchanged, targetEncodingName)
	}
	if output.ErrorCount > 0 {
		output.Message += fmt.Sprintf("; %d failed (see results)", output.ErrorCount)
	}
	return &mcp.CallToolResult{}, output, nil
}

// convertOne reports a failure in the result's Error field rather than aborting, so a batch can report every file.
func (h *Handler) convertOne(ctx context.Context, path string, input ConvertEncodingInput, policy bomPolicy, targetEncodingName string) ConvertFileResult {
	res := ConvertFileResult{Path: path}

	v := h.ValidatePath(path)
	if !v.Ok() {
		res.Error = v.Err.Error()
		return res
	}
	defer h.fileLocks.lock(v.Path)()

	originalMode := getFileMode(v.Path)

	// One handle for detection, the BOM and every pass of the conversion.
	f, info, err := openRegular(v.Path)
	if err != nil {
		res.Error = fmt.Sprintf("failed to read file: %v", err)
		return res
	}
	defer f.Close()

	sourceEncodingName, sourceBOM, errMsg := convertSource(ctx, f, info.Size(), v.Path, input)
	if errMsg != "" {
		res.Error = errMsg
		return res
	}
	res.SourceEncoding = sourceEncodingName

	targetBOM, err := bomBytesForPolicy(policy, targetEncodingName, sourceBOM)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	hasBOM := len(targetBOM) > 0

	// Strip any BOM before decoding — it is transport, not content
	sourceBOMSize := 0
	if sourceBOM.HasBOM {
		sourceBOMSize = encoding.BOMSize(sourceBOM.Type)
	}

	// decide runs once the stream is through: the file is rewritten only when the bytes differ.
	decide := func(same bool) (commit bool, backupPath string, err error) {
		res.HasBOM = hasBOM
		if hasBOM {
			res.BOMType = canonicalCharset(targetEncodingName)
		}
		// Nothing to do if the target bytes match what is already on disk
		if same {
			res.Message = fmt.Sprintf("%s is already %s, left unchanged", path, targetEncodingName)
			return false, "", nil
		}
		if input.Backup {
			backupPath = v.Path + ".bak"
			// A repeat run would replace the only copy of the original with an already converted file.
			if _, err := os.Lstat(backupPath); err == nil {
				return false, "", fmt.Errorf("backup %s already exists and may be the only copy of the original. NOTHING was changed. The file may already be converted: read it before retrying, and move the backup aside only if it is not", backupPath)
			}
			res.BackupPath = backupPath
		}
		res.Changed = true
		return !input.DryRun, backupPath, nil
	}
	// failure is what the conversion or the backup check reported; any other error is the write itself failing.
	failure := ""
	convert := func(w io.Writer, probe bool) (bool, string, error) {
		same, err := convertStream(f, v.Path, sourceBOMSize, sourceEncodingName, targetEncodingName, targetBOM, w, probe)
		if errors.Is(err, errOutputDiffers) {
			return false, "", err
		}
		if err == nil {
			var commit bool
			var backupPath string
			if commit, backupPath, err = decide(same); err == nil {
				return commit, backupPath, nil
			}
		}
		failure = err.Error()
		// Surface the offending characters as data too, so a dry run over a
		// whole tree is machine-readable and not just a wall of prose.
		if ue, ok := errors.AsType[*encoding.UnsupportedError](err); ok {
			res.Unsupported = ue.Runes
			res.UnsupportedCount = ue.Total
			failure = fmt.Sprintf("failed to encode to %s: %v", targetEncodingName, err)
		}
		return false, "", err
	}

	if input.DryRun {
		_, _, err = convert(io.Discard, false)
	} else {
		// Compared first, up to the first byte that differs: a conversion that changes nothing needs no temp file, so no room or write access for one.
		if _, _, err = convert(io.Discard, true); errors.Is(err, errOutputDiffers) {
			err = atomicWriteFrom(v.Path, originalMode, func(w io.Writer) (bool, string, error) {
				defer f.Close() // gone before the rename over it
				return convert(w, false)
			})
		}
	}
	if err != nil {
		res.Changed = false
		res.BackupPath = ""
		res.Error = failure
		if failure == "" {
			res.Error = fmt.Sprintf("failed to write converted file: %v", err)
		}
		return res
	}
	if !res.Changed {
		return res
	}

	if input.DryRun {
		res.Message = fmt.Sprintf("Would convert %s from %s to %s", path, sourceEncodingName, targetEncodingName)
		return res
	}
	res.Message = fmt.Sprintf("Successfully converted %s from %s to %s", path, sourceEncodingName, targetEncodingName)
	if res.BackupPath != "" {
		res.Message += fmt.Sprintf(" (backup: %s)", res.BackupPath)
	}
	return res
}

// convertSource names the encoding to convert from and the BOM the file carries, from its head and samples; errMsg is the refusal otherwise.
func convertSource(ctx context.Context, f *os.File, size int64, path string, input ConvertEncodingInput) (name string, bom bomInfo, errMsg string) {
	if input.From != "" {
		name = strings.ToLower(input.From)
		if _, ok := encoding.Get(name); !ok {
			return "", bomInfo{}, fmt.Sprintf("unsupported source encoding: %s. Use list_encodings to see available encodings.", input.From)
		}
	} else {
		detection, _, err := encoding.DetectSampleFromFile(ctx, f, size)
		if err != nil {
			return "", bomInfo{}, fmt.Sprintf("failed to read file: %v", err)
		}
		if detection.Charset == "" {
			return "", bomInfo{}, "could not detect source encoding. Please specify 'from' parameter." + alternativesSuffix(path, "")
		}
		// A bad guess writes nonsense that then detects as valid utf-8.
		if detection.Confidence < encoding.MinConfidenceThreshold && !input.AllowLowConfidence {
			return "", bomInfo{}, fmt.Sprintf(
				"source encoding looks like %s but detection is only %d%% confident (needs %d%%). "+
					"Pass from=%q to confirm it, a different encoding to override it, or allowLowConfidence=true to accept the guess.",
				detection.Charset, detection.Confidence, encoding.MinConfidenceThreshold, detection.Charset) +
				alternativesSuffix(path, detection.Charset)
		}
		name = detection.Charset
		if _, ok := encoding.Get(name); !ok {
			return "", bomInfo{}, fmt.Sprintf("detected encoding %s is not supported. Please specify 'from' parameter.", name) +
				alternativesSuffix(path, name)
		}
	}

	head := make([]byte, 4)
	n, _ := f.ReadAt(head, 0)
	_, bom = splitBOM(head[:n])
	if input.From != "" {
		if err := checkBOMConflict(bom, name); err != nil {
			return "", bomInfo{}, err.Error()
		}
	}
	return name, bom, ""
}
