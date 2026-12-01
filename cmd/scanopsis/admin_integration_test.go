// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siyamsarker/scanopsis/internal/auth"
	"github.com/siyamsarker/scanopsis/internal/backup"
	"github.com/siyamsarker/scanopsis/internal/store"
	"github.com/siyamsarker/scanopsis/internal/store/storetest"
)

// adminEnv is a migrated database plus a fake environment pointing at it.
type adminEnv struct {
	pool *pgxpool.Pool
	q    *store.Queries
	env  map[string]string
}

func newAdminEnv(t *testing.T) *adminEnv {
	t.Helper()
	pool := storetest.New(t)
	cc := pool.Config().ConnConfig // ConnString() would name the maintenance database
	dbURL := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cc.User, cc.Password),
		Host:     net.JoinHostPort(cc.Host, strconv.Itoa(int(cc.Port))),
		Path:     "/" + cc.Database,
		RawQuery: "sslmode=disable",
	}
	return &adminEnv{
		pool: pool,
		q:    store.New(pool),
		env:  map[string]string{"SCANOPSIS_DATABASE_URL": dbURL.String()},
	}
}

func (e *adminEnv) run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = runAdmin(context.Background(), args, &out, &errb, envOf(e.env))
	return code, out.String(), errb.String()
}

