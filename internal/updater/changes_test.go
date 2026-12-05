// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package updater

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dimitar-grigorov/mcp-file-tools/v4/internal/install"
)

const testChangelog = `# Changelog

Intro text.

## [Unreleased]

- Not released yet.

## [4.6.3] - 2026-11-23

- Fix three.

## [4.6.2] - 2026-10-31

- Fix two.

## [4.6.1] - 2026-10-31

- Fix one.

## [4.6.0] - 2026-10-31

- Feature.
`

func TestExtractChanges(t *testing.T) {
	tests := []struct {
		name, changelog, current, latest string
		want, notWant                    []string
		empty                            bool
	}{
		{
			name: "sections between versions", changelog: testChangelog, current: "4.6.0", latest: "4.6.3",
			want:    []string{"## [4.6.3] - 2026-11-23\n\n- Fix three.\n\n## [4.6.2]", "Fix one."},
			notWant: []string{"Unreleased", "Not released", "Feature", "Intro", "not shown"},
		},
		{
			name: "latest is the bound", changelog: testChangelog, current: "4.6.0", latest: "4.6.2",
			want: []string{"Fix two.", "Fix one."}, notWant: []string{"Fix three."},
		},
		{name: "current equals latest", changelog: testChangelog, current: "4.6.3", latest: "4.6.3", empty: true},
		{
			name: "latest missing from the changelog", changelog: testChangelog, current: "4.6.1", latest: "4.7.0",
			want: []string{"Fix three.", "Fix two."}, notWant: []string{"Fix one."},
		},
		{
			name: "CRLF", changelog: strings.ReplaceAll(testChangelog, "\n", "\r\n"), current: "4.6.2", latest: "4.6.3",
			want: []string{"## [4.6.3] - 2026-11-23\n\n- Fix three."}, notWant: []string{"\r"},
		},
		{name: "malformed", changelog: "<html><body>Not Found</body></html>", current: "4.6.0", latest: "4.6.3", empty: true},
		{name: "no versioned headings", changelog: "# Changelog\n## [Unreleased]\n- x\n", current: "4.6.0", latest: "4.6.3", empty: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractChanges(tt.changelog, tt.current, tt.latest)
			if tt.empty {
				if got != "" {
					t.Fatalf("want empty, got %q", got)
				}
				return
			}
			for _, s := range tt.want {
				if !strings.Contains(got, s) {
					t.Errorf("missing %q in:\n%s", s, got)
				}
			}
			for _, s := range tt.notWant {
				if strings.Contains(got, s) {
					t.Errorf("unexpected %q in:\n%s", s, got)
				}
			}
		})
	}
}

func TestExtractChangesCap(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Changelog\n\n")
	for i := 99; i >= 1; i-- {
		fmt.Fprintf(&b, "## [1.%d.0] - 2026-01-01\n\n- %s\n\n", i, strings.Repeat("x", 200))
	}
	got := extractChanges(b.String(), "1.0.0", "1.99.0")
	if len(got) > maxChangesBytes+200 {
		t.Errorf("not capped: %d bytes", len(got))
	}
	if !strings.HasPrefix(got, "## [1.99.0]") {
		t.Errorf("newest release not first: %q", got[:40])
	}
	if !strings.Contains(got, "older releases not shown: "+RepoURL+"/blob/v1.99.0/CHANGELOG.md") {
		t.Errorf("no note about the rest:\n%s", got[len(got)-200:])
	}

	// One section larger than the cap is cut at a line, not dropped.
	huge := "## [2.0.0] - 2026-01-01\n\n" + strings.Repeat("- line\n", 2000)
	got = extractChanges(huge, "1.0.0", "2.0.0")
	if !strings.HasPrefix(got, "## [2.0.0]") || !strings.Contains(got, "Shortened; full changelog:") || len(got) > maxChangesBytes+200 {
		t.Errorf("huge section not cut properly (%d bytes)", len(got))
	}
}

