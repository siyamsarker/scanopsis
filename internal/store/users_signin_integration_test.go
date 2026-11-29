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
		_, err := store.SetUserDisabled(ctx, pool, id, true, m)
		return err
	},
	"demote": func(ctx context.Context, pool *pgxpool.Pool, id int64, m store.SignInCheck) error {
		_, err := store.SetUserRole(ctx, pool, id, store.RoleViewer, m)
		return err
	},
	"delete": func(ctx context.Context, pool *pgxpool.Pool, id int64, m store.SignInCheck) error {
		_, err := store.DeleteUser(ctx, pool, id, m)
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
		if _, err := store.SetUserRole(ctx, pool, vic.ID, store.RoleViewer, m); err != nil {
			t.Fatalf("demote a disabled admin: %v", err)
		}
		if _, err := store.SetUserRole(ctx, pool, vic.ID, store.RoleAdmin, m); err != nil {
			t.Fatalf("promote: %v", err)
		}
		if _, err := store.SetUserDisabled(ctx, pool, vic.ID, false, m); err != nil {
			t.Fatalf("enable: %v", err)
		}
		if _, err := q.SetUserDisabled(ctx, store.SetUserDisabledParams{ID: vic.ID, Disabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.DeleteUser(ctx, pool, vic.ID, failing); err != nil {
		t.Fatalf("delete a disabled admin: %v", err)
	}
	if n := count(t, pool, "SELECT count(*) FROM users WHERE id = $1 AND role = 'admin' AND disabled_at IS NULL", root.ID); n != 1 {
		t.Fatal("root was touched")
	}
}
