// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

// Package updater checks for new releases on GitHub and notifies users.
package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/install"
)

const (
	RepoURL = "https://github.com/dimitar-grigorov/mcp-file-tools"

	// CheckInterval respects GitHub's rate limits.
	CheckInterval = 30 * time.Minute

	httpTimeout = 10 * time.Second

	// A release is a few KB of JSON; the cap keeps a misbehaving proxy from filling memory.
	maxReleaseBytes = 1 << 20

	// The changelog is newest first, so a cut body loses only the oldest releases.
	maxChangelogBytes = 1 << 20

	// Enough for several releases without crowding the rest of the result.
	maxChangesBytes = 4 << 10
)

// Variables so tests can point them at a local server.
var (
	updateCheckURL = "https://api.github.com/repos/dimitar-grigorov/mcp-file-tools/releases/latest"
	changelogURL   = "https://raw.githubusercontent.com/dimitar-grigorov/mcp-file-tools/%s/CHANGELOG.md"
	userCacheDir   = os.UserCacheDir
)

// cache stores the last check result to avoid excessive API calls
type cache struct {
	LastCheck     time.Time `json:"lastCheck"`
	LatestVersion string    `json:"latestVersion"`
	// Changes runs from ChangesFrom to LatestVersion; "" with ChangesFrom set is a cached failure.
	ChangesFrom string `json:"changesFrom,omitempty"`
	Changes     string `json:"changes,omitempty"`
}

func disabled(currentVersion string) bool {
	return os.Getenv("MCP_NO_UPDATE_CHECK") == "1" || currentVersion == "dev" || currentVersion == ""
}

// Check returns "" with no update, MCP_NO_UPDATE_CHECK=1, a dev build or an error; force skips the cache.
func Check(ctx context.Context, currentVersion string, force bool, env install.Env) string {
	if disabled(currentVersion) {
		return ""
	}

	cacheFile := getCacheFile()
	c := readCache(cacheFile)

	if force || c == nil || stale(c.LastCheck) {
		latest, err := fetchLatestVersion(ctx)
		if err != nil && ctx.Err() != nil {
			// Cancelled by the caller, which says nothing about GitHub.
			return ""
		}
		// A failure is cached as "" too, so an offline machine asks GitHub once per CheckInterval.
		c = &cache{LastCheck: time.Now(), LatestVersion: latest}
		writeCache(cacheFile, c)
	}

	if isNewerVersion(c.LatestVersion, currentVersion) {
		return fmt.Sprintf("mcp-file-tools update available: %s → %s\n%s",
			currentVersion, c.LatestVersion, updateSteps(env))
	}
	return ""
}

// Changes returns the changelog from currentVersion to the cached latest release, "" with no update or on any failure.
func Changes(ctx context.Context, currentVersion string) string {
	if disabled(currentVersion) {
		return ""
	}
	cacheFile := getCacheFile()
	c := readCache(cacheFile)
	if c == nil || !isNewerVersion(c.LatestVersion, currentVersion) {
		return ""
	}
	if c.ChangesFrom == currentVersion {
		return c.Changes
	}

	changes := fetchChanges(ctx, currentVersion, c.LatestVersion)
	if ctx.Err() != nil {
		return changes
	}
	// Re-read: a concurrent forced check may have stored a newer release these notes do not reach.
	if cur := readCache(cacheFile); cur != nil && cur.LatestVersion == c.LatestVersion {
		cur.ChangesFrom, cur.Changes = currentVersion, changes
		writeCache(cacheFile, cur)
	}
	return changes
}

// stale treats a negative age as stale: a clock set back would otherwise stop checks until it catches up.
func stale(lastCheck time.Time) bool {
	age := time.Since(lastCheck)
	return age < 0 || age >= CheckInterval
}

// updateSteps lists only steps that work here: a plugin ignores a re-downloaded binary, a manual install plugin commands.
func updateSteps(env install.Env) string {
	if env.Method == install.Plugin && env.Client == install.Codex {
		return "Codex updates the plugin by itself at its next start. To do it now:\n" +
			"  codex plugin marketplace upgrade mcp-file-tools\n" +
			"then start a new Codex session.\n" +
			"Instructions: " + RepoURL + "#codex"
	}
	if env.Method == install.Plugin {
		return "Update the plugin:\n" +
			"  claude plugin marketplace update mcp-file-tools\n" +
			"  claude plugin update mcp-file-tools@mcp-file-tools\n" +
			"Instructions: " + RepoURL + "#updating-the-plugin"
	}

	steps := "To update, re-download the binary over the existing one (go install: run it again, Docker: rebuild the image)"
	switch env.Client {
	case install.ClaudeCode:
		steps += " after closing all Claude Code sessions (the binary is locked while running)."
	case install.Codex:
		steps += " after closing all Codex sessions; the codex mcp entry keeps working."
	default:
		steps += " after closing the MCP client (the binary may be locked while running)."
	}
	steps += "\nInstructions: " + RepoURL + "#update"

	// Skipped when CLI directories exist, since the plugin would lose them.
	if env.Client == install.ClaudeCode && env.RootsOnly {
		steps += "\nThis install takes its directories from the workspace, so the Claude Code " +
			"plugin (" + RepoURL + "#claude-code-plugin-recommended) would reach the same " +
			"files and update itself. Switching is optional."
	}
	return steps
}