// fakeGitHub serves the release API and the changelog and counts the requests to each.
// The knobs are atomic because the test changes them while the server goroutine reads them.
type fakeGitHub struct {
	tag           string
	releaseStatus atomic.Int32
	noChangelog   atomic.Bool // answers 404
	onChangelog   atomic.Pointer[func()]
	releases      atomic.Int32
	changelogs    atomic.Int32
}

func newFakeGitHub(t *testing.T, tag string) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{tag: tag}
	f.releaseStatus.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/releases/latest":
			f.releases.Add(1)
			w.WriteHeader(int(f.releaseStatus.Load()))
			fmt.Fprintf(w, `{"tag_name":%q}`, f.tag)
		case r.URL.Path == "/"+f.tag+"/CHANGELOG.md" && !f.noChangelog.Load():
			f.changelogs.Add(1)
			if hook := f.onChangelog.Load(); hook != nil {
				(*hook)()
			}
			_, _ = w.Write([]byte(testChangelog))
		default:
			f.changelogs.Add(1)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	oldRelease, oldChangelog, oldDir := updateCheckURL, changelogURL, userCacheDir
	t.Cleanup(func() { updateCheckURL, changelogURL, userCacheDir = oldRelease, oldChangelog, oldDir })
	updateCheckURL = srv.URL + "/releases/latest"
	changelogURL = srv.URL + "/%s/CHANGELOG.md"
	dir := t.TempDir()
	userCacheDir = func() (string, error) { return dir, nil }
	t.Setenv("MCP_NO_UPDATE_CHECK", "")
	return f
}

func (f *fakeGitHub) counts() (int32, int32) { return f.releases.Load(), f.changelogs.Load() }

// check runs what check_for_updates runs.
func check(current string) (msg, changes string) {
	msg = Check(context.Background(), current, false, install.Env{})
	if msg != "" {
		changes = Changes(context.Background(), current)
	}
	return msg, changes
}

func TestCheckReturnsChangesAndReusesCache(t *testing.T) {
	f := newFakeGitHub(t, "v4.6.3")

	msg, changes := check("4.6.1")
	if !strings.Contains(msg, "4.6.1 → 4.6.3") {
		t.Fatalf("no update message: %q", msg)
	}
	if !strings.Contains(changes, "Fix three.") || !strings.Contains(changes, "Fix two.") || strings.Contains(changes, "Fix one.") {
		t.Fatalf("wrong changes:\n%s", changes)
	}
	if strings.Contains(msg, "Fix three.") {
		t.Error("the update message must not carry the changelog")
	}

	msg2, changes2 := check("4.6.1")
	if msg2 != msg || changes2 != changes {
		t.Error("cached result differs from the first one")
	}
	if r, c := f.counts(); r != 1 || c != 1 {
		t.Errorf("within CheckInterval: %d release and %d changelog requests, want 1 and 1", r, c)
	}

	// Another running version with a fresh cache needs its own changelog slice, not a new release check.
	if _, changes3 := check("4.6.2"); !strings.Contains(changes3, "Fix three.") || strings.Contains(changes3, "Fix two.") {
		t.Errorf("changes for 4.6.2:\n%s", changes3)
	}
	if r, c := f.counts(); r != 1 || c != 2 {
		t.Errorf("after a version change: %d release and %d changelog requests, want 1 and 2", r, c)
	}
}

func TestCheckCurrentIsLatest(t *testing.T) {
	f := newFakeGitHub(t, "v4.6.3")
	if msg, changes := check("4.6.3"); msg != "" || changes != "" {
		t.Fatalf("no update expected, got %q / %q", msg, changes)
	}
	if _, c := f.counts(); c != 0 {
		t.Errorf("changelog fetched without an update: %d requests", c)
	}
}

func TestCheckChangelogFailureKeepsUpdate(t *testing.T) {
	f := newFakeGitHub(t, "v4.6.3")
	f.noChangelog.Store(true)

	msg, changes := check("4.6.0")
	if !strings.Contains(msg, "4.6.0 → 4.6.3") || changes != "" {
		t.Fatalf("got %q / %q, want the update without changes", msg, changes)
	}
	if msg2, _ := check("4.6.0"); msg2 != msg {
		t.Error("cached update message lost")
	}
	if r, c := f.counts(); r != 1 || c != 1 {
		t.Errorf("a failed changelog fetch was retried within CheckInterval: %d release, %d changelog requests", r, c)
	}
}

