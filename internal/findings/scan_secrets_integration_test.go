// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package findings

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/siyamsarker/scanopsis/internal/store/storetest"
)

func TestScanSecrets(t *testing.T) {
	pool := storetest.New(t)
	svc := newService(t, pool, "web", "demo/web", false)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	repo := newScan(t, pool, svc, "secret-fs", ".", "main", at)
	addSecrets(t, pool, repo,
		secret{"aws-key", "config/prod.env", "HIGH", "AWS access key", 4, 4, false},
		secret{"github-pat", ".env", "CRITICAL", "GitHub PAT", 3, 5, true})
	image := newScan(t, pool, svc, "image", "web:1", "main", at)
	mux := newMux(pool, "")

	var got struct {
		Items []secretFindingJSON `json:"items"`
	}
	getJSON(t, mux, fmt.Sprintf("/api/v1/scans/%d/secrets", repo), &got)
	if len(got.Items) != 2 {
		t.Fatalf("items = %+v, want 2", got.Items)
	}
	// Severity first, then id: the critical (suppressed) finding leads.
	if a, b := got.Items[0], got.Items[1]; a.RuleID != "github-pat" || !a.Suppressed ||
		b.RuleID != "aws-key" || b.Suppressed || a.ScanID != repo || b.ScanID != repo {
		t.Errorf("items = %+v", got.Items)
	}

	// Matched text is never stored, so no field can carry it; the column
	// list of the table is the guard, and the body must hold none of it.
	var cols string
	if err := pool.QueryRow(context.Background(),
		`SELECT string_agg(column_name, ',') FROM information_schema.columns WHERE table_name = 'secret_findings'`).Scan(&cols); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"match", "secret", "value", "raw"} {
		if strings.Contains(cols, c) {
			t.Errorf("secret_findings has a column like %q: %s", c, cols)
		}
	}
	_, body := get(t, mux, fmt.Sprintf("/api/v1/scans/%d/secrets", repo))
	for _, banned := range []string{`"match"`, `"secret"`, `"value"`, `"raw"`} {
		if strings.Contains(string(body), banned) {
			t.Errorf("body has %s: %s", banned, body)
		}
	}

	_, body = get(t, mux, fmt.Sprintf("/api/v1/scans/%d/secrets", image))
	if strings.TrimSpace(string(body)) != `{"items":[]}` {
		t.Errorf("scan without secrets = %s, want {\"items\":[]}", body)
	}

	wantError(t, mux, "/api/v1/scans/999999/secrets", 404, "not_found")
	wantError(t, mux, "/api/v1/scans/abc/secrets", 404, "not_found")
}