func fetchLatestVersion(ctx context.Context) (string, error) {
	body, err := httpGet(ctx, updateCheckURL, "application/vnd.github.v3+json", maxReleaseBytes)
	if err != nil {
		return "", err
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return "", err
	}
	return strings.TrimPrefix(release.TagName, "v"), nil
}

// fetchChanges returns "" on any failure, so the update notice never depends on the changelog.
func fetchChanges(ctx context.Context, current, latest string) string {
	body, err := httpGet(ctx, fmt.Sprintf(changelogURL, "v"+latest), "", maxChangelogBytes)
	if err != nil {
		return ""
	}
	return extractChanges(string(body), current, latest)
}

func httpGet(ctx context.Context, url, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", "mcp-file-tools-update-checker")

	client := &http.Client{Timeout: httpTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// changelogHeading matches "## [4.6.3] - 2026-11-23"; "## [Unreleased]" only ends the section before it.
var changelogHeading = regexp.MustCompile(`^## \[(\d+\.\d+\.\d+[^\]]*)\]`)

// extractChanges returns the changelog sections after current up to latest, newest first, capped at maxChangesBytes.
func extractChanges(changelog, current, latest string) string {
	var sections []string
	var sec []string
	flush := func() {
		if sec != nil {
			sections = append(sections, strings.TrimRight(strings.Join(sec, "\n"), "\n\t "))
			sec = nil
		}
	}
	for line := range strings.Lines(strings.ReplaceAll(changelog, "\r\n", "\n")) {
		line = strings.TrimSuffix(line, "\n")
		if strings.HasPrefix(line, "## ") {
			flush()
			if m := changelogHeading.FindStringSubmatch(line); m != nil &&
				isNewerVersion(m[1], current) && !isNewerVersion(m[1], latest) {
				sec = []string{line}
			}
			continue
		}
		if sec != nil {
			sec = append(sec, line)
		}
	}
	flush()
	if len(sections) == 0 {
		return ""
	}

	var b strings.Builder
	shown, cut := 0, false
	for _, s := range sections {
		if shown > 0 && b.Len()+2+len(s) > maxChangesBytes {
			break
		}
		if len(s) > maxChangesBytes {
			s, cut = s[:strings.LastIndexByte(s[:maxChangesBytes], '\n')+1]+"…", true
		}
		if shown > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(s)
		shown++
	}
	full := RepoURL + "/blob/v" + latest + "/CHANGELOG.md"
	if rest := len(sections) - shown; rest > 0 {
		fmt.Fprintf(&b, "\n\n%d older releases not shown: %s", rest, full)
	} else if cut {
		fmt.Fprintf(&b, "\n\nShortened; full changelog: %s", full)
	}
	return b.String()
}

// getCacheFile returns the cache path, or "" when there is no user cache dir.
func getCacheFile() string {
	if dir, err := userCacheDir(); err == nil {
		return filepath.Join(dir, "mcp-file-tools", "update-check.json")
	}
	return ""
}

func readCache(path string) *cache {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var c cache
	if json.Unmarshal(data, &c) != nil {
		return nil
	}
	return &c
}

// CachedLatestVersion returns the latest version from the cache file, if available.
func CachedLatestVersion() string {
	if c := readCache(getCacheFile()); c != nil {
		return c.LatestVersion
	}
	return ""
}

func writeCache(path string, c *cache) {
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	data, _ := json.Marshal(c)
	_ = os.WriteFile(path, data, 0644)
}

// isNewerVersion compares major.minor.patch; pre-release suffixes are ignored.
func isNewerVersion(latest, current string) bool {
	l, c := parseVersion(latest), parseVersion(current)
	for i := range 3 {
		if l[i] > c[i] {
			return true
		}
		if l[i] < c[i] {
			return false
		}
	}
	return false
}

// parseVersion reads [major, minor, patch] from "1.2.3", "v1.2.3", "1.2.3-beta", "1.2" or "1"; missing parts are 0.
func parseVersion(v string) [3]int {
	v = strings.TrimPrefix(v, "v")
	parts := strings.Split(v, ".")
	var r [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		r[i], _ = strconv.Atoi(strings.Split(parts[i], "-")[0])
	}
	return r
}
