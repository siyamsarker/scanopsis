// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package updates

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// refsJSON is what GitHub answers for the release branches, with branches
// that are not releases mixed in.
const refsJSON = `[
	{"ref": "refs/heads/release/0.5.0", "object": {"sha": "a", "type": "commit"}},
	{"ref": "refs/heads/release/0.10.0", "object": {"sha": "b", "type": "commit"}},
	{"ref": "refs/heads/release/0.6.0", "object": {"sha": "c", "type": "commit"}},
	{"ref": "refs/heads/release/1.0.0-rc1", "object": {"sha": "d", "type": "commit"}},
	{"ref": "refs/heads/release/2.0", "object": {"sha": "e", "type": "commit"}},
	{"ref": "refs/heads/release/v3.0.0", "object": {"sha": "f", "type": "commit"}},
	{"ref": "refs/heads/release/4.0.x", "object": {"sha": "g", "type": "commit"}},
	{"ref": "refs/heads/main", "object": {"sha": "h", "type": "commit"}}
]`

// github is a fake GitHub API that counts requests.
type github struct {
	srv      *httptest.Server
	requests atomic.Int32
	mu       sync.Mutex
	answer   func(w http.ResponseWriter, r *http.Request)
	last     *http.Request
}

func newGitHub(t *testing.T, body string) *github {
	t.Helper()
	g := &github{}
	g.set(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.requests.Add(1)
		g.mu.Lock()
		g.last = r
		answer := g.answer
		g.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *github) set(answer func(w http.ResponseWriter, r *http.Request)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answer = answer
}

func (g *github) lastRequest() *http.Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.last
}

func newChecker(g *github, current string, enabled func() bool, logs *bytes.Buffer) *Checker {
	var log *slog.Logger
	if logs != nil {
		log = slog.New(slog.NewTextHandler(logs, nil))
	} else {
		log = slog.New(slog.DiscardHandler)
	}
	c := New(g.srv.Client(), current, enabled, log)
	c.BaseURL = g.srv.URL
	return c
}

func on() bool { return true }

func TestNewDefaults(t *testing.T) {
	c := New(http.DefaultClient, "v0.6.0", on, slog.New(slog.DiscardHandler))
	if c.BaseURL != "https://api.github.com" || c.timeout != 10*time.Second || c.tick != time.Minute || c.every != 24*time.Hour {
		t.Fatalf("checker = %+v", c)
	}
	if s := c.Status(); !s.Enabled || s.Current != "0.6.0" || s.Latest != "" || s.Available || s.CheckedAt != nil || s.Error != "" {
		t.Fatalf("status before a check = %+v", s)
	}
}

func TestCheckFindsNewerRelease(t *testing.T) {
	g := newGitHub(t, refsJSON)
	c := newChecker(g, "v0.6.0", on, nil)
	before := time.Now()
	c.check(context.Background())

	r := g.lastRequest()
	if r.Method != http.MethodGet || r.URL.Path != "/repos/siyamsarker/scanopsis/git/matching-refs/heads/release/" ||
		r.Header.Get("Accept") != "application/vnd.github+json" || r.Header.Get("Authorization") != "" {
		t.Fatalf("request = %s %s, headers %v", r.Method, r.URL.Path, r.Header)
	}
	s := c.Status()
	if !s.Enabled || s.Current != "0.6.0" || s.Latest != "0.10.0" || !s.Available || s.Error != "" {
		t.Fatalf("status = %+v", s)
	}
	if s.CheckedAt == nil || s.CheckedAt.Before(before) || s.CheckedAt.Location() != time.UTC {
		t.Fatalf("checked at = %v", s.CheckedAt)
	}
}

func TestCheckSameVersion(t *testing.T) {
	g := newGitHub(t, `[{"ref":"refs/heads/release/0.5.0"},{"ref":"refs/heads/release/0.6.0"}]`)
	c := newChecker(g, "v0.6.0", on, nil)
	c.check(context.Background())
	if s := c.Status(); s.Latest != "0.6.0" || s.Available || s.Error != "" || s.CheckedAt == nil {
		t.Fatalf("status = %+v", s)
	}
	// A server newer than every release branch has nothing to update to.
	c = newChecker(g, "v0.7.0", on, nil)
	c.check(context.Background())
	if s := c.Status(); s.Latest != "0.6.0" || s.Available {
		t.Fatalf("newer server: %+v", s)
	}
}

func TestCheckDevelopmentBuild(t *testing.T) {
	g := newGitHub(t, refsJSON)
	for version, current := range map[string]string{
		"v0.5.0-12-gabc1234": "0.5.0-12-gabc1234", "dev": "dev", "0.5.0": "0.5.0", "v0.5": "0.5",
	} {
		c := newChecker(g, version, on, nil)
		c.check(context.Background())
		if s := c.Status(); s.Current != current || s.Latest != "0.10.0" || s.Available || s.Error != "" {
			t.Errorf("%s: status = %+v", version, s)
		}
	}
}

