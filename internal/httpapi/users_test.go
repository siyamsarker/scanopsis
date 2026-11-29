// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package httpapi

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/siyamsarker/scanopsis/internal/auth"
	"github.com/siyamsarker/scanopsis/internal/store"
)

type createdJSON struct {
	User              userJSON `json:"user"`
	TemporaryPassword *string  `json:"temporary_password"`
}

func localUser(id int64, username, role string) store.User {
	u := testUser(id, username, role)
	u.Source, u.GitlabUserID = "local", pgtype.Int8{}
	u.PasswordHash = pgtype.Text{String: "$argon2id$old", Valid: true}
	return u
}

// checkTemporary checks a temporary password in a response: it is new, its
// hash is what was saved, and it appears neither in the log nor in the
// audit log.
func checkTemporary(t *testing.T, e *env, id int64, temp *string) {
	t.Helper()
	if temp == nil || len(*temp) != auth.TempPasswordLength {
		t.Fatalf("temporary password = %v", temp)
	}
	ok, err := auth.VerifyPassword(context.Background(), e.users.hashes[id], *temp)
	if err != nil || !ok {
		t.Fatalf("the saved hash is not of the temporary password: %v", err)
	}
	if strings.Contains(e.logs.String(), *temp) {
		t.Fatal("the temporary password was logged")
	}
	for _, ev := range e.audit.events {
		for _, v := range ev.Detail {
			if s, _ := v.(string); strings.Contains(s, *temp) {
				t.Fatal("the temporary password was audited")
			}
		}
	}
}

func TestCreateLocalUser(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.do("POST", "/api/v1/users", "admin", `{"source":"local","username":"alice","name":" Alice Example ","email":"alice@example.com"}`)
	if rec.Code != 201 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, Cache-Control %q: %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
	}
	got := decode[createdJSON](t, rec)
	u := got.User
	if u.Source != "local" || u.Username != "alice" || u.Role != "viewer" || u.Name != "Alice Example" ||
		u.Email != "alice@example.com" || u.Pending || u.MFAEnrolled || u.LastLoginAt != nil {
		t.Fatalf("user = %+v", u)
	}
	checkTemporary(t, e, u.ID, got.TemporaryPassword)
	i, _ := e.users.find(u.ID)
	if !e.users.users[i].MustChangePassword {
		t.Fatal("the new account need not change its password")
	}
	want := []auditEvent{{"local:root", "user.created", map[string]any{
		"user_id": u.ID, "username": "alice", "source": "local", "role": "viewer",
	}}}
	if !reflect.DeepEqual(e.audit.events, want) {
		t.Fatalf("audit = %+v", e.audit.events)
	}

	// An administrator, and a duplicate name.
	rec = e.do("POST", "/api/v1/users", "admin", `{"source":"local","username":"bob","role":"admin"}`)
	if b := decode[createdJSON](t, rec); rec.Code != 201 || b.User.Role != "admin" {
		t.Fatalf("admin: %d %s", rec.Code, rec.Body.String())
	}
	msg := assertError(t, e.do("POST", "/api/v1/users", "admin", `{"source":"local","username":"alice"}`), 409, "username_taken").Message
	if msg != `A local account named "alice" already exists.` {
		t.Fatalf("message = %q", msg)
	}
}

