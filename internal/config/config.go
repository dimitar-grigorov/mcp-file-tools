// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

// Package config provides configuration management for MCP file tools server.
package config

import (
	"log/slog"
	"os"
	"strings"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/encoding"
)

const (
	// Environment variable names
	EnvDefaultEncoding     = "MCP_DEFAULT_ENCODING"
	EnvDefaultLineEnding   = "MCP_DEFAULT_LINE_ENDINGS"
	EnvDetectionCandidates = "MCP_DETECTION_CANDIDATES"

	// Default values
	DefaultEncoding = "utf-8"
)

// Config holds server configuration loaded from environment variables.
type Config struct {
	// DefaultEncoding is the write fallback for new files and inconclusive detection.
	DefaultEncoding string

	// DefaultEncodingFromEnv reports whether MCP_DEFAULT_ENCODING set DefaultEncoding.
	DefaultEncodingFromEnv bool

	// DefaultLineEndings ("crlf"/"lf") is the write fallback; empty writes content unchanged.
	DefaultLineEndings string

	// DetectionCandidates pins what detection may answer, in priority order; empty is unrestricted.
	DetectionCandidates []string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() *Config {
	cfg := &Config{
		DefaultEncoding: DefaultEncoding,
	}

	if enc := os.Getenv(EnvDefaultEncoding); enc != "" {
		if _, ok := encoding.Get(enc); ok {
			cfg.DefaultEncoding = enc
			cfg.DefaultEncodingFromEnv = true
		} else {
			slog.Warn("invalid MCP_DEFAULT_ENCODING, using default", "value", enc, "fallback", DefaultEncoding)
		}
	}

	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvDefaultLineEnding))) {
	case "crlf":
		cfg.DefaultLineEndings = "crlf"
	case "lf":
		cfg.DefaultLineEndings = "lf"
	case "":
	default:
		slog.Warn("invalid MCP_DEFAULT_LINE_ENDINGS, ignoring", "value", os.Getenv(EnvDefaultLineEnding))
	}

	cfg.DetectionCandidates = parseDetectionCandidates(os.Getenv(EnvDetectionCandidates))

	return cfg
}

// parseDetectionCandidates canonicalizes a comma-separated list, skipping names the registry does not know.
func parseDetectionCandidates(raw string) []string {
	var candidates []string
	for name := range strings.SplitSeq(raw, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if canonical, ok := encoding.Canonical(name); ok {
			candidates = append(candidates, canonical)
		} else {
			slog.Warn("unknown encoding in "+EnvDetectionCandidates+", skipping", "value", name)
		}
	}
	return candidates
}
