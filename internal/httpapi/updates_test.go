// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package httpapi

import (
	"reflect"
	"testing"
	"time"

	"github.com/siyamsarker/scanopsis/internal/updates"
)

func TestUpdates(t *testing.T) {
	checked := time.Date(2026, 12, 1, 4, 5, 6, 0, time.UTC)
	status := updates.Status{Enabled: true, Current: "0.5.0", Latest: "0.6.0", Available: true, CheckedAt: &checked}
	e := newEnv(t, func(d *Deps) { d.Updates = func() updates.Status { return status } })

	assertError(t, e.do("GET", "/api/v1/updates", "", ""), 401, "unauthenticated")
	assertError(t, e.do("GET", "/api/v1/updates", "viewer", ""), 403, "forbidden")

	rec := e.do("GET", "/api/v1/updates", "admin", "")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
	}
	want := map[string]any{
		"enabled": true, "current": "0.5.0", "latest": "0.6.0", "available": true,
		"checked_at": "2026-12-01T04:05:06Z", "error": "",
		"notes_url": "https://github.com/siyamsarker/scanopsis/blob/release/0.6.0/docs/versions.md#from-050",
		"command":   "./scripts/upgrade.sh 0.6.0",
	}
	if got := decode[map[string]any](t, rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %v, want %v", got, want)
	}

	// Nothing newer, or a failed first check: no links, no time.
	status = updates.Status{Enabled: true, Current: "0.6.0-3-gabc1234", Error: "Could not check for new versions."}
	want = map[string]any{
		"enabled": true, "current": "0.6.0-3-gabc1234", "latest": "", "available": false,
		"checked_at": nil, "error": "Could not check for new versions.", "notes_url": "", "command": "",
	}
	if got := decode[map[string]any](t, e.do("GET", "/api/v1/updates", "admin", "")); !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %v, want %v", got, want)
	}
}

func TestUpdatesNotEnabled(t *testing.T) {
	assertError(t, newEnv(t, nil).do("GET", "/api/v1/updates", "admin", ""), 404, "not_enabled")
}
