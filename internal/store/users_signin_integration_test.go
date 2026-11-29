// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siyamsarker/scanopsis/internal/store"
	"github.com/siyamsarker/scanopsis/internal/store/storetest"
)

var (
	bothOn     = store.Methods(store.SignInMethods{Local: true, GitLab: true})
	localOnly  = store.Methods(store.SignInMethods{Local: true})
	gitlabOnly = store.Methods(store.SignInMethods{GitLab: true})
)

// rootAndAda is a database with the local administrator root and the GitLab
// administrator ada.
func rootAndAda(t *testing.T) (*pgxpool.Pool, store.User, store.User) {
	t.Helper()
	pool := storetest.New(t)
	q := store.New(pool)
	root := mustLocal(t, q, "root", store.RoleAdmin)
	ada := upsert(t, q, 5, "ada")
	if _, err := q.SetUserRole(context.Background(), store.SetUserRoleParams{ID: ada.ID, Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	return pool, root, ada
}

type userChange func(ctx context.Context, pool *pgxpool.Pool, id int64, m store.SignInCheck) error

var userChanges = map[string]userChange{
	"disable": func(ctx context.Context, pool *pgxpool.Pool, id int64, m store.SignInCheck) error {
		_, err := store.SetUserDisabled(ctx, pool, id, true, m, nil)
		return err
	},
	"demote": func(ctx context.Context, pool *pgxpool.Pool, id int64, m store.SignInCheck) error {
		_, err := store.UpdateUser(ctx, pool, id, roleChange(store.RoleViewer), m)
		return err
	},
	"delete": func(ctx context.Context, pool *pgxpool.Pool, id int64, m store.SignInCheck) error {
		_, err := store.DeleteUser(ctx, pool, id, m, nil)
		return err
	},
}

// TestUserChangesKeepAnAdministratorWhoCanSignIn refuses to disable, demote
// or delete the last enabled administrator who can sign in with a method
// that is on, even when another administrator remains.
func TestUserChangesKeepAnAdministratorWhoCanSignIn(t *testing.T) {
	t.Parallel()
	for name, change := range userChanges {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			pool, root, ada := rootAndAda(t)
			// GitLab sign-in off: root is the only administrator who can sign in.
			if err := change(ctx, pool, root.ID, localOnly); !errors.Is(err, store.ErrNoAdminCanSignIn) {
				t.Fatalf("root with GitLab off: %v", err)
			}
			// Local sign-in off and GitLab on: ada is.
			if err := change(ctx, pool, ada.ID, gitlabOnly); !errors.Is(err, store.ErrNoAdminCanSignIn) {
				t.Fatalf("ada with local off: %v", err)
			}
			if n := count(t, pool, "SELECT count(*) FROM users WHERE role = 'admin' AND disabled_at IS NULL"); n != 2 {
				t.Fatalf("a refused change was applied: %d enabled admins", n)
			}
			// ada cannot sign in while GitLab sign-in is off, so changing
			// her takes no way in away.
			if err := change(ctx, pool, ada.ID, localOnly); err != nil {
				t.Fatalf("ada with GitLab off: %v", err)
			}
		})
		t.Run(name+" with both methods on", func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			pool, root, ada := rootAndAda(t)
			if err := change(ctx, pool, root.ID, bothOn); err != nil {
				t.Fatalf("root with GitLab on: %v", err)
			}
			// ada is now the last enabled administrator: the existing message.
			if err := change(ctx, pool, ada.ID, bothOn); !errors.Is(err, store.ErrLastAdmin) {
				t.Fatalf("the last administrator: %v", err)
			}
		})
	}
}

