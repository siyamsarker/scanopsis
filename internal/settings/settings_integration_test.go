// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package settings

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siyamsarker/scanopsis/internal/auth"
	"github.com/siyamsarker/scanopsis/internal/secretbox"
	"github.com/siyamsarker/scanopsis/internal/store"
	"github.com/siyamsarker/scanopsis/internal/store/storetest"
)

// roleChange is a change of the role only.
func roleChange(role string) store.UserChange { return store.UserChange{Role: &role} }

func TestIntegrationSettingsLifecycle(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	q := store.New(pool)
	tx := func(ctx context.Context, fn func(Store) error) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(q.WithTx(tx)) })
	}
	box, err := secretbox.New(bytes.Repeat([]byte{7}, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	rec := &fakeAudit{}
	seeds := map[string]any{
		"gitlab.url": "https://gitlab.example.com", "gitlab.client_id": "cid", "gitlab.client_secret": "pg-secret",
		"auth.gitlab_login_enabled": true, "session.idle_timeout": 30 * time.Minute,
	}
	svc, err := New(ctx, q, tx, box, seeds, rec, discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := svc.Current(); !got.GitLabEnabled() || got.SessionIdleTimeout != 30*time.Minute || got.GitLabClientSecret != "pg-secret" {
		t.Fatalf("Current = %+v", got)
	}
	rows, err := q.ListSettings(ctx)
	if err != nil || len(rows) != 5 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	for _, r := range rows {
		if r.Key == "gitlab.client_secret" && (r.Value != nil || bytes.Contains(r.SecretEnc, []byte("pg-secret"))) {
			t.Errorf("secret stored in the clear: %+v", r)
		}
	}

	patch := func(body string) int {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPatch, "/", strings.NewReader(body))
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{Source: "local", Username: "root"}))
		rr := httptest.NewRecorder()
		svc.UpdateHandler().ServeHTTP(rr, req)
		return rr.Code
	}
	// Turning local sign-in off needs an administrator who signs in with GitLab.
	admin, err := q.UpsertGitLabUser(ctx, store.UpsertGitLabUserParams{
		GitlabIssuer: pgtype.Text{String: "https://gitlab.example.com", Valid: true},
		GitlabUserID: pgtype.Int8{Int64: 5, Valid: true}, Username: "ada", Name: "Ada", Email: "ada@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.SetUserRole(ctx, store.SetUserRoleParams{ID: admin.ID, Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if code := patch(`{"auth.local_login_enabled":false,"session.idle_timeout":"1h","gitlab.client_secret":"rotated"}`); code != 200 {
		t.Fatalf("patch status %d", code)
	}
	if code := patch(`{"session.idle_timeout":"1m","session.absolute_timeout":"2h"}`); code != 400 {
		t.Fatalf("invalid patch status %d", code)
	}

	// A restart sees the stored values, not the (changed) environment.
	seeds["session.idle_timeout"] = 2 * time.Hour
	again, err := New(ctx, q, tx, box, seeds, rec, discard)
	if err != nil {
		t.Fatal(err)
	}
	got := again.Current()
	if got.LocalLoginEnabled || got.SessionIdleTimeout != time.Hour || got.GitLabClientSecret != "rotated" {
		t.Errorf("after restart = %+v", got)
	}

	// Reset deletes the row and falls back to the env value.
	if code := patch(`{"session.idle_timeout":null}`); code != 200 {
		t.Fatalf("reset status %d", code)
	}
	rows, _ = q.ListSettings(ctx)
	for _, r := range rows {
		if r.Key == "session.idle_timeout" {
			t.Errorf("row still present: %+v", r)
		}
	}
	if svc.Current().SessionIdleTimeout != 30*time.Minute {
		t.Errorf("idle = %v", svc.Current().SessionIdleTimeout)
	}
	if len(rec.events) != 2 || rec.events[0].actor != "local:root" {
		t.Errorf("events = %+v", rec.events)
	}

	// A wrong key is reported, not a crash.
	other, _ := secretbox.New(bytes.Repeat([]byte{8}, secretbox.KeySize))
	if _, err := New(ctx, q, tx, other, nil, rec, discard); err == nil || !strings.Contains(err.Error(), "SCANOPSIS_SECRET_KEY changed or is wrong") {
		t.Errorf("wrong key err = %v", err)
	}
}

func TestIntegrationRetentionDaysSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	q := store.New(pool)
	tx := func(ctx context.Context, fn func(Store) error) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(q.WithTx(tx)) })
	}
	box, err := secretbox.New(bytes.Repeat([]byte{7}, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(ctx, q, tx, box, map[string]any{"retention.days": 30}, &fakeAudit{}, discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := svc.Current().RetentionDays; got != 30 {
		t.Fatalf("seeded RetentionDays = %d", got)
	}
	if fields, err := svc.update(ctx, map[string]any{"retention.days": float64(365)}, "local:root"); err != nil || len(fields) != 0 {
		t.Fatalf("update: %v, %v", fields, err)
	}
	rows, err := q.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Key == "retention.days" && string(r.Value) != "365" {
			t.Errorf("stored value = %s, want the JSON number 365", r.Value)
		}
	}
	again, err := New(ctx, q, tx, box, map[string]any{"retention.days": 30}, &fakeAudit{}, discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Current().RetentionDays; got != 365 {
		t.Errorf("after restart RetentionDays = %d, want 365", got)
	}
}

// countingStore counts LockSignInAdmins calls on a real store.
type countingStore struct {
	Store
	locks *int
}

func (c countingStore) LockSignInAdmins(ctx context.Context) ([]store.LockSignInAdminsRow, error) {
	*c.locks++
	return c.Store.LockSignInAdmins(ctx)
}

// guardEnv is a settings service on a fresh database with GitLab sign-in
// configured and switched on on the Settings page.
type guardEnv struct {
	pool  *pgxpool.Pool
	q     *store.Queries
	svc   *Service
	locks int
}

func newGuardEnv(t *testing.T) *guardEnv {
	t.Helper()
	ctx := context.Background()
	pool := storetest.New(t)
	e := &guardEnv{pool: pool, q: store.New(pool)}
	tx := func(ctx context.Context, fn func(Store) error) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return fn(countingStore{Store: e.q.WithTx(tx), locks: &e.locks})
		})
	}
	box, err := secretbox.New(bytes.Repeat([]byte{7}, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	if e.svc, err = New(ctx, e.q, tx, box, nil, &fakeAudit{}, discard); err != nil {
		t.Fatal(err)
	}
	e.mustSave(t, map[string]any{
		"gitlab.url": "https://gitlab.example.com", "gitlab.client_id": "cid", "gitlab.client_secret": "s",
		"auth.gitlab_login_enabled": true,
	})
	e.locks = 0
	return e
}

func (e *guardEnv) mustSave(t *testing.T, patch map[string]any) {
	t.Helper()
	if fields, err := e.svc.update(context.Background(), patch, "local:root"); err != nil || len(fields) != 0 {
		t.Fatalf("update %v: %v, %v", patch, fields, err)
	}
}

func (e *guardEnv) localAdmin(t *testing.T, name string) store.User {
	t.Helper()
	u, err := e.q.CreateLocalUser(context.Background(), store.CreateLocalUserParams{
		Username: name, Role: store.RoleAdmin, PasswordHash: pgtype.Text{String: "x", Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (e *guardEnv) gitlabAdmin(t *testing.T, name string, id int64) store.User {
	t.Helper()
	ctx := context.Background()
	u, err := e.q.UpsertGitLabUser(ctx, store.UpsertGitLabUserParams{
		GitlabIssuer: pgtype.Text{String: "https://gitlab.example.com", Valid: true},
		GitlabUserID: pgtype.Int8{Int64: id, Valid: true}, Username: name, Name: name, Email: name + "@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if u, err = e.q.SetUserRole(ctx, store.SetUserRoleParams{ID: u.ID, Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	return u
}

// refused checks that the patch is refused with message on key and that
// nothing was saved.
func (e *guardEnv) refused(t *testing.T, patch map[string]any, key, message string) {
	t.Helper()
	ctx := context.Background()
	before, err := e.q.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snap := e.svc.Current()
	fields, err := e.svc.update(ctx, patch, "local:root")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{key: message}; !reflect.DeepEqual(fields, want) {
		t.Fatalf("fields = %v, want %v", fields, want)
	}
	after, err := e.q.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(e.svc.Current(), snap) {
		t.Fatalf("a refused change was saved:\nbefore %+v\nafter  %+v", before, after)
	}
}

const (
	needLocalAdmin  = "No administrator could sign in afterwards. Make a local account an administrator first."
	needGitLabAdmin = "No administrator could sign in afterwards. Make a GitLab user an administrator first."
)

func TestIntegrationGuardGitLabSwitch(t *testing.T) {
	e := newGuardEnv(t)
	e.gitlabAdmin(t, "ada", 5)
	off := map[string]any{"auth.gitlab_login_enabled": false}
	e.refused(t, off, "auth.gitlab_login_enabled", needLocalAdmin)
	if e.locks != 1 {
		t.Errorf("LockSignInAdmins calls = %d, want 1", e.locks)
	}

	// A disabled local administrator does not count.
	root := e.localAdmin(t, "root")
	if _, err := e.q.SetUserDisabled(context.Background(), store.SetUserDisabledParams{ID: root.ID, Disabled: true}); err != nil {
		t.Fatal(err)
	}
	e.refused(t, off, "auth.gitlab_login_enabled", needLocalAdmin)

	// An enabled local administrator can still sign in: saved.
	e.localAdmin(t, "grace")
	e.mustSave(t, off)
	if e.svc.Current().GitLabEnabled() {
		t.Error("GitLab sign-in still enabled")
	}
}

func TestIntegrationGuardLocalSwitch(t *testing.T) {
	e := newGuardEnv(t)
	e.localAdmin(t, "root")
	off := map[string]any{"auth.local_login_enabled": false}
	e.refused(t, off, "auth.local_login_enabled", needGitLabAdmin)

	// A GitLab administrator who has not signed in yet may never match
	// anyone: they do not count.
	if _, err := store.CreatePendingGitLabUser(context.Background(), e.pool, "https://gitlab.example.com", "bob", store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	e.refused(t, off, "auth.local_login_enabled", needGitLabAdmin)

	e.gitlabAdmin(t, "ada", 5)
	e.mustSave(t, off)
	if e.svc.Current().LocalLoginEnabled {
		t.Error("local sign-in still enabled")
	}
}

func TestIntegrationGuardGitLabCredentials(t *testing.T) {
	e := newGuardEnv(t)
	e.gitlabAdmin(t, "ada", 5)
	// Clearing the Application ID (and the secret it needs) turns GitLab
	// sign-in off; the URL stays for CI job tokens.
	clear := map[string]any{"gitlab.client_id": "", "gitlab.client_secret": nil}
	e.refused(t, clear, "gitlab.client_id", needLocalAdmin)

	e.localAdmin(t, "root")
	e.mustSave(t, clear)
	if snap := e.svc.Current(); snap.GitLabEnabled() || snap.GitLabURL == "" {
		t.Errorf("after clearing = %+v", snap)
	}
}

func TestIntegrationGuardNotQueriedWhenNothingTurnsOff(t *testing.T) {
	e := newGuardEnv(t)
	e.mustSave(t, map[string]any{"session.idle_timeout": "1h", "auth.local_login_enabled": true, "auth.gitlab_login_enabled": true})
	e.mustSave(t, map[string]any{"gitlab.allowed_groups": []any{"platform"}})
	if e.locks != 0 {
		t.Errorf("LockSignInAdmins calls = %d, want none", e.locks)
	}
}

// TestIntegrationGuardWaitsForConcurrentDemotion demotes the only local
// administrator in a transaction that holds the administrator rows, as the
// Users page does, while GitLab sign-in is being switched off. The save waits
// for that transaction, then sees the demotion and is refused.
func TestIntegrationGuardWaitsForConcurrentDemotion(t *testing.T) {
	ctx := context.Background()
	e := newGuardEnv(t)
	root := e.localAdmin(t, "root")
	e.gitlabAdmin(t, "ada", 5)

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	held := store.New(tx)
	if _, err := held.LockSignInAdmins(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := held.SetUserRole(ctx, store.SetUserRoleParams{ID: root.ID, Role: store.RoleViewer}); err != nil {
		t.Fatal(err)
	}

	type result struct {
		fields map[string]string
		err    error
	}
	done := make(chan result, 1)
	go func() {
		fields, err := e.svc.update(ctx, map[string]any{"auth.gitlab_login_enabled": false}, "local:root")
		done <- result{fields, err}
	}()

	// The save waits on the row lock.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%LockSignInAdmins%'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		select {
		case r := <-done:
			t.Fatalf("the save did not wait for the demotion: %v, %v", r.fields, r.err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the save never waited on the administrator rows")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	if want := map[string]string{"auth.gitlab_login_enabled": needLocalAdmin}; !reflect.DeepEqual(r.fields, want) {
		t.Fatalf("fields = %v, want %v", r.fields, want)
	}
	if !e.svc.Current().GitLabEnabled() {
		t.Error("GitLab sign-in was switched off")
	}
}

// TestIntegrationSettingsAndUserChangesRace runs a settings save that turns
// GitLab sign-in off against a demotion of the only local administrator,
// both allowed on their own: at most one of them may succeed, or nobody
// could sign in as an administrator. The demotion goes through the server's
// way (the sign-in methods held from the settings service) and through the
// command line's way (the methods read from the settings rows in its own
// transaction).
func TestIntegrationSettingsAndUserChangesRace(t *testing.T) {
	ctx := context.Background()
	e := newGuardEnv(t)
	root := e.localAdmin(t, "root")
	e.gitlabAdmin(t, "ada", 5)
	fromRows := func(ctx context.Context, q *store.Queries) (store.SignInMethods, error) {
		rows, err := q.ListSettings(ctx)
		if err != nil {
			return store.SignInMethods{}, err
		}
		return SignInFromRows(rows, nil)
	}
	for round := range 20 {
		start := make(chan struct{})
		var wg sync.WaitGroup
		var saveFields map[string]string
		var saveErr, demoteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			saveFields, saveErr = e.svc.update(ctx, map[string]any{"auth.gitlab_login_enabled": false}, "local:root")
		}()
		go func() {
			defer wg.Done()
			<-start
			if round%2 == 0 {
				demoteErr = e.svc.HoldSignIn(func(m store.SignInMethods) error {
					_, err := store.UpdateUser(ctx, e.pool, root.ID, roleChange(store.RoleViewer), store.Methods(m))
					return err
				})
			} else {
				_, demoteErr = store.UpdateUser(ctx, e.pool, root.ID, roleChange(store.RoleViewer), fromRows)
			}
		}()
		close(start)
		wg.Wait()
		if saveErr != nil || (demoteErr != nil && !errors.Is(demoteErr, store.ErrNoAdminCanSignIn)) {
			t.Fatalf("round %d: save %v, demote %v", round, saveErr, demoteErr)
		}
		saved, demoted := len(saveFields) == 0, demoteErr == nil
		if saved == demoted {
			t.Fatalf("round %d: saved %v (%v), demoted %v (%v); want exactly one", round, saved, saveFields, demoted, demoteErr)
		}
		// Put both back.
		if saved {
			e.mustSave(t, map[string]any{"auth.gitlab_login_enabled": true})
		}
		if demoted {
			if _, err := e.q.SetUserRole(ctx, store.SetUserRoleParams{ID: root.ID, Role: store.RoleAdmin}); err != nil {
				t.Fatal(err)
			}
		}
	}
}
