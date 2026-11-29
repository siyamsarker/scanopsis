-- Copyright 2026 Siyam Sarker
-- SPDX-License-Identifier: Apache-2.0

-- GitLab sign-up has its own switch, auth.gitlab_signup_enabled, which is
-- off unless saved on: a GitLab user who was not added by an administrator
-- is then refused. Before it, every GitLab user who could sign in got a
-- viewer account at the first sign-in, so an installation where GitLab
-- sign-in was set up (the condition of 00015) gets the switch saved on, and
-- keeps that behaviour until an administrator turns it off. A switch that is
-- already saved is left alone.
--
-- As in 00015, the row is written as saved on the Settings page by system,
-- and the change is recorded in the audit log with the reason.

-- +goose Up
WITH inserted AS (
    INSERT INTO settings (key, value, source, updated_by)
    SELECT 'auth.gitlab_signup_enabled', 'true'::jsonb, 'ui', 'system'
    WHERE EXISTS (SELECT 1 FROM settings WHERE key = 'gitlab.url' AND value #>> '{}' <> '')
      AND EXISTS (SELECT 1 FROM settings WHERE key = 'gitlab.client_id' AND value #>> '{}' <> '')
      AND EXISTS (SELECT 1 FROM settings WHERE key = 'gitlab.client_secret' AND secret_enc IS NOT NULL)
      AND NOT EXISTS (SELECT 1 FROM settings WHERE key = 'auth.gitlab_signup_enabled')
    ON CONFLICT (key) DO NOTHING
    RETURNING key
)
INSERT INTO audit_log (actor, action, detail)
SELECT 'system', 'settings.changed',
       jsonb_build_object('keys', jsonb_build_array(key),
                          'changes', jsonb_build_array(jsonb_build_object('key', key, 'from', false, 'to', true)),
                          'reason', 'kept on at the upgrade: GitLab users could already sign up')
FROM inserted;

-- +goose Down
-- Removes the switch only while it is still as this migration wrote it. The
-- audit log keeps its record.
DELETE FROM settings
WHERE key = 'auth.gitlab_signup_enabled' AND value = 'true'::jsonb AND source = 'ui' AND updated_by = 'system';