func (e *adminEnv) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *adminEnv) localUser(t *testing.T, name, password string) store.User {
	t.Helper()
	hash, err := auth.HashPassword(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	u, err := e.q.CreateLocalUser(context.Background(), store.CreateLocalUserParams{
		Username: name, Role: store.RoleAdmin, PasswordHash: pgtype.Text{String: hash, Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (e *adminEnv) session(t *testing.T, userID int64, tag byte) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(),
		"INSERT INTO sessions (id_hash, user_id, expires_at) VALUES ($1, $2, now() + interval '1 hour')",
		bytes.Repeat([]byte{tag}, 32), userID); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationAdminResetPassword(t *testing.T) {
	e := newAdminEnv(t)
	ctx := context.Background()
	u := e.localUser(t, "root", "the old passphrase")
	other := e.localUser(t, "other", "another passphrase")
	e.session(t, u.ID, 1)
	e.session(t, u.ID, 2)
	e.session(t, other.ID, 3)
	for _, id := range []int64{u.ID, other.ID} {
		if _, err := e.pool.Exec(ctx, "UPDATE users SET mfa_failed_attempts = 10 WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
	}

	code, out, errs := e.run("reset-password", "root")
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errs)
	}
	if strings.Contains(errs, "passphrase") {
		t.Fatalf("stderr %q", errs)
	}
	lines := strings.Split(out, "\n")
	temp := lines[2]
	if len(temp) != 20 || strings.Count(out, temp) != 1 || !strings.Contains(out, "must be changed at the next sign-in") {
		t.Fatalf("stdout %q", out)
	}

	got, err := e.q.GetLocalUserByUsername(ctx, "root")
	if err != nil {
		t.Fatal(err)
	}
	if !got.MustChangePassword {
		t.Fatal("must_change_password not set")
	}
	if ok, err := auth.VerifyPassword(ctx, got.PasswordHash.String, temp); err != nil || !ok {
		t.Fatalf("temporary password does not verify: %v, %v", ok, err)
	}
	if ok, _ := auth.VerifyPassword(ctx, got.PasswordHash.String, "the old passphrase"); ok {
		t.Fatal("the old password still works")
	}
	if n := e.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", u.ID); n != 0 {
		t.Fatalf("%d sessions of the user left", n)
	}
	if n := e.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", other.ID); n != 1 {
		t.Fatalf("%d sessions of another user; want 1", n)
	}
	if got.MfaFailedAttempts != 0 {
		t.Fatalf("failed-code count %d after a password reset; want 0", got.MfaFailedAttempts)
	}
	o, _ := e.q.GetLocalUserByUsername(ctx, "other")
	if o.MustChangePassword || o.PasswordHash != other.PasswordHash || o.MfaFailedAttempts != 10 {
		t.Fatal("another account was changed")
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.password_reset' AND actor = 'cli' AND detail->>'username' = 'root'"); n != 1 {
		t.Fatalf("%d audit rows; want 1", n)
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log WHERE detail::text LIKE '%' || $1 || '%'", temp); n != 0 {
		t.Fatal("the temporary password is in the audit log")
	}

	// A second reset gives a different password.
	_, out2, _ := e.run("reset-password", "root")
	if strings.Split(out2, "\n")[2] == temp {
		t.Fatal("the same temporary password twice")
	}
}

func TestIntegrationAdminResetPasswordFailures(t *testing.T) {
	e := newAdminEnv(t)
	if _, err := e.pool.Exec(context.Background(),
		"INSERT INTO users (source, gitlab_issuer, gitlab_user_id, username, name, email, role) VALUES ('gitlab', 'https://gitlab.example.com', 9, 'ada', 'Ada', 'a@example.com', 'viewer')"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"nobody", "ada"} { // unknown, and a GitLab account
		code, out, errs := e.run("reset-password", name)
		if code != 1 || out != "" || !strings.Contains(errs, "no local account") {
			t.Fatalf("%s: code %d stdout %q stderr %q", name, code, out, errs)
		}
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log"); n != 0 {
		t.Fatalf("%d audit rows after failures", n)
	}
}

func TestIntegrationAdminReset2FA(t *testing.T) {
	e := newAdminEnv(t)
	ctx := context.Background()
	u := e.localUser(t, "root", "the old passphrase")
	if _, err := e.pool.Exec(ctx, "UPDATE users SET totp_secret_enc = '\\x0102', totp_enabled_at = now(), totp_last_step = 5, mfa_failed_attempts = 10 WHERE id = $1", u.ID); err != nil {
		t.Fatal(err)
	}
	e.session(t, u.ID, 1)
	var glID int64
	if err := e.pool.QueryRow(ctx,
		"INSERT INTO users (source, gitlab_issuer, gitlab_user_id, username, name, email, role, totp_secret_enc, totp_enabled_at) VALUES ('gitlab', 'https://gitlab.example.com', 9, 'ada', 'Ada', 'a@example.com', 'viewer', '\\x0304', now()) RETURNING id").Scan(&glID); err != nil {
		t.Fatal(err)
	}
	e.session(t, glID, 2)

	code, out, errs := e.run("reset-2fa", "local:root")
	if code != 0 || !strings.Contains(out, "local:root") {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errs)
	}
	got, _ := e.q.GetUser(ctx, u.ID)
	if got.TotpSecretEnc != nil || got.TotpEnabledAt.Valid || got.TotpLastStep != 0 || got.MfaFailedAttempts != 0 {
		t.Fatalf("TOTP not reset: %+v", got)
	}
	if n := e.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", u.ID); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
	// The GitLab account is untouched until it is reset too.
	if n := e.count(t, "SELECT count(*) FROM users WHERE id = $1 AND totp_enabled_at IS NOT NULL", glID); n != 1 {
		t.Fatal("another account was reset")
	}
	code, out, errs = e.run("reset-2fa", "gitlab:ada")
	if code != 0 || !strings.Contains(out, "gitlab:ada") {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errs)
	}
	if n := e.count(t, "SELECT count(*) FROM users WHERE id = $1 AND totp_enabled_at IS NULL AND totp_secret_enc IS NULL", glID); n != 1 {
		t.Fatal("GitLab account not reset")
	}
	if n := e.count(t, "SELECT count(*) FROM sessions"); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log WHERE action = 'mfa.reset' AND actor = 'cli'"); n != 2 {
		t.Fatalf("%d audit rows; want 2", n)
	}

	for _, target := range []string{"local:nobody", "gitlab:nobody", "gitlab:root", "local:ada"} {
		code, out, errs := e.run("reset-2fa", target)
		if code != 1 || out != "" || !strings.Contains(errs, "no ") {
			t.Fatalf("%s: code %d stdout %q stderr %q", target, code, out, errs)
		}
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log WHERE action = 'mfa.reset'"); n != 2 {
		t.Fatalf("%d audit rows after failures; want 2", n)
	}
}

