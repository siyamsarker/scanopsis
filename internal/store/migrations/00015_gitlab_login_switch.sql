-- Copyright 2026 Siyam Sarker
-- SPDX-License-Identifier: Apache-2.0

-- GitLab sign-in has its own switch, auth.gitlab_login_enabled, which is off
-- unless saved on. Before it, GitLab sign-in was on whenever the GitLab URL,
-- Application ID and secret were saved, so an installation where all three
-- are saved gets the switch saved on, and keeps GitLab sign-in. Values from
-- the environment count: they are saved at every start for a setting with
-- no saved value. A secret is saved only when it is not empty. A switch
-- that is already saved is left alone.
--
-- The row is written as the server writes the environment values it saves
-- (source env, by system), and the change is recorded in the audit log as a
-- save on the Settings page is, by system.

-- +goose Up
WITH inserted AS (
    INSERT INTO settings (key, value, source, updated_by)
    SELECT 'auth.gitlab_login_enabled', 'true'::jsonb, 'env', 'system'
    WHERE EXISTS (SELECT 1 FROM settings WHERE key = 'gitlab.url' AND value #>> '{}' <> '')
      AND EXISTS (SELECT 1 FROM settings WHERE key = 'gitlab.client_id' AND value #>> '{}' <> '')
      AND EXISTS (SELECT 1 FROM settings WHERE key = 'gitlab.client_secret' AND secret_enc IS NOT NULL)
      AND NOT EXISTS (SELECT 1 FROM settings WHERE key = 'auth.gitlab_login_enabled')
    ON CONFLICT (key) DO NOTHING
    RETURNING key
)
INSERT INTO audit_log (actor, action, detail)
SELECT 'system', 'settings.changed',
       jsonb_build_object('keys', jsonb_build_array(key),
                          'changes', jsonb_build_array(jsonb_build_object('key', key, 'from', false, 'to', true)))
FROM inserted;

-- +goose Down
-- Removes the switch only as this migration wrote it. A value saved from
-- SCANOPSIS_GITLAB_LOGIN_ENABLED=true looks the same and goes too; the next
-- start saves it again. The audit log keeps its record.
DELETE FROM settings
WHERE key = 'auth.gitlab_login_enabled' AND value = 'true'::jsonb AND source = 'env' AND updated_by = 'system';
