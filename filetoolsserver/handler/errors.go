// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/errkind"
	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/filesystem"
)

// Sentinel errors for handler operations.
// Match with errors.Is(); the attached Kind is what mapOperationError classifies on.

// Input validation errors
var (
	ErrPathRequired        = errkind.New(errkind.InvalidPath, "path is required and must be a non-empty string")
	ErrPatternRequired     = errkind.New(errkind.InvalidInput, "pattern is required and must be a non-empty string")
	ErrPathMustBeDirectory = errkind.New(errkind.InvalidPath, "path must be a directory")
)

// Encoding errors
var (
	// Wrap to include the encoding name: fmt.Errorf("%w: %s", ErrEncodingUnsupported, name)
	ErrEncodingUnsupported = errkind.New(errkind.Encoding, "unsupported encoding")

	ErrBOMEncodingConflict = errkind.New(errkind.Encoding, "BOM conflicts with requested encoding")

	// ErrBOMPolicyInvalid is also returned for a policy the encoding cannot satisfy.
	ErrBOMPolicyInvalid = errkind.New(errkind.InvalidInput, "invalid bom policy")

	ErrLineEndingPolicyInvalid = errkind.New(errkind.InvalidInput, "invalid lineEndings policy")
	ErrLineEndingActionInvalid = errkind.New(errkind.InvalidInput, `invalid action — valid: "detect", "convert"`)
	ErrLineEndingStyleRequired = errkind.New(errkind.InvalidInput, `style is required for action="convert" — "lf" or "crlf"`)
)

// File content errors
var (
	// ErrBinaryFile is returned by the text tools for a file whose decoded head holds a NUL.
	ErrBinaryFile = errkind.New(errkind.InvalidInput, "looks like a binary file, not text")

	ErrNotRegularFile = filesystem.ErrNotRegularFile
)

// Edit operation errors
var (
	// Wrap to include context: fmt.Errorf("%w:\n%s", ErrEditNoMatch, oldText)
	ErrEditNoMatch = errkind.New(errkind.InvalidInput, "could not find exact match for edit")

	ErrOldTextEmpty = errkind.New(errkind.InvalidInput, "edit old_text cannot be empty")

	// ErrEditAmbiguous is returned when oldText matches more than once and replaceAll is unset.
	ErrEditAmbiguous = errkind.New(errkind.InvalidInput, "oldText matches more than one place")
)
