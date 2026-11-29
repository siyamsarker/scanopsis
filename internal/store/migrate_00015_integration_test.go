// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package store_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/siyamsarker/scanopsis/internal/audit"
	"github.com/siyamsarker/scanopsis/internal/secretbox"
	"github.com/siyamsarker/scanopsis/internal/settings"
	"github.com/siyamsarker/scanopsis/internal/store"
	"github.com/siyamsarker/scanopsis/internal/store/storetest"
)

const switchKey = "auth.gitlab_login_enabled"

// gitlabBox encrypts the stored GitLab secret as the server does.
func gitlabBox(t *testing.T) *secretbox.Box {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{9}, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return box
}

// gitlabRows are the settings rows of a GitLab sign-in set up in 0.4.x, by
// source ("ui" for the Settings page, "env" for a seed saved at start).
func gitlabRows(t *testing.T, source string) []string {
	t.Helper()
	sealed, err := gitlabBox(t).Seal([]byte("app-secret"), "setting:gitlab.client_secret")
	if err != nil {
		t.Fatal(err)
	}
	by := "local:root"
	if source == "env" {
		by = "system"
	}
	row := func(key, value string) string {
		return "INSERT INTO settings (key, value, source, updated_by) VALUES ('" + key + "', '" + value + "', '" + source + "', '" + by + "')"
	}
	return []string{
		row("gitlab.url", `"https://gitlab.example.com"`),
		row("gitlab.client_id", `"cid"`),
		"INSERT INTO settings (key, secret_enc, source, updated_by) VALUES ('gitlab.client_secret', '\\x" +
			hex.EncodeToString(sealed) + "', '" + source + "', '" + by + "')",
	}
}

type switchRow struct {
	value, source, updatedBy string
}

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// switchState returns the stored GitLab sign-in switch row, or nil, and the
// settings.changed audit events for it.
func switchState(t *testing.T, db rowQuerier) (*switchRow, []map[string]any) {
	t.Helper()
	return settingState(t, db, switchKey)
}