func TestCreateGitLabUser(t *testing.T) {
	e := newEnv(t, nil)
	msg := assertError(t, e.do("POST", "/api/v1/users", "admin", `{"source":"gitlab","username":"carol"}`), 409, "gitlab_not_configured").Message
	if msg != "Save the GitLab URL on the Settings page before adding GitLab users." {
		t.Fatalf("message = %q", msg)
	}
	e.users.gitlabURL = "https://gitlab.example.com"
	rec := e.do("POST", "/api/v1/users", "admin", `{"source":"gitlab","username":"carol","role":"admin"}`)
	if rec.Code != 201 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	got := decode[createdJSON](t, rec)
	if u := got.User; u.Source != "gitlab" || u.Username != "carol" || u.Role != "admin" || !u.Pending || got.TemporaryPassword != nil {
		t.Fatalf("created = %+v", got)
	}
	if !strings.Contains(rec.Body.String(), `"temporary_password":null`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	// GitLab allows usernames up to 255 characters.
	long := strings.Repeat("d", 255)
	if rec := e.do("POST", "/api/v1/users", "admin", `{"source":"gitlab","username":"`+long+`"}`); rec.Code != 201 {
		t.Fatalf("long GitLab username: %d %s", rec.Code, rec.Body.String())
	}
	e.audit.events = e.audit.events[:1]
	msg = assertError(t, e.do("POST", "/api/v1/users", "admin", `{"source":"gitlab","username":"CAROL"}`), 409, "username_taken").Message
	if msg != `A GitLab user named "CAROL" was already added or has signed in.` {
		t.Fatalf("message = %q", msg)
	}
	want := []auditEvent{{"local:root", "user.created", map[string]any{
		"user_id": got.User.ID, "username": "carol", "source": "gitlab", "role": "admin",
	}}}
	if !reflect.DeepEqual(e.audit.events, want) {
		t.Fatalf("audit = %+v", e.audit.events)
	}
}

func TestCreateUserValidation(t *testing.T) {
	e := newEnv(t, nil)
	e.users.gitlabURL = "https://gitlab.example.com"
	for _, c := range []struct{ name, body, msg string }{
		{"empty", ``, ""},
		{"not an object", `[]`, ""},
		{"unknown field", `{"source":"local","username":"a","password":"x"}`, ""},
		{"trailing data", `{"source":"local","username":"a"}{}`, ""},
		{"no source", `{"username":"a"}`, ""},
		{"bad source", `{"source":"ldap","username":"a"}`, ""},
		{"no username", `{"source":"local"}`, ""},
		{"bad role", `{"source":"local","username":"a","role":"owner"}`, ""},
		{"empty username", `{"source":"local","username":""}`, "The username must be 1 to 200 bytes long."},
		{"control character", `{"source":"local","username":"a\tb"}`, "The username must not contain control characters."},
		{"gitlab control character", `{"source":"gitlab","username":"a\tb"}`,
			"A GitLab username can contain only letters, digits, '_', '-' and '.', cannot start with '-' or end in '.', '.git' or '.atom', and has at most 255 characters."},
		{"long name", `{"source":"local","username":"a","name":"` + strings.Repeat("n", 201) + `"}`, "The name must be at most 200 bytes long."},
		{"bad e-mail", `{"source":"local","username":"a","email":"nope"}`,
			"The e-mail address must be empty or look like name@example.com, without spaces, and at most 254 bytes long."},
		{"gitlab username with a look-alike", "{\"source\":\"gitlab\",\"username\":\"\u212Aate\"}",
			"A GitLab username can contain only letters, digits, '_', '-' and '.', cannot start with '-' or end in '.', '.git' or '.atom', and has at most 255 characters."},
		{"gitlab username with a space", `{"source":"gitlab","username":"a b"}`,
			"A GitLab username can contain only letters, digits, '_', '-' and '.', cannot start with '-' or end in '.', '.git' or '.atom', and has at most 255 characters."},
		{"gitlab with a name", `{"source":"gitlab","username":"a","name":"A"}`,
			"GitLab provides the name and e-mail address of a GitLab user. Leave them out."},
		{"gitlab with an e-mail", `{"source":"gitlab","username":"a","email":"a@example.com"}`,
			"GitLab provides the name and e-mail address of a GitLab user. Leave them out."},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := assertError(t, e.do("POST", "/api/v1/users", "admin", c.body), 400, "invalid_request")
			if c.msg != "" && got.Message != c.msg {
				t.Fatalf("message = %q, want %q", got.Message, c.msg)
			}
		})
	}
	if len(e.users.users) != 3 || len(e.audit.events) != 0 {
		t.Fatal("an invalid request changed something")
	}
	e.users.createErr = errors.New("boom")
	assertError(t, e.do("POST", "/api/v1/users", "admin", `{"source":"local","username":"a"}`), 500, "internal_error")
}

func TestResetPassword(t *testing.T) {
	e := newEnv(t, nil)
	e.users.users = append(e.users.users, localUser(4, "lou", "viewer"))
	rec := e.do("POST", "/api/v1/users/4/password", "admin", "")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	got := decode[createdJSON](t, rec)
	if got.User.ID != 4 || got.User.Username != "lou" {
		t.Fatalf("user = %+v", got.User)
	}
	checkTemporary(t, e, 4, got.TemporaryPassword)
	if !e.users.users[3].MustChangePassword {
		t.Fatal("the password need not be changed")
	}
	want := []auditEvent{{"local:root", "user.password_reset", map[string]any{"user_id": int64(4), "username": "lou"}}}
	if !reflect.DeepEqual(e.audit.events, want) {
		t.Fatalf("audit = %+v", e.audit.events)
	}

	// The admin principal is user 1: another administrator, or the
	// reset-password command, resets their password.
	e.users.users[0].Source, e.users.users[0].GitlabUserID = "local", pgtype.Int8{}
	msg := assertError(t, e.do("POST", "/api/v1/users/1/password", "admin", ""), 409, "own_account").Message
	if msg != "You cannot reset your own password. Ask another administrator, or run reset-password on the server." {
		t.Fatalf("message = %q", msg)
	}
	msg = assertError(t, e.do("POST", "/api/v1/users/3/password", "admin", ""), 400, "gitlab_account").Message
	if msg != "GitLab users sign in with GitLab and have no password in Scanopsis." {
		t.Fatalf("message = %q", msg)
	}
	assertError(t, e.do("POST", "/api/v1/users/42/password", "admin", ""), 404, "not_found")
	assertError(t, e.do("POST", "/api/v1/users/x/password", "admin", ""), 400, "invalid_request")
	e.users.setErr = store.ErrNotFound // deleted meanwhile
	assertError(t, e.do("POST", "/api/v1/users/4/password", "admin", ""), 404, "not_found")
	if len(e.audit.events) != 1 {
		t.Fatalf("audit = %+v", e.audit.events)
	}
}