func TestCheckWithoutReleases(t *testing.T) {
	g := newGitHub(t, `[]`)
	c := newChecker(g, "v0.6.0", on, nil)
	c.check(context.Background())
	if s := c.Status(); s.Latest != "" || s.Available || s.Error != "" || s.CheckedAt == nil {
		t.Fatalf("status = %+v", s)
	}
}

func TestCheckerFailures(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, r *http.Request){
		"403": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
		},
		"500": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "oops", http.StatusInternalServerError)
		},
		"invalid JSON": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"ref":`))
		},
		"timeout": func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		},
	}
	for name, fail := range cases {
		t.Run(name, func(t *testing.T) {
			g := newGitHub(t, refsJSON)
			var logs bytes.Buffer
			c := newChecker(g, "v0.6.0", on, &logs)
			c.timeout = 100 * time.Millisecond
			c.check(context.Background())
			good := c.Status()

			g.set(fail)
			for range 3 {
				c.check(context.Background())
			}
			s := c.Status()
			if s.Error != "Could not check for new versions." {
				t.Fatalf("error = %q", s.Error)
			}
			// What the last good check found stays.
			if s.Latest != "0.10.0" || !s.Available || s.CheckedAt == nil || !s.CheckedAt.Equal(*good.CheckedAt) {
				t.Fatalf("status after failures = %+v", s)
			}
			if n := strings.Count(logs.String(), "\n"); n != 1 || !strings.Contains(logs.String(), "level=WARN") {
				t.Fatalf("logs after one streak (%d lines):\n%s", n, logs.String())
			}

			// A good check ends the streak; the next failure is logged again.
			g.set(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(refsJSON)) })
			c.check(context.Background())
			if s := c.Status(); s.Error != "" || s.CheckedAt.Equal(*good.CheckedAt) {
				t.Fatalf("status after recovery = %+v", s)
			}
			g.set(fail)
			c.check(context.Background())
			c.check(context.Background())
			if n := strings.Count(logs.String(), "\n"); n != 2 {
				t.Fatalf("logs after two streaks (%d lines):\n%s", n, logs.String())
			}
		})
	}
}

func TestCheckFailsWithoutEarlierResult(t *testing.T) {
	g := newGitHub(t, refsJSON)
	g.set(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusBadGateway) })
	c := newChecker(g, "v0.6.0", on, nil)
	c.check(context.Background())
	if s := c.Status(); s.Error != "Could not check for new versions." || s.Latest != "" || s.Available || s.CheckedAt != nil {
		t.Fatalf("status = %+v", s)
	}
}

// waitFor polls cond until it holds or a few seconds pass.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// run starts c.Run and returns a function that stops it and waits for it
// to return.
func run(t *testing.T, c *Checker) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.Run(ctx)
		close(done)
	}()
	stop = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("Run did not return after the context ended")
		}
	}
	t.Cleanup(stop)
	return stop
}

func TestRunDisabledMakesNoRequest(t *testing.T) {
	g := newGitHub(t, refsJSON)
	var enabled atomic.Bool
	c := newChecker(g, "v0.5.0", enabled.Load, nil)
	c.tick = time.Millisecond
	run(t, c)
	time.Sleep(100 * time.Millisecond)
	if n := g.requests.Load(); n != 0 {
		t.Fatalf("%d requests while the check is off", n)
	}
	if s := c.Status(); s.Enabled || s.Current != "0.5.0" || s.Latest != "" || s.Available || s.CheckedAt != nil || s.Error != "" {
		t.Fatalf("status while off = %+v", s)
	}

	// Turned on, the check runs at the next tick, and then once a day.
	enabled.Store(true)
	waitFor(t, "the first check", func() bool { return c.Status().CheckedAt != nil })
	time.Sleep(50 * time.Millisecond)
	if n := g.requests.Load(); n != 1 {
		t.Fatalf("%d requests, want 1 a day", n)
	}
	if s := c.Status(); !s.Enabled || !s.Available || s.Latest != "0.10.0" {
		t.Fatalf("status = %+v", s)
	}

	// Turned off, the result is not shown; turned on again, the check
	// runs again at the next tick instead of a day later.
	enabled.Store(false)
	waitFor(t, "the status to follow the setting", func() bool { return !c.Status().Enabled })
	if s := c.Status(); s.Latest != "" || s.Available || s.CheckedAt != nil {
		t.Fatalf("status while off = %+v", s)
	}
	time.Sleep(100 * time.Millisecond) // many ticks: Run sees the setting off
	enabled.Store(true)
	waitFor(t, "a second check", func() bool { return g.requests.Load() == 2 })
}

func TestRunWaitsForFirstTick(t *testing.T) {
	g := newGitHub(t, refsJSON)
	c := newChecker(g, "v0.5.0", on, nil)
	c.tick = time.Hour
	stop := run(t, c)
	time.Sleep(50 * time.Millisecond)
	stop()
	if n := g.requests.Load(); n != 0 {
		t.Fatalf("%d requests before the first tick", n)
	}
}

func TestRunRepeatsDaily(t *testing.T) {
	g := newGitHub(t, refsJSON)
	c := newChecker(g, "v0.5.0", on, nil)
	c.tick = time.Millisecond
	c.every = 20 * time.Millisecond
	run(t, c)
	waitFor(t, "repeated checks", func() bool { return g.requests.Load() >= 3 })
}

func TestStatusLinks(t *testing.T) {
	s := Status{Enabled: true, Current: "0.5.0", Latest: "0.6.0", Available: true}
	if got := s.NotesURL(); got != "https://github.com/siyamsarker/scanopsis/blob/release/0.6.0/docs/versions.md#from-050" {
		t.Errorf("notes URL = %q", got)
	}
	if got := s.Command(); got != "./scripts/upgrade.sh 0.6.0" {
		t.Errorf("command = %q", got)
	}
	s.Current, s.Latest = "0.10.12", "1.0.0"
	if got := s.NotesURL(); got != "https://github.com/siyamsarker/scanopsis/blob/release/1.0.0/docs/versions.md#from-01012" {
		t.Errorf("notes URL = %q", got)
	}
	s.Available = false
	if s.NotesURL() != "" || s.Command() != "" {
		t.Errorf("links without an update: %q, %q", s.NotesURL(), s.Command())
	}
}

// blockNext makes the fake answer the next requests only once release is
// closed, then with answer.
func (g *github) blockNext(t *testing.T, answer func(w http.ResponseWriter, r *http.Request)) (release func()) {
	t.Helper()
	ch := make(chan struct{})
	var once sync.Once
	release = func() { once.Do(func() { close(ch) }) }
	t.Cleanup(release)
	g.set(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-ch:
			answer(w, r)
		case <-r.Context().Done():
		}
	})
	return release
}

// cleared reports whether the checker holds no result and no failure.
func (c *Checker) cleared() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest == nil && c.checkedAt.IsZero() && !c.failed
}

func TestCheckTurnedOffWhileInFlight(t *testing.T) {
	for name, answer := range map[string]func(w http.ResponseWriter, r *http.Request){
		"success": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(refsJSON)) },
		"failure": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "oops", http.StatusInternalServerError) },
	} {
		t.Run(name, func(t *testing.T) {
			g := newGitHub(t, refsJSON)
			release := g.blockNext(t, answer)
			var enabled atomic.Bool
			enabled.Store(true)
			var logs bytes.Buffer
			c := newChecker(g, "v0.5.0", enabled.Load, &logs)
			done := make(chan struct{})
			go func() {
				c.check(context.Background())
				close(done)
			}()
			waitFor(t, "the request", func() bool { return g.requests.Load() == 1 })
			enabled.Store(false)
			release()
			<-done

			enabled.Store(true)
			if s := c.Status(); s.Latest != "" || s.Available || s.CheckedAt != nil || s.Error != "" {
				t.Fatalf("status = %+v, want no trace of the check", s)
			}
			if logs.Len() != 0 {
				t.Fatalf("logs:\n%s", logs.String())
			}
		})
	}
}

func TestRunForgetsResultWhenTurnedOff(t *testing.T) {
	g := newGitHub(t, refsJSON)
	var enabled atomic.Bool
	enabled.Store(true)
	c := newChecker(g, "v0.5.0", enabled.Load, nil)
	c.tick = time.Millisecond
	run(t, c)
	waitFor(t, "the first check", func() bool { return c.Status().CheckedAt != nil })

	release := g.blockNext(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(refsJSON)) })
	enabled.Store(false)
	waitFor(t, "the result to be forgotten", c.cleared)
	enabled.Store(true)
	// Until the new check answers, nothing old is shown.
	if s := c.Status(); s.Latest != "" || s.Available || s.CheckedAt != nil || s.Error != "" {
		t.Fatalf("status before the new check = %+v", s)
	}
	waitFor(t, "the new check", func() bool { return g.requests.Load() == 2 })
	if s := c.Status(); s.CheckedAt != nil {
		t.Fatalf("status while the new check runs = %+v", s)
	}
	release()
	waitFor(t, "the new result", func() bool { return c.Status().Latest == "0.10.0" })
}

func TestRunForgetsFailureWhenTurnedOff(t *testing.T) {
	g := newGitHub(t, refsJSON)
	fail := func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "oops", http.StatusInternalServerError) }
	g.set(fail)
	var enabled atomic.Bool
	enabled.Store(true)
	var logs syncBuffer
	c := New(g.srv.Client(), "v0.5.0", enabled.Load, slog.New(slog.NewTextHandler(&logs, nil)))
	c.BaseURL = g.srv.URL
	c.tick = time.Millisecond
	run(t, c)
	waitFor(t, "the failed check", func() bool { return c.Status().Error != "" })

	release := g.blockNext(t, fail)
	enabled.Store(false)
	waitFor(t, "the failure to be forgotten", c.cleared)
	enabled.Store(true)
	if s := c.Status(); s.Error != "" {
		t.Fatalf("old error shown: %+v", s)
	}
	release()
	waitFor(t, "the new failure", func() bool { return c.Status().Error != "" })
	// The streak started again, so the new failure is logged too.
	waitFor(t, "a second log line", func() bool { return strings.Count(logs.String(), "\n") == 2 })
}

// syncBuffer is a bytes.Buffer safe for the logger and the test at once.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
