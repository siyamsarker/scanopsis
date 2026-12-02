-- Copyright 2026 Siyam Sarker
-- SPDX-License-Identifier: Apache-2.0

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetLocalUserByUsername :one
SELECT * FROM users WHERE source = 'local' AND username = $1;

-- ListGitLabUsersByUsername matches the username in any letter case, as
-- GitLab and the GitLab sign-in do, so the command line finds every account
-- with that name, waiting or signed in, and asks which one is meant.
-- name: ListGitLabUsersByUsername :many
SELECT * FROM users WHERE source = 'gitlab' AND lower(username) = lower($1) ORDER BY id;

-- name: ListGitLabUsersByGitLabID :many
SELECT * FROM users WHERE source = 'gitlab' AND gitlab_user_id = $1 ORDER BY id;

-- CountAdmins counts the administrators, disabled ones included. A GitLab
-- administrator who has not signed in yet is not counted: the row may never
-- match anyone.
-- name: CountAdmins :one
SELECT count(*) FROM users
WHERE role = 'admin' AND (source = 'local' OR gitlab_user_id IS NOT NULL);

-- name: CreateLocalUser :one
INSERT INTO users (source, username, role, password_hash, name, email, must_change_password)
VALUES ('local', @username, @role, @password_hash, @name, @email, @must_change_password)
RETURNING *;

-- LockGitLabUsername takes a transaction lock on one username of one GitLab
-- instance, in any letter case. Every change that writes a GitLab row with
-- that username takes it first, so two first sign-ins with one username, or
-- a sign-in and an administrator adding that username, never interleave.
-- name: LockGitLabUsername :exec
SELECT pg_advisory_xact_lock(@lock_class::integer, hashtext(@gitlab_issuer::text || ' ' || lower(@username::text)));

-- name: CountGitLabUsername :one
SELECT count(*) FROM users
WHERE source = 'gitlab' AND gitlab_issuer = @gitlab_issuer AND lower(username) = lower(@username);

-- CreatePendingGitLabUser adds a GitLab user who has not signed in yet.
-- name: CreatePendingGitLabUser :one
INSERT INTO users (source, gitlab_issuer, username, role)
VALUES ('gitlab', @gitlab_issuer, @username, @role)
RETURNING *;

-- name: GetGitLabUserForUpdate :one
SELECT * FROM users
WHERE source = 'gitlab' AND gitlab_issuer = @gitlab_issuer AND gitlab_user_id = @gitlab_user_id
FOR UPDATE;

-- name: GetPendingGitLabUserForUpdate :one
SELECT * FROM users
WHERE source = 'gitlab' AND gitlab_issuer = @gitlab_issuer AND gitlab_user_id IS NULL
  AND lower(username) = @username
FOR UPDATE;

-- BindGitLabUser gives a waiting row its GitLab user, with the username,
-- name and e-mail from GitLab. The role stays. SignInGitLabUser never ties
-- a disabled row; the CASE only keeps the sign-in time consistent.
-- name: BindGitLabUser :one
UPDATE users
SET gitlab_user_id = @gitlab_user_id,
    username       = @username,
    name           = @name,
    email          = @email,
    last_login_at  = CASE WHEN disabled_at IS NULL THEN now() ELSE last_login_at END
WHERE id = @id AND source = 'gitlab' AND gitlab_user_id IS NULL
RETURNING *;

-- UpsertGitLabUser records a GitLab sign-in. A new user always gets the
-- viewer role; an existing user keeps their role and stays disabled if an
-- administrator disabled the account, in which case the sign-in time is not
-- updated (the caller refuses the sign-in).
-- A user is identified by the GitLab instance (issuer) and the user id there.
-- name: UpsertGitLabUser :one
INSERT INTO users (source, gitlab_issuer, gitlab_user_id, username, name, email, role, last_login_at)
VALUES ('gitlab', @gitlab_issuer, @gitlab_user_id, @username, @name, @email,
        'viewer', now())
ON CONFLICT (gitlab_issuer, gitlab_user_id) DO UPDATE
SET username      = EXCLUDED.username,
    name          = EXCLUDED.name,
    email         = EXCLUDED.email,
    last_login_at = CASE WHEN users.disabled_at IS NULL THEN now() ELSE users.last_login_at END
RETURNING *;

-- name: TouchLastLogin :exec
UPDATE users SET last_login_at = now() WHERE id = $1;

-- name: ListUsers :many
SELECT * FROM users
WHERE id > @after_id
ORDER BY id
LIMIT @max_rows;

-- LockSignInAdmins locks the enabled administrators and returns how each one
-- signs in. A change that disables, demotes or deletes a user, and a settings
-- change that turns a sign-in method off, run it first in their transaction
-- and check that an administrator who can sign in remains. A concurrent
-- change of the same rows waits, and the rows are checked again afterwards,
-- so two such changes cannot both remove the last one.
-- A GitLab administrator who has not signed in yet is left out: the row may
-- never match anyone.
-- name: LockSignInAdmins :many
SELECT id, source FROM users
WHERE role = 'admin' AND disabled_at IS NULL AND (source = 'local' OR gitlab_user_id IS NOT NULL)
FOR UPDATE;

-- SetUserDisabled disables (keeping the first time) or enables a user.
-- name: SetUserDisabled :one
UPDATE users
SET disabled_at = CASE WHEN @disabled::boolean THEN coalesce(disabled_at, now()) ELSE NULL END
WHERE id = @id
RETURNING *;

-- DeleteUser removes a user. Sessions and recovery codes go with it; audit
-- events keep the actor name they were recorded with.
-- name: DeleteUser :one
DELETE FROM users WHERE id = $1 RETURNING *;

-- name: SetUserRole :one
UPDATE users SET role = @role WHERE id = @id RETURNING *;

-- name: SetPassword :exec
UPDATE users SET password_hash = @password_hash, must_change_password = @must_change
WHERE id = @id AND source = 'local';

-- ResetPassword sets a temporary password on a local account, which must be
-- changed at the next sign-in, and clears the count of wrong codes.
-- name: ResetPassword :one
UPDATE users SET password_hash = @password_hash, must_change_password = true, mfa_failed_attempts = 0
WHERE id = @id AND source = 'local'
RETURNING *;

-- name: SetUserProfile :one
UPDATE users SET name = @name, email = @email
WHERE id = @id AND source = 'local'
RETURNING *;

-- name: SetPendingTOTP :exec
UPDATE users SET totp_secret_enc = @secret_enc, totp_enabled_at = NULL, totp_last_step = 0
WHERE id = @id;

-- name: EnableTOTP :exec
UPDATE users SET totp_enabled_at = now(), totp_last_step = @last_step
WHERE id = @id AND totp_secret_enc IS NOT NULL;

-- UseTOTPStep records an accepted TOTP time step. It updates nothing (and
-- returns no row) if the step is not newer than the last accepted one.
-- name: UseTOTPStep :one
UPDATE users SET totp_last_step = @step
WHERE id = @id AND totp_last_step < @step
RETURNING id;

-- name: ResetTOTP :exec
UPDATE users SET totp_secret_enc = NULL, totp_enabled_at = NULL, totp_last_step = 0,
    mfa_failed_attempts = 0
WHERE id = @id;

-- RecordMFAFailure counts one more wrong second-factor code in a single
-- statement and returns the new count.
-- name: RecordMFAFailure :one
UPDATE users SET mfa_failed_attempts = mfa_failed_attempts + 1
WHERE id = @id
RETURNING mfa_failed_attempts;

-- name: ResetMFAFailures :exec
UPDATE users SET mfa_failed_attempts = 0 WHERE id = @id;
