// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

// Package updates asks GitHub once a day whether a newer version of
// Scanopsis exists, so administrators can see it in the web interface.
//
// The check is one unauthenticated GET request to the GitHub API that lists
// the release branches; it sends nothing about the installation besides the
// request itself. It runs only while the updates.check_enabled setting is on.
package updates

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Repository is the GitHub repository whose release branches are checked.
const Repository = "siyamsarker/scanopsis"

// checkFailed is the error shown to administrators when a check fails.
const checkFailed = "Could not check for new versions."

// maxBody bounds the answer read from GitHub.
const maxBody = 1 << 20

// Status is what the last check found.
type Status struct {
	// Enabled reports whether the check is turned on.
	Enabled bool
	// Current is the running version without the leading v, such as 0.6.0,
	// or the build version as it is for a development build.
	Current string
	// Latest is the newest release, such as 0.7.0; empty before the first
	// check that succeeded.
	Latest string
	// Available reports whether Latest is newer than Current. It is never
	// true for a development build.
	Available bool
	// CheckedAt is when the last check that succeeded ran.
	CheckedAt *time.Time
	// Error is set while the last check failed.
	Error string
}

// NotesURL returns the upgrade notes from the running version to Latest,
// or "" when no update is available.
func (s Status) NotesURL() string {
	if !s.Available {
		return ""
	}
	return fmt.Sprintf("https://github.com/%s/blob/release/%s/docs/versions.md#from-%s",
		Repository, s.Latest, strings.ReplaceAll(s.Current, ".", ""))
}

// Command returns the command that upgrades to Latest, or "" when no update
// is available.
func (s Status) Command() string {
	if !s.Available {
		return ""
	}
	return "./scripts/upgrade.sh " + s.Latest
}

// Checker checks for new versions in the background; Status reports the
// result. It is safe for concurrent use.
type Checker struct {
	// BaseURL is the GitHub API, https://api.github.com by default.
	BaseURL string

	client  *http.Client
	current string
	running *version // nil for a development build
	enabled func() bool
	log     *slog.Logger

	tick    time.Duration // how often Run looks at the setting; the first check is after one tick
	every   time.Duration // time between checks
	timeout time.Duration // of one request

	mu        sync.Mutex
	latest    *release // nil before a check found one
	checkedAt time.Time
	failed    bool // the last check failed; ends a streak of failures when cleared
}

// New returns a checker for the build version current, such as v0.6.0.
// enabled is read before every check, so the setting applies without a
// restart.
func New(client *http.Client, current string, enabled func() bool, log *slog.Logger) *Checker {
	c := &Checker{
		BaseURL: "https://api.github.com",
		client:  client,
		current: strings.TrimPrefix(current, "v"),
		enabled: enabled,
		log:     log,
		tick:    time.Minute,
		every:   24 * time.Hour,
		timeout: 10 * time.Second,
	}
	if strings.HasPrefix(current, "v") {
		c.running = parseVersion(c.current)
	}
	return c
}

// Run checks a minute after it starts and then once a day until ctx ends.
// While the setting is off nothing is sent and the last result is
// forgotten; once it is turned on, a check follows within a minute.
func (c *Checker) Run(ctx context.Context) {
	t := time.NewTicker(c.tick)
	defer t.Stop()
	var last time.Time // of the last check; zero to check at the next tick
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !c.enabled() {
			last = time.Time{}
			c.forget()
			continue
		}
		if !last.IsZero() && time.Since(last) < c.every {
			continue
		}
		last = time.Now()
		c.check(ctx)
	}
}

// Status returns what the last check found. While the check is off it
// reports only that and the running version.
func (c *Checker) Status() Status {
	s := Status{Enabled: c.enabled(), Current: c.current}
	if !s.Enabled {
		return s
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.latest != nil {
		s.Latest = c.latest.name
		s.Available = c.running != nil && c.latest.v.compare(*c.running) > 0
	}
	if !c.checkedAt.IsZero() {
		at := c.checkedAt
		s.CheckedAt = &at
	}
	if c.failed {
		s.Error = checkFailed
	}
	return s
}

// check asks GitHub for the release branches once and records the result.
// The first failure of a streak is logged; the ones after it are not.
func (c *Checker) check(ctx context.Context) {
	latest, err := c.fetch(ctx)
	if ctx.Err() != nil {
		return // shutting down
	}
	// Turned off while the request ran: leave no trace of it.
	if !c.enabled() {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if !c.failed {
			c.log.WarnContext(ctx, "cannot check for new versions; trying again in a day", "error", err)
		}
		c.failed = true
		return
	}
	c.failed = false
	c.latest = latest
	c.checkedAt = time.Now().UTC()
}

// forget drops the last result and ends a streak of failures, so turning
// the check on again shows nothing older than the next check.
func (c *Checker) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.latest, c.checkedAt, c.failed = nil, time.Time{}, false
}

// release is a release branch.
type release struct {
	name string // as the branch is named, such as 0.6.0
	v    version
}

// fetch returns the newest release branch, or nil when there is none.
func (c *Checker) fetch(ctx context.Context) (*release, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	url := strings.TrimSuffix(c.BaseURL, "/") + "/repos/" + Repository + "/git/matching-refs/heads/release/"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var refs []struct {
		Ref string `json:"ref"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, errors.New("the answer from GitHub is too large")
	}
	if err := json.Unmarshal(body, &refs); err != nil {
		return nil, fmt.Errorf("read the answer from GitHub: %w", err)
	}
	var latest *release
	for _, r := range refs {
		name, ok := strings.CutPrefix(r.Ref, "refs/heads/release/")
		if !ok {
			continue
		}
		if v := parseVersion(name); v != nil && (latest == nil || v.compare(latest.v) > 0) {
			latest = &release{name: name, v: *v}
		}
	}
	return latest, nil
}

// version is a release number a.b.c.
type version [3]int

var versionPattern = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)$`)

// parseVersion parses a.b.c with digits only, or returns nil.
func parseVersion(s string) *version {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	var v version
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return nil // too large
		}
		v[i] = n
	}
	return &v
}

func (v version) compare(o version) int {
	for i := range v {
		if c := cmp.Compare(v[i], o[i]); c != 0 {
			return c
		}
	}
	return 0
}