// settingState returns the stored row of a setting, or nil, and the
// settings.changed audit events that name it.
func settingState(t *testing.T, db rowQuerier, key string) (*switchRow, []map[string]any) {
	t.Helper()
	ctx := context.Background()
	var r switchRow
	var row *switchRow
	err := db.QueryRow(ctx, `SELECT value::text, source, updated_by FROM settings WHERE key = $1`, key).Scan(&r.value, &r.source, &r.updatedBy)
	switch err {
	case nil:
		row = &r
	case pgx.ErrNoRows:
	default:
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, `SELECT actor, detail FROM audit_log WHERE action = 'settings.changed' AND detail->'keys' ? $1 ORDER BY id`, key)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var events []map[string]any
	for rows.Next() {
		var actor string
		var detail []byte
		if err := rows.Scan(&actor, &detail); err != nil {
			t.Fatal(err)
		}
		var d map[string]any
		if err := json.Unmarshal(detail, &d); err != nil {
			t.Fatal(err)
		}
		d["actor"] = actor
		events = append(events, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return row, events
}

// wantSwitchEvent is the audit event the migration writes: the same detail
// as a save on the Settings page, by the actor of rows the server writes.
var wantSwitchEvent = map[string]any{
	"actor":   "system",
	"keys":    []any{switchKey},
	"changes": []any{map[string]any{"key": switchKey, "from": false, "to": true}},
	"reason":  "kept on at the upgrade: GitLab sign-in was already set up",
}

// at14 returns a database at schema 14, the schema of 0.4.x, and a goose
// provider for it.
func at14(t *testing.T) (*pgxpool.Pool, *goose.Provider) {
	t.Helper()
	return atVersion(t, 14)
}

// atVersion returns a database migrated down to version, and a goose
// provider for it.
func atVersion(t *testing.T, version int64) (*pgxpool.Pool, *goose.Provider) {
	t.Helper()
	pool := storetest.New(t)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(context.Background(), version); err != nil {
		t.Fatalf("down to %d: %v", version, err)
	}
	return pool, p
}

func execAll(t *testing.T, pool *pgxpool.Pool, stmts []string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// TestMigration00015KeepsGitLabSignInOn upgrades a 0.4.x database whose
// GitLab sign-in is set up, from the Settings page or from environment
// seeds: the switch is saved on, as a row the Settings page shows as saved
// there by system, the change is in the audit log with its reason, and
// GitLab sign-in works. Down removes the row again.
func TestMigration00015KeepsGitLabSignInOn(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"ui", "env"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			pool, p := at14(t)
			execAll(t, pool, gitlabRows(t, source))
			if _, err := p.Up(ctx); err != nil {
				t.Fatalf("up: %v", err)
			}
			row, events := switchState(t, pool)
			if row == nil || *row != (switchRow{"true", "ui", "system"}) {
				t.Fatalf("switch row = %+v", row)
			}
			if len(events) != 1 || !reflect.DeepEqual(events[0], wantSwitchEvent) {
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
			if snap := conf.Current(); !snap.GitLabEnabled() {
				t.Fatalf("GitLab sign-in is off after the upgrade: %+v", snap)
			}

			if _, err := p.DownTo(ctx, 14); err != nil {
				t.Fatalf("down: %v", err)
			}
			if row, _ := switchState(t, pool); row != nil {
				t.Errorf("down left the switch row %+v", row)
			}
		})
	}
}

// TestMigration00015LeavesOthersOff saves no switch, and records nothing,
// when GitLab sign-in was not fully set up, and never touches a switch row
// that already exists.
func TestMigration00015LeavesOthersOff(t *testing.T) {
	t.Parallel()
	full := func(t *testing.T) []string { return gitlabRows(t, "ui") }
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
		{"empty client id", func(t *testing.T) []string { return full(t)[:3] }, []string{
			`UPDATE settings SET value = '""' WHERE key = 'gitlab.client_id'`}, nil},
		{"empty url", func(t *testing.T) []string { return full(t)[:3] }, []string{
			`UPDATE settings SET value = '""' WHERE key = 'gitlab.url'`}, nil},
		{"switch saved off", full, []string{
			`INSERT INTO settings (key, value, source, updated_by) VALUES ('auth.gitlab_login_enabled', 'false', 'ui', 'local:root')`},
			&switchRow{"false", "ui", "local:root"}},
		{"switch seeded on", full, []string{
			`INSERT INTO settings (key, value, source, updated_by) VALUES ('auth.gitlab_login_enabled', 'true', 'env', 'system')`},
			&switchRow{"true", "env", "system"}},
		{"switch saved on", full, []string{
			`INSERT INTO settings (key, value, source, updated_by) VALUES ('auth.gitlab_login_enabled', 'true', 'ui', 'local:root')`},
			&switchRow{"true", "ui", "local:root"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			pool, p := at14(t)
			execAll(t, pool, append(tt.rows(t), tt.extra...))
			if _, err := p.Up(ctx); err != nil {
				t.Fatalf("up: %v", err)
			}
			row, events := switchState(t, pool)
			if !reflect.DeepEqual(row, tt.want) || len(events) != 0 {
				t.Fatalf("switch row = %+v, audit events %v; want %+v and none", row, events, tt.want)
			}
			// Down keeps a row the migration did not write.
			if _, err := p.DownTo(ctx, 14); err != nil {
				t.Fatalf("down: %v", err)
			}
			if row, _ := switchState(t, pool); !reflect.DeepEqual(row, tt.want) {
				t.Errorf("after down: switch row = %+v, want %+v", row, tt.want)
			}
		})
	}
}

// TestReplay00015 restores data of a 0.4.x backup the way a restore does:
// the schema is replayed to 14, the data loaded, and the newer migrations
// replayed in the same transaction. The switch is saved on there too.
func TestReplay00015(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := emptyDatabase(t, "replay_00015")
	rows := gitlabRows(t, "env")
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
	row, events := switchState(t, pool)
	if row == nil || *row != (switchRow{"true", "ui", "system"}) || len(events) != 1 || !reflect.DeepEqual(events[0], wantSwitchEvent) {
		t.Fatalf("switch row = %+v, audit events %v", row, events)
	}
	gooseAppliesNothing(t, pool)
}
