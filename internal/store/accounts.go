// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrUsernameTaken is returned when an account with the username
	// already exists: a local account with exactly that name, or a GitLab
	// user of the same GitLab instance with that name in any letter case.
	ErrUsernameTaken = errors.New("an account with this username already exists")
	// ErrNotAdded is returned for the first sign-in of a GitLab user whom
	// no administrator added while GitLab sign-up is off.
	ErrNotAdded = errors.New("the GitLab user was not added by an administrator")
)

// gitlabUsernameLock is the first key of the transaction lock on a GitLab
// username (LockGitLabUsername). The two-key advisory locks do not share
// their keys with the one-key locks of retention, SonarQube and goose.
const gitlabUsernameLock = 0x55534552 // "USER"

// Pending reports whether u is a GitLab user an administrator added who has
// not signed in yet: the row has no GitLab user ID.
func (u User) Pending() bool { return u.Source == "gitlab" && !u.GitlabUserID.Valid }

func uniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// CreateLocalUser creates a local account. It returns ErrUsernameTaken when
// a local account has the username.
func CreateLocalUser(ctx context.Context, db DBTX, arg CreateLocalUserParams) (User, error) {
	u, err := New(db).CreateLocalUser(ctx, arg)
	if uniqueViolation(err) {
		return User{}, ErrUsernameTaken
	}
	return u, err
}

func lockUsername(ctx context.Context, q *Queries, issuer, username string) error {
	return q.LockGitLabUsername(ctx, LockGitLabUsernameParams{LockClass: gitlabUsernameLock, GitlabIssuer: issuer, Username: username})
}

// CreatePendingGitLabUser adds a GitLab user of the GitLab instance issuer
// by username, before the user has signed in. The first sign-in of the
// GitLab user with that username ties the row to them (SignInGitLabUser).
// It returns ErrUsernameTaken when the instance has a user with the
// username, waiting or signed in, in any letter case.
func CreatePendingGitLabUser(ctx context.Context, pool *pgxpool.Pool, issuer, username, role string) (User, error) {
	var out User
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := New(tx)
		if err := lockUsername(ctx, q, issuer, username); err != nil {
			return err
		}
		iss := pgtype.Text{String: issuer, Valid: true}
		n, err := q.CountGitLabUsername(ctx, CountGitLabUsernameParams{GitlabIssuer: iss, Username: username})
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrUsernameTaken
		}
		out, err = q.CreatePendingGitLabUser(ctx, CreatePendingGitLabUserParams{GitlabIssuer: iss, Username: username, Role: role})
		if uniqueViolation(err) {
			return ErrUsernameTaken
		}
		return err
	})
	return out, err
}

// GitLabSignIn is a verified GitLab identity at sign-in.
type GitLabSignIn struct {
	// Issuer is the GitLab instance, UserID the user's ID there.
	Issuer string
	UserID int64
	// Username, Name and Email are as GitLab reports them now.
	Username, Name, Email string
	// WaitingName is the username to match against the rows an administrator
	// added: ASCII, already in lower case. Empty means that no waiting row
	// may match, as for a username outside GitLab's own rule.
	WaitingName string
	// SignUp gives a GitLab user whom no administrator added a viewer
	// account; without it such a user is refused with ErrNotAdded.
	SignUp bool
}

// GitLabSignInResult is the account a GitLab sign-in uses.
type GitLabSignInResult struct {
	User User
	// Bound: the sign-in tied a row an administrator added to the user.
	Bound bool
	// Created: sign-up created the account.
	Created bool
	// Replaced is a waiting row with the user's new username that was
	// removed, because the user already has an account.
	Replaced *User
}

// SignInGitLabUser finds or creates the account of a GitLab user who signed
// in, in one transaction under the lock on the username:
//
//  1. The row of the GitLab user ID is updated with the username, name and
//     e-mail from GitLab. A waiting row with the new username, which an
//     administrator added for the name the user now has, is removed.
//  2. Otherwise a waiting row with the name WaitingName is
//     tied to the GitLab user and keeps its role. A disabled waiting row is
//     returned as it is and keeps waiting, so the sign-in is refused and
//     the row is not given to anyone while an administrator holds it.
//  3. Otherwise, with sign-up, a viewer account is created; without it,
//     ErrNotAdded is returned and nothing changes.
//
// A disabled account stays disabled and gets no sign-in time; the caller
// refuses the sign-in. Sign-up never creates an account for the username
// of a waiting row, disabled or not.
func SignInGitLabUser(ctx context.Context, pool *pgxpool.Pool, in GitLabSignIn) (GitLabSignInResult, error) {
	var out GitLabSignInResult
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		out = GitLabSignInResult{}
		q := New(tx)
		if err := lockUsername(ctx, q, in.Issuer, in.Username); err != nil {
			return err
		}
		iss := pgtype.Text{String: in.Issuer, Valid: true}
		id := pgtype.Int8{Int64: in.UserID, Valid: true}
		_, err := q.GetGitLabUserForUpdate(ctx, GetGitLabUserForUpdateParams{GitlabIssuer: iss, GitlabUserID: id})
		known := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var pending User
		waiting := false
		if in.WaitingName != "" {
			pending, err = q.GetPendingGitLabUserForUpdate(ctx, GetPendingGitLabUserForUpdateParams{GitlabIssuer: iss, Username: in.WaitingName})
			waiting = err == nil
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		switch {
		case known:
			if waiting {
				if _, err := q.DeleteUser(ctx, pending.ID); err != nil {
					return err
				}
				out.Replaced = &pending
			}
		case waiting && pending.DisabledAt.Valid:
			// A disabled entry keeps waiting: the caller refuses the
			// sign-in as disabled, and nothing is written.
			out.User = pending
			return nil
		case waiting:
			out.User, err = q.BindGitLabUser(ctx, BindGitLabUserParams{
				ID: pending.ID, GitlabUserID: id, Username: in.Username, Name: in.Name, Email: in.Email,
			})
			out.Bound = err == nil
			return err
		case !in.SignUp:
			return ErrNotAdded
		default:
			out.Created = true
		}
		out.User, err = q.UpsertGitLabUser(ctx, UpsertGitLabUserParams{
			GitlabIssuer: iss, GitlabUserID: id, Username: in.Username, Name: in.Name, Email: in.Email,
		})
		return err
	})
	return out, err
}

// ResetPassword gives a local account a temporary password hash, which must
// be changed at the next sign-in, clears the count of wrong two-factor
// codes and ends every session of the account, in one transaction. It
// returns ErrNotFound when id is not a local account.
func ResetPassword(ctx context.Context, pool *pgxpool.Pool, id int64, hash string) (User, error) {
	var out User
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := New(tx)
		var err error
		out, err = q.ResetPassword(ctx, ResetPasswordParams{ID: id, PasswordHash: pgtype.Text{String: hash, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, id)
	})
	return out, err
}

// SetUserProfile sets the name and e-mail of a local account. GitLab
// provides those of a GitLab user. It returns ErrNotFound when id is not a
// local account.
func SetUserProfile(ctx context.Context, db DBTX, id int64, name, email string) (User, error) {
	u, err := New(db).SetUserProfile(ctx, SetUserProfileParams{ID: id, Name: name, Email: email})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}
