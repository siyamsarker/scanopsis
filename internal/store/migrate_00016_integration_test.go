// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package store_test

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/siyamsarker/scanopsis/internal/audit"
	"github.com/siyamsarker/scanopsis/internal/settings"
	"github.com/siyamsarker/scanopsis/internal/store"
)

const signupKey = "auth.gitlab_signup_enabled"

// wantSignupEvent is the audit event the migration writes, as for the
// GitLab sign-in switch.
var wantSignupEvent = map[string]any{
	"actor":   "system",
	"keys":    []any{signupKey},
	"changes": []any{map[string]any{"key": signupKey, "from": false, "to": true}},
	"reason":  "kept on at the upgrade: GitLab users could already sign up",
}

// TestMigration00016KeepsGitLabSignupOn upgrades a database whose GitLab
// sign-in is set up, from schema 14 (0.4.x) and from schema 15: GitLab users
// could sign up at their first sign-in there, so the sign-up switch is saved
// on, as saved on the Settings page by system, with the reason in the audit
// log. Down removes the row again.
func TestMigration00016KeepsGitLabSignupOn(t *testing.T) {
	t.Parallel()
	for _, from := range []int64{14, 15} {
		for _, source := range []string{"ui", "env"} {
			t.Run(fmt.Sprintf("from %d %s", from, source), func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				pool, p := atVersion(t, from)
				execAll(t, pool, gitlabRows(t, source))
				if _, err := p.Up(ctx); err != nil {
					t.Fatalf("up: %v", err)
				}
				row, events := settingState(t, pool, signupKey)
				if row == nil || *row != (switchRow{"true", "ui", "system"}) {
					t.Fatalf("switch row = %+v", row)
				}
				if len(events) != 1 || !reflect.DeepEqual(events[0], wantSignupEvent) {
					t.Fatalf("audit events = %v", events)
				}

				q := store.New(pool)
				tx := func(ctx context.Context, fn func(settings.Store) error) error {
					return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(q.WithTx(tx)) })
				}
				log := slog.New(slog.DiscardHandler)
				conf, err := settings.New(ctx, q, tx, gitlabBox(t), nil, audit.New(q, log), log)
				if err != nil {
					t.Fatal(err)
				}
				if !conf.Current().GitLabSignupEnabled {
					t.Fatal("GitLab sign-up is off after the upgrade")
				}

				if _, err := p.DownTo(ctx, 15); err != nil {
					t.Fatalf("down: %v", err)
				}
				if row, _ := settingState(t, pool, signupKey); row != nil {
					t.Errorf("down left the switch row %+v", row)
				}
			})
		}
	}
}

// TestMigration00016LeavesOthersOff saves no switch, and records nothing,
// when GitLab sign-in was not fully set up, and never touches a switch row
// that already exists.
func TestMigration00016LeavesOthersOff(t *testing.T) {
	t.Parallel()
	full := func(t *testing.T) []string { return gitlabRows(t, "ui") }
	saved := func(value, source, by string) []string {
		return []string{"INSERT INTO settings (key, value, source, updated_by) VALUES ('" + signupKey + "', '" + value + "', '" + source + "', '" + by + "')"}
	}
	tests := []struct {
		name  string
		rows  func(*testing.T) []string
		extra []string
		want  *switchRow
	}{
		{"nothing set", func(*testing.T) []string { return nil }, nil, nil},
		{"no secret", func(t *testing.T) []string { return full(t)[:2] }, nil, nil},
		{"no client id", func(t *testing.T) []string { r := full(t); return []string{r[0], r[2]} }, nil, nil},
		{"no url", func(t *testing.T) []string { return full(t)[1:] }, nil, nil},
		{"empty client id", full, []string{`UPDATE settings SET value = '""' WHERE key = 'gitlab.client_id'`}, nil},
		{"empty url", full, []string{`UPDATE settings SET value = '""' WHERE key = 'gitlab.url'`}, nil},
		{"switch saved off", full, saved("false", "ui", "local:root"), &switchRow{"false", "ui", "local:root"}},
		{"switch seeded on", full, saved("true", "env", "system"), &switchRow{"true", "env", "system"}},
		{"switch saved on", full, saved("true", "ui", "local:root"), &switchRow{"true", "ui", "local:root"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			pool, p := atVersion(t, 15)
			execAll(t, pool, append(tt.rows(t), tt.extra...))
			if _, err := p.Up(ctx); err != nil {
				t.Fatalf("up: %v", err)
			}
			row, events := settingState(t, pool, signupKey)
			if !reflect.DeepEqual(row, tt.want) || len(events) != 0 {
				t.Fatalf("switch row = %+v, audit events %v; want %+v and none", row, events, tt.want)
			}
			// Down keeps a row the migration did not write.
			if _, err := p.DownTo(ctx, 15); err != nil {
				t.Fatalf("down: %v", err)
			}
			if row, _ := settingState(t, pool, signupKey); !reflect.DeepEqual(row, tt.want) {
				t.Errorf("after down: switch row = %+v, want %+v", row, tt.want)
			}
		})
	}
}

// TestReplay00016 restores data of a 0.4.x backup the way a restore does:
// the newer migrations replayed on its data save both switches on.
func TestReplay00016(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := emptyDatabase(t, "replay_00016")
	rows := gitlabRows(t, "ui")
	replay(t, pool, func(tx pgx.Tx) error {
		if err := store.ReplayMigrations(ctx, tx, 0, 14); err != nil {
			return err
		}
		for _, s := range rows {
			if _, err := tx.Exec(ctx, s); err != nil {
				return err
			}
		}
		if err := store.ReplayMigrations(ctx, tx, 14, store.LatestVersion()); err != nil {
			return err
		}
		return store.RecordGooseVersions(ctx, tx, store.LatestVersion())
	})
	row, events := settingState(t, pool, signupKey)
	if row == nil || *row != (switchRow{"true", "ui", "system"}) || len(events) != 1 || !reflect.DeepEqual(events[0], wantSignupEvent) {
		t.Fatalf("switch row = %+v, audit events %v", row, events)
	}
	if row, _ := switchState(t, pool); row == nil || row.value != "true" {
		t.Fatalf("sign-in switch row = %+v", row)
	}
	gooseAppliesNothing(t, pool)
}