func TestUpdateUserProfile(t *testing.T) {
	e := newEnv(t, nil)
	lou := localUser(4, "lou", "viewer")
	lou.Name, lou.Email = "Lou", "lou@example.com"
	e.users.users = append(e.users.users, lou)
	rec := e.do("PATCH", "/api/v1/users/4", "admin", `{"name":"Lou Example","email":" lou@example.org "}`)
	if u := decode[userJSON](t, rec); rec.Code != 200 || u.Name != "Lou Example" || u.Email != "lou@example.org" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	want := []auditEvent{{"local:root", "user.updated", map[string]any{
		"user_id": int64(4), "username": "lou", "source": "local",
		"changes": []map[string]any{
			{"field": "name", "from": "Lou", "to": "Lou Example"},
			{"field": "email", "from": "lou@example.com", "to": "lou@example.org"},
		},
	}}}
	if !reflect.DeepEqual(e.audit.events, want) {
		t.Fatalf("audit = %+v\nwant  %+v", e.audit.events, want)
	}
	// Only the e-mail, and to empty; nothing changed is not audited.
	if rec := e.do("PATCH", "/api/v1/users/4", "admin", `{"email":""}`); rec.Code != 200 || e.users.users[3].Name != "Lou Example" || e.users.users[3].Email != "" {
		t.Fatalf("%d %+v", rec.Code, e.users.users[3])
	}
	if rec := e.do("PATCH", "/api/v1/users/4", "admin", `{"name":"Lou Example"}`); rec.Code != 200 || len(e.audit.events) != 2 {
		t.Fatalf("%d, audit %+v", rec.Code, e.audit.events)
	}
	// Together with a role change, in one change of the store, so it is
	// saved whole or not at all.
	e.users.updates = nil
	if rec := e.do("PATCH", "/api/v1/users/4", "admin", `{"name":"Lou","role":"admin"}`); rec.Code != 200 || e.users.users[3].Role != "admin" || e.users.users[3].Name != "Lou" {
		t.Fatalf("%d %+v", rec.Code, e.users.users[3])
	}
	if len(e.users.updates) != 1 || e.users.updates[0].Role == nil || e.users.updates[0].Profile == nil {
		t.Fatalf("updates = %+v", e.users.updates)
	}

	msg := assertError(t, e.do("PATCH", "/api/v1/users/3", "admin", `{"name":"W"}`), 400, "gitlab_account").Message
	if msg != "GitLab provides the name and e-mail address of a GitLab user." {
		t.Fatalf("message = %q", msg)
	}
	assertError(t, e.do("PATCH", "/api/v1/users/4", "admin", `{"email":"x"}`), 400, "invalid_request")
	assertError(t, e.do("PATCH", "/api/v1/users/4", "admin", `{"name":null}`), 400, "invalid_request")
	// A refused check changes nothing: the name is not saved either.
	before := len(e.audit.events)
	e.users.setErr = store.ErrLastAdmin
	assertError(t, e.do("PATCH", "/api/v1/users/4", "admin", `{"name":"Other","role":"viewer"}`), 409, "last_admin")
	e.users.setErr = nil
	if e.users.users[3].Name != "Lou" || len(e.audit.events) != before {
		t.Fatalf("a refused change was saved: %+v", e.users.users[3])
	}
}

// TestListUsersMarksWaitingGitLabUsers: a GitLab user an administrator added
// who has not signed in yet is pending.
func TestListUsersMarksWaitingGitLabUsers(t *testing.T) {
	e := newEnv(t, nil)
	e.users.users[0].GitlabUserID = pgtype.Int8{}
	p := decode[userPage](t, e.do("GET", "/api/v1/users", "admin", ""))
	if !p.Items[0].Pending || p.Items[1].Pending {
		t.Fatalf("items = %+v", p.Items)
	}
	if !bytes.Contains(e.do("GET", "/api/v1/users", "admin", "").Body.Bytes(), []byte(`"pending":true`)) {
		t.Fatal("pending is not in the JSON")
	}
}