// TestEnablingAndPromotingAreNeverRefused: the changes that give access back
// are not checked, whatever the sign-in methods, and neither is a change of
// a user who is not an enabled administrator.
func TestEnablingAndPromotingAreNeverRefused(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	ctx := context.Background()
	q := store.New(pool)
	root := mustLocal(t, q, "root", store.RoleAdmin)
	vic := mustLocal(t, q, "vic", store.RoleAdmin)
	if _, err := q.SetUserDisabled(ctx, store.SetUserDisabledParams{ID: vic.ID, Disabled: true}); err != nil {
		t.Fatal(err)
	}
	failing := func(context.Context, *store.Queries) (store.SignInMethods, error) {
		return store.SignInMethods{}, errors.New("must not be asked")
	}
	for _, m := range []store.SignInCheck{store.Methods(store.SignInMethods{}), failing} {
		if _, err := store.UpdateUser(ctx, pool, vic.ID, roleChange(store.RoleViewer), m); err != nil {
			t.Fatalf("demote a disabled admin: %v", err)
		}
		if _, err := store.UpdateUser(ctx, pool, vic.ID, roleChange(store.RoleAdmin), m); err != nil {
			t.Fatalf("promote: %v", err)
		}
		if _, err := store.SetUserDisabled(ctx, pool, vic.ID, false, m, nil); err != nil {
			t.Fatalf("enable: %v", err)
		}
		if _, err := q.SetUserDisabled(ctx, store.SetUserDisabledParams{ID: vic.ID, Disabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.DeleteUser(ctx, pool, vic.ID, failing, nil); err != nil {
		t.Fatalf("delete a disabled admin: %v", err)
	}
	if n := count(t, pool, "SELECT count(*) FROM users WHERE id = $1 AND role = 'admin' AND disabled_at IS NULL", root.ID); n != 1 {
		t.Fatal("root was touched")
	}
}

// TestForcedChanges: a forced disable or delete skips both administrator
// checks, says which one it bypassed, and warns before the change is
// written; a change no check refuses is not marked.
func TestForcedChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	forced := map[string]func(pool *pgxpool.Pool, id int64, m store.SignInCheck, f *store.Forced) error{
		"disable": func(pool *pgxpool.Pool, id int64, m store.SignInCheck, f *store.Forced) error {
			_, err := store.SetUserDisabled(ctx, pool, id, true, m, f)
			return err
		},
		"delete": func(pool *pgxpool.Pool, id int64, m store.SignInCheck, f *store.Forced) error {
			_, err := store.DeleteUser(ctx, pool, id, m, f)
			return err
		},
	}
	for name, change := range forced {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool, root, ada := rootAndAda(t)
			addSessionAndCodes(t, pool, root.ID)
			var warned []error
			f := &store.Forced{Warn: func(err error) {
				// The warning comes before the change is committed.
				if n := count(t, pool, "SELECT count(*) FROM users WHERE id = $1 AND disabled_at IS NULL", root.ID); n != 1 {
					t.Error("warned after the change was committed")
				}
				warned = append(warned, err)
			}}
			// root is the last administrator who can sign in.
			if err := change(pool, root.ID, localOnly, f); err != nil {
				t.Fatalf("forced: %v", err)
			}
			if !errors.Is(f.Bypassed, store.ErrNoAdminCanSignIn) || len(warned) != 1 || !errors.Is(warned[0], store.ErrNoAdminCanSignIn) {
				t.Fatalf("bypassed %v, warned %v", f.Bypassed, warned)
			}
			// A forced change ends the sessions as any other does, and a
			// delete removes the recovery codes too.
			if n := count(t, pool, "SELECT count(*) FROM sessions WHERE user_id = $1", root.ID); n != 0 {
				t.Errorf("%d sessions left", n)
			}
			if n := count(t, pool, "SELECT count(*) FROM recovery_codes WHERE user_id = $1", root.ID); name == "delete" && n != 0 {
				t.Errorf("%d recovery codes left", n)
			}
			// ada is now the last enabled administrator at all.
			f2 := &store.Forced{}
			if err := change(pool, ada.ID, bothOn, f2); err != nil || !errors.Is(f2.Bypassed, store.ErrLastAdmin) {
				t.Fatalf("forced last admin: %v, bypassed %v", err, f2.Bypassed)
			}
			if n := count(t, pool, "SELECT count(*) FROM users WHERE role = 'admin' AND disabled_at IS NULL"); n != 0 {
				t.Fatalf("%d enabled admins left, want none", n)
			}
		})
	}
	// When forced, sign-in methods that cannot be read only decide whether
	// to warn: the change goes ahead, marked as bypassing the check. Without
	// force the error stops the change as before.
	t.Run("methods unreadable", func(t *testing.T) {
		t.Parallel()
		pool, root, _ := rootAndAda(t)
		bad := errors.New("SCANOPSIS_GITLAB_LOGIN_ENABLED must be true or false")
		unreadable := func(context.Context, *store.Queries) (store.SignInMethods, error) {
			return store.SignInMethods{}, bad
		}
		if _, err := store.SetUserDisabled(ctx, pool, root.ID, true, unreadable, nil); !errors.Is(err, bad) || errors.Is(err, store.ErrSignInUnknown) {
			t.Fatalf("not forced: %v", err)
		}
		var warned []error
		f := &store.Forced{Warn: func(err error) { warned = append(warned, err) }}
		if _, err := store.SetUserDisabled(ctx, pool, root.ID, true, unreadable, f); err != nil {
			t.Fatalf("forced: %v", err)
		}
		if !errors.Is(f.Bypassed, store.ErrSignInUnknown) || !errors.Is(f.Bypassed, bad) || len(warned) != 1 {
			t.Fatalf("bypassed %v, warned %v", f.Bypassed, warned)
		}
		if n := count(t, pool, "SELECT count(*) FROM users WHERE id = $1 AND disabled_at IS NOT NULL", root.ID); n != 1 {
			t.Fatal("root was not disabled")
		}
	})
	t.Run("nothing to bypass", func(t *testing.T) {
		t.Parallel()
		pool, _, ada := rootAndAda(t)
		f := &store.Forced{Warn: func(err error) { t.Errorf("warned: %v", err) }}
		if _, err := store.SetUserDisabled(ctx, pool, ada.ID, true, bothOn, f); err != nil || f.Bypassed != nil {
			t.Fatalf("err %v, bypassed %v", err, f.Bypassed)
		}
	})
}

// addSessionAndCodes gives a user a session and a recovery code.
func addSessionAndCodes(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	ctx := context.Background()
	hash := make([]byte, 32)
	hash[0] = byte(id)
	if _, err := pool.Exec(ctx, `INSERT INTO sessions (id_hash, user_id, expires_at) VALUES ($1, $2, now() + interval '1 hour')`, hash, id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO recovery_codes (user_id, code_hash, version) VALUES ($1, $2, 2)`, id, hash); err != nil {
		t.Fatal(err)
	}
}