func TestIntegrationAdminDisableEnableDeleteUser(t *testing.T) {
	e := newAdminEnv(t)
	root := e.localUser(t, "root", "the root passphrase")
	other := e.localUser(t, "other", "the other passphrase")
	e.session(t, other.ID, 1)

	code, out, errs := e.run("disable-user", "local:other")
	if code != 0 || !strings.Contains(out, "local:other was disabled") {
		t.Fatalf("disable: code %d stdout %q stderr %q", code, out, errs)
	}
	if n := e.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", other.ID); n != 0 {
		t.Fatalf("%d sessions left after disabling", n)
	}
	// root is now the last enabled administrator.
	for _, cmd := range []string{"disable-user", "delete-user"} {
		code, out, errs = e.run(cmd, "local:root")
		if code != 1 || out != "" || !strings.Contains(errs, "last enabled administrator") {
			t.Fatalf("%s root: code %d stdout %q stderr %q", cmd, code, out, errs)
		}
	}
	code, _, errs = e.run("enable-user", "local:other")
	if code != 0 || e.count(t, "SELECT count(*) FROM users WHERE disabled_at IS NULL") != 2 {
		t.Fatalf("enable: code %d stderr %q", code, errs)
	}
	code, out, errs = e.run("delete-user", "local:root")
	if code != 0 || !strings.Contains(out, "local:root was deleted") {
		t.Fatalf("delete: code %d stdout %q stderr %q", code, out, errs)
	}
	if n := e.count(t, "SELECT count(*) FROM users WHERE id = $1", root.ID); n != 0 {
		t.Fatal("root still exists")
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log WHERE actor = 'cli' AND action IN ('user.disabled', 'user.enabled', 'user.deleted')"); n != 3 {
		t.Fatalf("%d audit rows; want 3", n)
	}
	if code, _, _ := e.run("delete-user", "local:root"); code != 1 {
		t.Fatalf("deleting a missing account: code %d", code)
	}
}

func TestIntegrationAdminAmbiguousGitLabName(t *testing.T) {
	e := newAdminEnv(t)
	ctx := context.Background()
	for _, row := range []struct {
		issuer string
		id     int64
	}{{"https://gitlab.example.com", 9}, {"https://gitlab.other.example", 11}} {
		if _, err := e.pool.Exec(ctx,
			"INSERT INTO users (source, gitlab_issuer, gitlab_user_id, username, role, totp_secret_enc, totp_enabled_at) VALUES ('gitlab', $1, $2, 'ada', 'viewer', '\\x01', now())",
			row.issuer, row.id); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errs := e.run("reset-2fa", "gitlab:ada")
	if code != 1 || out != "" || !strings.Contains(errs, "gitlab:ada matches 2 accounts") ||
		!strings.Contains(errs, "gitlab-id:9") || !strings.Contains(errs, "gitlab-id:11") {
		t.Fatalf("ambiguous name: code %d stdout %q stderr %q", code, out, errs)
	}
	if n := e.count(t, "SELECT count(*) FROM users WHERE totp_enabled_at IS NULL"); n != 0 {
		t.Fatal("an ambiguous name reset an account")
	}
	code, out, errs = e.run("reset-2fa", "gitlab-id:11")
	if code != 0 || !strings.Contains(out, "gitlab:ada") {
		t.Fatalf("gitlab-id: code %d stdout %q stderr %q", code, out, errs)
	}
	if n := e.count(t, "SELECT count(*) FROM users WHERE totp_enabled_at IS NULL AND gitlab_user_id = 11"); n != 1 {
		t.Fatal("gitlab-id:11 was not reset")
	}
	if n := e.count(t, "SELECT count(*) FROM users WHERE totp_enabled_at IS NULL AND gitlab_user_id = 9"); n != 0 {
		t.Fatal("the other instance's user was reset")
	}
}

func TestIntegrationAdminWithoutSchema(t *testing.T) {
	e := newAdminEnv(t)
	if _, err := e.pool.Exec(context.Background(), "DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	code, out, errs := e.run("reset-password", "root")
	if code != 1 || out != "" || !strings.Contains(errs, "run the server once first") {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errs)
	}
}

func (e *adminEnv) scan(t *testing.T, raw []byte) int64 {
	t.Helper()
	ctx := context.Background()
	var svc, id int64
	if err := e.pool.QueryRow(ctx,
		`INSERT INTO services (name, gitlab_project_path, created_via) VALUES ('s', 's', 'manual')
		 ON CONFLICT (lower(gitlab_project_path)) DO UPDATE SET name = 's' RETURNING id`).Scan(&svc); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `
		INSERT INTO scans (service_id, kind, artifact_name, artifact_key, gitlab_pipeline_id, gitlab_job_id, ref, ref_protected,
		                   commit_sha, schema_version, scanned_at, raw_report)
		VALUES ($1, 'image', 'app', 'app', 1, (SELECT count(*) + 1 FROM scans), 'main', false, 'abc', 2, now(), $2) RETURNING id`,
		svc, raw).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestIntegrationAdminExportReport(t *testing.T) {
	e := newAdminEnv(t)
	const report = `{"SchemaVersion":2,"ArtifactName":"registry.example.com/app:1","Results":[{"Target":"app","Class":"os-pkgs"}]}`
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	_, _ = zw.Write([]byte(report))
	_ = zw.Close()
	id := e.scan(t, zipped.Bytes())

	// The report comes out byte for byte as Trivy wrote it.
	code, out, errs := e.run("export-report", strconv.FormatInt(id, 10))
	if code != 0 || out != report || errs != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errs)
	}
	exported := func() int {
		return e.count(t, `SELECT count(*) FROM audit_log WHERE actor = 'cli' AND action = 'report.exported' AND detail = $1::jsonb`,
			fmt.Sprintf(`{"scan_id": %d}`, id))
	}
	if n := exported(); n != 1 {
		t.Fatalf("report.exported events = %d, want 1", n)
	}

	// A scan that does not exist.
	code, out, errs = e.run("export-report", strconv.FormatInt(id+100, 10))
	if code != 1 || out != "" || !strings.Contains(errs, "there is no scan with ID") {
		t.Fatalf("missing scan: code %d stdout %q stderr %q", code, out, errs)
	}

	// Retention clears the report: the export fails with a clear message.
	if _, err := e.pool.Exec(context.Background(), `UPDATE scans SET raw_report = ''::bytea WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	code, out, errs = e.run("export-report", strconv.FormatInt(id, 10))
	if code != 1 || out != "" || !strings.Contains(errs, "was cleared by data retention") {
		t.Fatalf("cleared report: code %d stdout %q stderr %q", code, out, errs)
	}
	// Failed exports write no event.
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action = 'report.exported'`); n != 1 {
		t.Fatalf("report.exported events = %d after failed exports, want 1", n)
	}
}

