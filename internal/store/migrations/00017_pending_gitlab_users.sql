-- Copyright 2026 Siyam Sarker
-- SPDX-License-Identifier: Apache-2.0

-- An administrator can add a GitLab user by username before the user has
-- signed in. Such a row waits without a GitLab user ID; the first sign-in of
-- a GitLab user of the same GitLab instance with that username, in any
-- letter case, gives it the ID, and from then on the row belongs to that
-- GitLab user. A local row still never has a GitLab user ID, and a GitLab
-- row still needs its instance (users_gitlab_issuer_check). One row per
-- GitLab user stays (users_gitlab_identity_key, which lets rows without an
-- ID through), and at most one row may wait per instance and username.
-- That a waiting row never shares its username with a row that has an ID
-- is kept by the code that writes GitLab rows, under one lock per username.

-- +goose Up
ALTER TABLE users DROP CONSTRAINT users_check;
ALTER TABLE users ADD CONSTRAINT users_gitlab_user_id_check
    CHECK (source = 'gitlab' OR gitlab_user_id IS NULL);
CREATE UNIQUE INDEX users_gitlab_waiting_username_key ON users (gitlab_issuer, lower(username))
    WHERE source = 'gitlab' AND gitlab_user_id IS NULL;

-- +goose Down
-- The older schema cannot hold a waiting row: they are removed.
DELETE FROM users WHERE source = 'gitlab' AND gitlab_user_id IS NULL;
DROP INDEX users_gitlab_waiting_username_key;
ALTER TABLE users DROP CONSTRAINT users_gitlab_user_id_check;
ALTER TABLE users ADD CONSTRAINT users_check CHECK ((source = 'gitlab') = (gitlab_user_id IS NOT NULL));