func TestCheckFailureIsCached(t *testing.T) {
	f := newFakeGitHub(t, "v4.6.3")
	f.releaseStatus.Store(http.StatusInternalServerError)

	for range 3 {
		if msg, changes := check("4.6.0"); msg != "" || changes != "" {
			t.Fatalf("a failed check reported %q / %q", msg, changes)
		}
	}
	if r, _ := f.counts(); r != 1 {
		t.Errorf("failed check not honoured from the cache: %d requests, want 1", r)
	}

	// force still asks, and an expired entry is checked again.
	f.releaseStatus.Store(http.StatusOK)
	if msg := Check(context.Background(), "4.6.0", true, install.Env{}); msg == "" {
		t.Error("force did not bypass the cached failure")
	}
	writeCache(getCacheFile(), &cache{LastCheck: time.Now().Add(-CheckInterval - time.Minute)})
	if msg, _ := check("4.6.0"); msg == "" {
		t.Error("an expired failure was still honoured")
	}
	if r, _ := f.counts(); r != 3 {
		t.Errorf("%d release requests, want 3", r)
	}
}

func TestCheckFutureCacheIsStale(t *testing.T) {
	f := newFakeGitHub(t, "v4.6.3")
	writeCache(getCacheFile(), &cache{LastCheck: time.Now().Add(24 * time.Hour)})
	if msg, _ := check("4.6.0"); msg == "" {
		t.Error("a cache entry from the future was trusted")
	}
	if r, _ := f.counts(); r != 1 {
		t.Errorf("%d release requests, want 1", r)
	}
}

// A caller's cancellation says nothing about GitHub, so neither fetch caches it.
func TestCheckCancelledIsNotCached(t *testing.T) {
	f := newFakeGitHub(t, "v4.6.3")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	if msg := Check(cancelled, "4.6.0", false, install.Env{}); msg != "" {
		t.Fatalf("cancelled check reported %q", msg)
	}
	if c := readCache(getCacheFile()); c != nil {
		t.Fatalf("cancelled check was cached: %+v", *c)
	}

	if msg := Check(context.Background(), "4.6.0", false, install.Env{}); msg == "" {
		t.Fatal("no update after the cancelled check")
	}
	if changes := Changes(cancelled, "4.6.0"); changes != "" {
		t.Fatalf("cancelled changelog fetch returned %q", changes)
	}
	if c := readCache(getCacheFile()); c == nil || c.ChangesFrom != "" {
		t.Fatalf("cancelled changelog fetch was cached: %+v", c)
	}
	if changes := Changes(context.Background(), "4.6.0"); !strings.Contains(changes, "Fix three.") {
		t.Errorf("changes after the cancelled fetch:\n%s", changes)
	}
	if r, c := f.counts(); r != 1 || c != 1 {
		t.Errorf("%d release and %d changelog requests, want 1 and 1", r, c)
	}
}

// Notes fetched for one release must not overwrite a newer release stored meanwhile.
func TestChangesKeepConcurrentNewerRelease(t *testing.T) {
	f := newFakeGitHub(t, "v4.6.3")
	if msg := Check(context.Background(), "4.6.0", false, install.Env{}); msg == "" {
		t.Fatal("no update")
	}
	path := getCacheFile()
	hook := func() { writeCache(path, &cache{LastCheck: time.Now(), LatestVersion: "4.7.0"}) }
	f.onChangelog.Store(&hook)

	if changes := Changes(context.Background(), "4.6.0"); !strings.Contains(changes, "Fix three.") {
		t.Errorf("changes not returned:\n%s", changes)
	}
	if c := readCache(getCacheFile()); c == nil || c.LatestVersion != "4.7.0" || c.ChangesFrom != "" {
		t.Errorf("the newer release was overwritten: %+v", c)
	}
}
