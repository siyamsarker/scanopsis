// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SignInMethods are the sign-in methods that work: Local while local
// sign-in is on, GitLab while GitLab sign-in is switched on and set up.
type SignInMethods struct{ Local, GitLab bool }

// SignInCheck returns the sign-in methods that work. guardLastAdmin calls it
// in its transaction, after locking the enabled administrators, and only when
// the changed user is one of them.
type SignInCheck func(ctx context.Context, q *Queries) (SignInMethods, error)

// Methods returns a SignInCheck that reports m.
func Methods(m SignInMethods) SignInCheck {
	return func(context.Context, *Queries) (SignInMethods, error) { return m, nil }
}

// canSignIn reports whether an administrator who signs in from source can
// sign in with the methods m.
func (m SignInMethods) canSignIn(source string) bool {
	return (m.Local && source == "local") || (m.GitLab && source == "gitlab")
}

// guardLastAdmin locks the enabled administrators. If id is one of them, it
// returns ErrLastAdmin when id is the only one, and ErrNoAdminCanSignIn when
// id can sign in with a method that is on and no other one can. A change of
// an administrator who cannot sign in anyway takes no way in away and is
// allowed. Callers run it first in the transaction that disables, demotes or
// deletes the user; enabling or promoting a user needs no check. Only users
// rows are locked here, so it cannot deadlock with a settings change, which
// locks the same rows first.
func guardLastAdmin(ctx context.Context, q *Queries, id int64, methods SignInCheck) error {
	admins, err := q.LockSignInAdmins(ctx)
	if err != nil {
		return err
	}
	var source string
	others := make([]string, 0, len(admins))
	for _, a := range admins {
		if a.ID == id {
			source = a.Source
		} else {
			others = append(others, a.Source)
		}
	}
	if source == "" {
		return nil // not an enabled administrator
	}
	if len(others) == 0 {
		return ErrLastAdmin
	}
	m, err := methods(ctx, q)
	if err != nil {
		return err
	}
	if !m.canSignIn(source) {
		return nil
	}
	for _, s := range others {
		if m.canSignIn(s) {
			return nil
		}
	}
	return ErrNoAdminCanSignIn
}

// SetUserDisabled disables or enables a user. Disabling refuses the last
// enabled administrator, and the last one who can sign in (see
// guardLastAdmin), and ends every session of the user, in the same
// transaction. Enabling is never refused. It returns ErrNotFound for an
// unknown user.
func SetUserDisabled(ctx context.Context, pool *pgxpool.Pool, id int64, disabled bool, methods SignInCheck) (User, error) {
	var out User
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := New(tx)
		if disabled {
			if err := guardLastAdmin(ctx, q, id, methods); err != nil {
				return err
			}
		}
		var err error
		out, err = q.SetUserDisabled(ctx, SetUserDisabledParams{ID: id, Disabled: disabled})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil || !disabled {
			return err
		}
		return q.DeleteUserSessions(ctx, id)
	})
	return out, err
}

// DeleteUser removes a user and returns the removed row. Sessions and
// recovery codes are removed with it. It refuses the last enabled
// administrator, and the last one who can sign in (see guardLastAdmin), and
// returns ErrNotFound for an unknown user.
func DeleteUser(ctx context.Context, pool *pgxpool.Pool, id int64, methods SignInCheck) (User, error) {
	var out User
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := New(tx)
		if err := guardLastAdmin(ctx, q, id, methods); err != nil {
			return err
		}
		var err error
		out, err = q.DeleteUser(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return out, err
}
