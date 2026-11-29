// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"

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

// Forced, passed to a disable or delete, makes the change even when an
// administrator check refuses it: for the command line, to lock out a
// compromised administrator at once.
type Forced struct {
	// Bypassed is set to the error a check would have returned
	// (ErrLastAdmin or ErrNoAdminCanSignIn), or to an ErrSignInUnknown that
	// wraps the error of reading the sign-in methods, and stays nil when no
	// check refused the change.
	Bypassed error
	// Warn, when set, is called with that error before the change is
	// committed, in the same transaction.
	Warn func(error)
}

// methodsError is an error of a SignInCheck: a forced change goes ahead
// without knowing the methods, any other change stops with the error.
type methodsError struct{ err error }

func (e methodsError) Error() string { return e.err.Error() }
func (e methodsError) Unwrap() error { return e.err }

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
// locks the same rows first. With force, a refusal, or sign-in methods
// that cannot be read, is recorded in it and warned about instead of
// returned.
func guardLastAdmin(ctx context.Context, q *Queries, id int64, methods SignInCheck, force *Forced) error {
	err := checkLastAdmin(ctx, q, id, methods)
	var unread methodsError
	if errors.As(err, &unread) {
		if force == nil {
			return unread.err
		}
		// Forced, both answers lead to the change: the methods would only
		// decide whether to warn.
		err = fmt.Errorf("%w: %w", ErrSignInUnknown, unread.err)
	}
	refused := errors.Is(err, ErrLastAdmin) || errors.Is(err, ErrNoAdminCanSignIn) || errors.Is(err, ErrSignInUnknown)
	if force == nil || !refused {
		return err
	}
	force.Bypassed = err
	if force.Warn != nil {
		force.Warn(err)
	}
	return nil
}

func checkLastAdmin(ctx context.Context, q *Queries, id int64, methods SignInCheck) error {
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
		return methodsError{err}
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
// transaction. Enabling is never refused. force, when not nil, skips the
// checks (see Forced). It returns ErrNotFound for an unknown user.
func SetUserDisabled(ctx context.Context, pool *pgxpool.Pool, id int64, disabled bool, methods SignInCheck, force *Forced) (User, error) {
	var out User
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := New(tx)
		if disabled {
			if err := guardLastAdmin(ctx, q, id, methods, force); err != nil {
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
// administrator, and the last one who can sign in (see guardLastAdmin),
// unless force is not nil (see Forced), and returns ErrNotFound for an
// unknown user.
func DeleteUser(ctx context.Context, pool *pgxpool.Pool, id int64, methods SignInCheck, force *Forced) (User, error) {
	var out User
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := New(tx)
		if err := guardLastAdmin(ctx, q, id, methods, force); err != nil {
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

// Profile is the name and e-mail address of a local account.
type Profile struct{ Name, Email string }

// UserChange is a change of a user's role, access and profile; nil parts
// stay as they are.
type UserChange struct {
	Role     *string
	Disabled *bool
	// Profile applies to local accounts only.
	Profile *Profile
}

// UpdateUser applies a change in one transaction, so it is saved whole or
// not at all. Demoting or disabling an administrator runs the checks of
// guardLastAdmin first; disabling ends every session of the user. A
// profile for a user who is not a local account, like an unknown user,
// gives ErrNotFound.
func UpdateUser(ctx context.Context, pool *pgxpool.Pool, id int64, c UserChange, methods SignInCheck) (User, error) {
	var out User
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := New(tx)
		if (c.Role != nil && *c.Role != RoleAdmin) || (c.Disabled != nil && *c.Disabled) {
			if err := guardLastAdmin(ctx, q, id, methods, nil); err != nil {
				return err
			}
		}
		var err error
		if out, err = q.GetUser(ctx, id); err != nil {
			return err
		}
		if c.Role != nil {
			if out, err = q.SetUserRole(ctx, SetUserRoleParams{ID: id, Role: *c.Role}); err != nil {
				return err
			}
		}
		if c.Disabled != nil {
			if out, err = q.SetUserDisabled(ctx, SetUserDisabledParams{ID: id, Disabled: *c.Disabled}); err != nil {
				return err
			}
			if *c.Disabled {
				if err := q.DeleteUserSessions(ctx, id); err != nil {
					return err
				}
			}
		}
		if c.Profile != nil {
			out, err = q.SetUserProfile(ctx, SetUserProfileParams{ID: id, Name: c.Profile.Name, Email: c.Profile.Email})
		}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return out, err
}