// TestIntegrationAdminKeepsAnAdministratorWhoCanSignIn: the commands refuse
// to disable or delete the last administrator who can sign in with a method
// that is on. They read the methods from the saved settings, and from the
// environment for a setting without a saved value, as the server does.
func TestIntegrationAdminKeepsAnAdministratorWhoCanSignIn(t *testing.T) {
	ctx := context.Background()
	e := newAdminEnv(t)
	e.localUser(t, "root", "the root passphrase")
	ada, err := e.q.UpsertGitLabUser(ctx, store.UpsertGitLabUserParams{
		GitlabIssuer: pgtype.Text{String: "https://gitlab.example.com", Valid: true},
		GitlabUserID: pgtype.Int8{Int64: 5, Valid: true}, Username: "ada", Name: "Ada", Email: "ada@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.q.SetUserRole(ctx, store.SetUserRoleParams{ID: ada.ID, Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}

	// GitLab sign-in is off by default: root is the only way in.
	for _, cmd := range []string{"disable-user", "delete-user"} {
		code, out, errs := e.run(cmd, "local:root")
		if code != 1 || out != "" || !strings.Contains(errs, "no administrator could sign in afterwards") {
			t.Fatalf("%s root: code %d stdout %q stderr %q", cmd, code, out, errs)
		}
	}
	// Disabling ada takes no way in away, and enabling is never refused.
	for _, cmd := range []string{"disable-user", "enable-user"} {
		if code, _, errs := e.run(cmd, "gitlab:ada"); code != 0 {
			t.Fatalf("%s ada: code %d stderr %q", cmd, code, errs)
		}
	}

	// The GitLab URL and Application ID saved and the switch saved on, the
	// secret only in a file named by the environment. An empty file gives
	// no secret, for the server and for the commands alike, so GitLab
	// sign-in does not work.
	for _, stmt := range []string{
		`INSERT INTO settings (key, value, source, updated_by) VALUES ('gitlab.url', '"https://gitlab.example.com"', 'ui', 'local:root')`,
		`INSERT INTO settings (key, value, source, updated_by) VALUES ('gitlab.client_id', '"cid"', 'ui', 'local:root')`,
		`INSERT INTO settings (key, value, source, updated_by) VALUES ('auth.gitlab_login_enabled', 'true', 'ui', 'local:root')`,
	} {
		if _, err := e.pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	secretFile := filepath.Join(t.TempDir(), "gitlab")
	if err := os.WriteFile(secretFile, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.env["SCANOPSIS_GITLAB_CLIENT_SECRET_FILE"] = secretFile
	if code, _, errs := e.run("disable-user", "local:root"); code != 1 || !strings.Contains(errs, "no administrator could sign in afterwards") {
		t.Fatalf("empty secret file: code %d stderr %q", code, errs)
	}
	// With a secret in the file, and the URL and Application ID next to it
	// as the server requires, GitLab sign-in works...
	if err := os.WriteFile(secretFile, []byte("app-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.env["SCANOPSIS_GITLAB_URL"] = "https://gitlab.example.com"
	e.env["SCANOPSIS_GITLAB_CLIENT_ID"] = "cid"
	// ...unless the switch is saved off, whatever the environment says.
	e.env["SCANOPSIS_GITLAB_LOGIN_ENABLED"] = "true"
	if _, err := e.pool.Exec(ctx, `UPDATE settings SET value = 'false' WHERE key = 'auth.gitlab_login_enabled'`); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := e.run("disable-user", "local:root"); code != 1 || !strings.Contains(errs, "no administrator could sign in afterwards") {
		t.Fatalf("switch saved off: code %d stderr %q", code, errs)
	}
	// Without a saved switch the environment value applies.
	if _, err := e.pool.Exec(ctx, `DELETE FROM settings WHERE key = 'auth.gitlab_login_enabled'`); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := e.run("disable-user", "local:root"); code != 0 || !strings.Contains(out, "local:root was disabled") {
		t.Fatalf("GitLab on: code %d stdout %q stderr %q", code, out, errs)
	}
	// An unreadable switch in the environment stops a command that needs
	// it, but never enabling a user.
	e.env["SCANOPSIS_GITLAB_LOGIN_ENABLED"] = "maybe"
	if code, _, errs := e.run("enable-user", "local:root"); code != 0 {
		t.Fatalf("enable with a bad switch: code %d stderr %q", code, errs)
	}
	if code, _, errs := e.run("disable-user", "gitlab:ada"); code != 1 ||
		!strings.Contains(errs, `scanopsis admin: disable-user: SCANOPSIS_GITLAB_LOGIN_ENABLED must be true or false, got "maybe"`) {
		t.Fatalf("bad switch: code %d stderr %q", code, errs)
	}
}

// TestIntegrationAdminForce: --force disables or deletes the administrator
// the checks keep, with a warning before the change and a forced audit
// event; on any other account it changes nothing.
func TestIntegrationAdminForce(t *testing.T) {
	ctx := context.Background()
	e := newAdminEnv(t)
	root := e.localUser(t, "root", "the root passphrase")
	vic := e.localUser(t, "vic", "the vic passphrase")
	if _, err := e.q.SetUserRole(ctx, store.SetUserRoleParams{ID: vic.ID, Role: store.RoleViewer}); err != nil {
		t.Fatal(err)
	}
	ada, err := e.q.UpsertGitLabUser(ctx, store.UpsertGitLabUserParams{
		GitlabIssuer: pgtype.Text{String: "https://gitlab.example.com", Valid: true},
		GitlabUserID: pgtype.Int8{Int64: 5, Valid: true}, Username: "ada", Name: "Ada", Email: "ada@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.q.SetUserRole(ctx, store.SetUserRoleParams{ID: ada.ID, Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	forcedEvents := func() int {
		return e.count(t, `SELECT count(*) FROM audit_log WHERE actor = 'cli' AND detail ? 'forced' AND detail->'forced' = 'true'::jsonb`)
	}

	// An ordinary account: --force changes nothing in the output or the log.
	code, out, errs := e.run("disable-user", "--force", "local:vic")
	if code != 0 || errs != "" || out != "The account local:vic was disabled and signed out everywhere.\n" || forcedEvents() != 0 {
		t.Fatalf("plain: code %d stdout %q stderr %q forced %d", code, out, errs, forcedEvents())
	}

	// GitLab sign-in is off: root is the last administrator who can sign in.
	// Without --force the refusal is as before.
	if code, _, errs := e.run("disable-user", "local:root"); code != 1 || !strings.Contains(errs, "no administrator could sign in afterwards") {
		t.Fatalf("without --force: code %d stderr %q", code, errs)
	}
	code, out, errs = e.run("disable-user", "local:root", "--force")
	if code != 0 || !strings.Contains(out, "local:root was disabled") ||
		!strings.HasPrefix(errs, "scanopsis admin: warning: no administrator can sign in afterwards: local:root is the last administrator who can sign in") {
		t.Fatalf("forced disable: code %d stdout %q stderr %q", code, out, errs)
	}
	if forcedEvents() != 1 {
		t.Fatalf("%d forced events, want 1", forcedEvents())
	}

	// ada is now the last enabled administrator at all.
	if code, _, errs := e.run("delete-user", "gitlab:ada"); code != 1 || !strings.Contains(errs, "last enabled administrator") {
		t.Fatalf("without --force: code %d stderr %q", code, errs)
	}
	code, out, errs = e.run("delete-user", "--force", "gitlab:ada")
	if code != 0 || !strings.Contains(out, "gitlab:ada was deleted") ||
		!strings.HasPrefix(errs, "scanopsis admin: warning: gitlab:ada is the last enabled administrator") {
		t.Fatalf("forced delete: code %d stdout %q stderr %q", code, out, errs)
	}
	if forcedEvents() != 2 || e.count(t, "SELECT count(*) FROM users WHERE role = 'admin' AND disabled_at IS NULL") != 0 {
		t.Fatalf("forced events %d", forcedEvents())
	}

	// The way back for a disabled local administrator: a new password and
	// two-factor setup while the account is still disabled, then enable it.
	sessionsOf := func(name string) int {
		return e.count(t, "SELECT count(*) FROM sessions s JOIN users u ON u.id = s.user_id WHERE u.username = $1", name)
	}
	e.session(t, root.ID, 9)
	for _, args := range [][]string{{"reset-password", "root"}, {"reset-2fa", "local:root"}} {
		if code, _, errs := e.run(args...); code != 0 {
			t.Fatalf("%v: code %d stderr %q", args, code, errs)
		}
		if n := e.count(t, "SELECT count(*) FROM users WHERE username = 'root' AND disabled_at IS NOT NULL"); n != 1 {
			t.Fatalf("%v enabled root", args)
		}
	}
	if n := sessionsOf("root"); n != 0 {
		t.Fatalf("%d sessions of root left", n)
	}
	if code, _, errs := e.run("enable-user", "local:root"); code != 0 {
		t.Fatalf("enable: code %d stderr %q", code, errs)
	}

	// Starting over: once no administrator account is left, the server
	// makes a setup token at the next start.
	if code, _, errs := e.run("delete-user", "--force", "local:root"); code != 0 {
		t.Fatalf("delete root: code %d stderr %q", code, errs)
	}
	setup := auth.NewSetup(e.q, nil, nil, nil, auth.NewRateLimiter(time.Minute, 5, nil), nil)
	if token, err := setup.PrepareToken(ctx); err != nil || token == "" {
		t.Fatalf("setup token %q, %v", token, err)
	}

	// Other commands do not take --force.
	for _, args := range [][]string{{"enable-user", "--force", "local:vic"}, {"reset-2fa", "--force", "local:vic"}} {
		if code, _, errs := e.run(args...); code != 2 || !strings.Contains(errs, `unknown flag "--force" for `+args[0]) {
			t.Errorf("%v: code %d stderr %q, want 2 and the unknown flag", args, code, errs)
		}
	}
}

// TestIntegrationAdminCreateUser creates local accounts that must change
// their temporary password, and refuses a name that is taken.
func TestIntegrationAdminCreateUser(t *testing.T) {
	ctx := context.Background()
	e := newAdminEnv(t)
	code, out, errs := e.run("create-user", "--role", "admin", "--name", "Alice Example", "--email", "alice@example.com", "alice")
	if code != 0 || errs != "" || !strings.HasPrefix(out, `The local account "alice" was created as an administrator.`) {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errs)
	}
	temp := strings.Split(out, "\n")[2]
	u, err := e.q.GetLocalUserByUsername(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != store.RoleAdmin || u.Name != "Alice Example" || u.Email != "alice@example.com" || !u.MustChangePassword || u.TotpEnabledAt.Valid {
		t.Fatalf("alice = %+v", u)
	}
	if ok, err := auth.VerifyPassword(ctx, u.PasswordHash.String, temp); err != nil || !ok {
		t.Fatalf("the printed password does not sign in: %v", err)
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log WHERE actor = 'cli' AND action = 'user.created' AND detail->>'username' = 'alice' AND detail->>'role' = 'admin'"); n != 1 {
		t.Fatalf("%d audit events", n)
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log WHERE detail::text LIKE '%' || $1 || '%'", temp); n != 0 {
		t.Fatal("the temporary password is in the audit log")
	}
	code, _, errs = e.run("create-user", "alice")
	if code != 1 || errs != "scanopsis admin: there is already a local account named \"alice\"\n" {
		t.Fatalf("duplicate: code %d stderr %q", code, errs)
	}
	if code, out, _ := e.run("create-user", "bob"); code != 0 || !strings.Contains(out, "created as a viewer") {
		t.Fatalf("viewer: code %d stdout %q", code, out)
	}
}

// backupEnv adds the backup folder and the secret key to the environment.
func (e *adminEnv) backupEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	e.env["SCANOPSIS_BACKUP_DIR"] = dir
	e.env["SCANOPSIS_SECRET_KEY"] = base64.StdEncoding.EncodeToString(restoreTestKey)
	return dir
}

func TestIntegrationAdminBackupAndRestore(t *testing.T) {
	e := newAdminEnv(t)
	dir := e.backupEnv(t)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `INSERT INTO settings (key, value, source, updated_by) VALUES ('example.marker', '"before"', 'ui', 'test')`); err != nil {
		t.Fatal(err)
	}

	code, out, errs := e.run("backup", "--note", "before upgrade")
	m := regexp.MustCompile(`^Backup written: (scanopsis-backup-\S+-manual-\S+\.tar\.gz)\n$`).FindStringSubmatch(out)
	if code != 0 || errs != "" || m == nil {
		t.Fatalf("backup: code %d stdout %q stderr %q", code, out, errs)
	}
	name := m[1]
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action = 'backup.created' AND actor = 'cli'`); n != 1 {
		t.Errorf("%d backup.created entries with actor cli, want 1", n)
	}
	t.Logf("backup output: %q", out)

	if _, err := e.pool.Exec(ctx, `UPDATE settings SET value = '"after"' WHERE key = 'example.marker'`); err != nil {
		t.Fatal(err)
	}
	code, out, errs = e.run("restore", "--at-backup-schema", name)
	want := fmt.Sprintf("Restored %s (database schema %d).\n", name, store.LatestVersion())
	if code != 0 || errs != "" || out != want {
		t.Fatalf("restore: code %d stdout %q stderr %q, want %q", code, out, errs, want)
	}
	t.Logf("restore output: %q", out)
	var v string
	if err := e.pool.QueryRow(ctx, `SELECT value::text FROM settings WHERE key = 'example.marker'`).Scan(&v); err != nil || v != `"before"` {
		t.Errorf("marker after restore %q, %v", v, err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action = 'backup.restored' AND actor = 'cli'`); n != 1 {
		t.Errorf("%d backup.restored entries with actor cli, want 1", n)
	}
}

func TestIntegrationAdminRestoreRefusedWhileServerRuns(t *testing.T) {
	e := newAdminEnv(t)
	e.backupEnv(t)
	code, out, _ := e.run("backup")
	m := regexp.MustCompile(`^Backup written: (\S+)\n$`).FindStringSubmatch(out)
	if code != 0 || m == nil {
		t.Fatalf("backup: %d %q", code, out)
	}
	// A connection named like the server's marks a running server.
	srv, err := store.OpenAs(context.Background(), e.env["SCANOPSIS_DATABASE_URL"], store.ApplicationServer)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	code, out, errs := e.run("restore", "--at-backup-schema", m[1])
	const want = "scanopsis admin: Scanopsis is still running on this database. Stop it with docker compose stop scanopsis, then try again.\n"
	if code != 1 || out != "" || errs != want {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errs)
	}
	t.Logf("refusal output: %q", errs)
}

func TestIntegrationAdminBackupFailures(t *testing.T) {
	e := newAdminEnv(t)
	dir := e.backupEnv(t)
	code, out, errs := e.run("restore", "--at-backup-schema", "scanopsis-backup-20261201T000000Z-manual-abc123.tar.gz")
	if code != 1 || out != "" || !strings.HasPrefix(errs, "scanopsis admin: ") || strings.Count(errs, "\n") != 1 {
		t.Errorf("missing file: %q %q", out, errs)
	}
	e.env["SCANOPSIS_BACKUP_DIR"] = filepath.Join(dir, "missing")
	code, out, errs = e.run("backup")
	if code != 1 || out != "" || !strings.HasPrefix(errs, "scanopsis admin: ") {
		t.Errorf("missing folder: %d %q %q", code, out, errs)
	}
	t.Logf("missing folder: %q", errs)
	delete(e.env, "SCANOPSIS_SECRET_KEY")
	e.env["SCANOPSIS_BACKUP_DIR"] = dir
	code, _, errs = e.run("backup")
	if code != 1 || !strings.Contains(errs, "SCANOPSIS_SECRET_KEY") {
		t.Errorf("no key: %d %q", code, errs)
	}
}

func TestIntegrationAdminBackupRefusedWhileAnotherRuns(t *testing.T) {
	e := newAdminEnv(t)
	dir := e.backupEnv(t)
	ctx := context.Background()
	conn, err := pgx.ConnectConfig(ctx, e.pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", backup.AdvisoryLockKey); err != nil {
		t.Fatal(err)
	}
	code, out, errs := e.run("backup")
	const want = "scanopsis admin: a backup or restore is already running on this database; try again when it has finished\n"
	if code != 1 || out != "" || errs != want {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errs)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("files left in the folder: %v", files)
	}
	_ = conn.Close(ctx)
	// Once the other job is done the backup runs.
	if code, out, errs = e.run("backup"); code != 0 {
		t.Errorf("after the lock was released: %d %q %q", code, out, errs)
	}
}

func TestIntegrationAdminRestoreRefusedWhileAnotherRuns(t *testing.T) {
	e := newAdminEnv(t)
	e.backupEnv(t)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `INSERT INTO settings (key, value, source, updated_by) VALUES ('example.marker', '"before"', 'ui', 'test')`); err != nil {
		t.Fatal(err)
	}
	code, out, _ := e.run("backup")
	m := regexp.MustCompile(`^Backup written: (\S+)\n$`).FindStringSubmatch(out)
	if code != 0 || m == nil {
		t.Fatalf("backup: %d %q", code, out)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE settings SET value = '"after"' WHERE key = 'example.marker'`); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(ctx, e.pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", backup.AdvisoryLockKey); err != nil {
		t.Fatal(err)
	}
	code, out, errs := e.run("restore", "--at-backup-schema", m[1])
	const want = "scanopsis admin: a backup or restore is already running on this database; try again when it has finished\n"
	if code != 1 || out != "" || errs != want {
		t.Fatalf("code %d stdout %q stderr %q", code, out, errs)
	}
	var v string
	if err := e.pool.QueryRow(ctx, `SELECT value::text FROM settings WHERE key = 'example.marker'`).Scan(&v); err != nil || v != `"after"` {
		t.Errorf("marker after the refused restore %q, %v; want the data unchanged", v, err)
	}
	_ = conn.Close(ctx)
	// Once the other job is done the restore runs.
	if code, out, errs = e.run("restore", "--at-backup-schema", m[1]); code != 0 {
		t.Errorf("after the lock was released: %d %q %q", code, out, errs)
	}
	if err := e.pool.QueryRow(ctx, `SELECT value::text FROM settings WHERE key = 'example.marker'`).Scan(&v); err != nil || v != `"before"` {
		t.Errorf("marker after the restore %q, %v", v, err)
	}
}
