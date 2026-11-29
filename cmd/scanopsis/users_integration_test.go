// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/siyamsarker/scanopsis/internal/testutil/fakegitlab"
)

// gitlabEnv is a running server with GitLab sign-in through a fake GitLab.
type gitlabEnv struct {
	t     *testing.T
	admin *client
	base  string
	fake  *fakegitlab.Server
	url   string
}

func newGitLabEnv(t *testing.T) *gitlabEnv {
	t.Helper()
	c, base := bootAdmin(t)
	gl := httptest.NewUnstartedServer(nil)
	gitlabURL := "http://" + gl.Listener.Addr().String()
	fake, err := fakegitlab.New(gitlabURL)
	if err != nil {
		t.Fatal(err)
	}
	fake.AddClient("cid", "a-client-secret", base+"/api/v1/auth/gitlab/callback")
	gl.Config.Handler = fake.Handler()
	gl.Start()
	t.Cleanup(gl.Close)
	if code, body := c.do("PATCH", "/api/v1/settings", map[string]any{
		"gitlab.url": gitlabURL, "gitlab.client_id": "cid", "gitlab.client_secret": "a-client-secret",
		"auth.gitlab_login_enabled": true,
	}); code != 200 {
		t.Fatalf("settings = %d %v", code, body)
	}
	return &gitlabEnv{t: t, admin: c, base: base, fake: fake, url: gitlabURL}
}

// signIn signs in as u through the fake GitLab and returns where the
// callback sends the browser.
func (e *gitlabEnv) signIn(u fakegitlab.User) string {
	e.t.Helper()
	e.fake.SetUser(u)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(target string, cookies ...*http.Cookie) *http.Response {
		req, err := http.NewRequestWithContext(e.t.Context(), "GET", target, nil)
		if err != nil {
			e.t.Fatal(err)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		resp, err := noFollow.Do(req)
		if err != nil {
			e.t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusFound {
			e.t.Fatalf("GET %s = %d", target, resp.StatusCode)
		}
		return resp
	}
	login := get(e.base + "/api/v1/auth/gitlab/login?return_to=%2F")
	authorize := get(login.Header.Get("Location"))
	back, err := url.Parse(authorize.Header.Get("Location"))
	if err != nil {
		e.t.Fatal(err)
	}
	return get(back.String(), login.Cookies()...).Header.Get("Location")
}

// user returns the account with the username, or nil.
func (e *gitlabEnv) user(username string) map[string]any {
	e.t.Helper()
	code, page := e.admin.do("GET", "/api/v1/users", nil)
	if code != 200 {
		e.t.Fatalf("users = %d %v", code, page)
	}
	items, _ := page["items"].([]any)
	for _, it := range items {
		if u, _ := it.(map[string]any); u["username"] == username {
			return u
		}
	}
	return nil
}

// failedSignIns counts the audited sign-ins refused with reason.
func (e *gitlabEnv) failedSignIns(reason string) int {
	e.t.Helper()
	code, page := e.admin.do("GET", "/api/v1/admin/audit?action=login.failed", nil)
	if code != 200 {
		e.t.Fatalf("audit = %d %v", code, page)
	}
	n := 0
	items, _ := page["items"].([]any)
	for _, it := range items {
		ev, _ := it.(map[string]any)
		if d, _ := ev["detail"].(map[string]any); d["reason"] == reason {
			n++
		}
	}
	return n
}

// TestIntegrationGitLabSignUpSwitch: with GitLab sign-up off, the default, a
// GitLab user nobody added is refused and audited, and no account is made;
// switched on, the next such user gets a viewer account; switched off
// again, the next one is refused. Each change applies without a restart.
func TestIntegrationGitLabSignUpSwitch(t *testing.T) {
	e := newGitLabEnv(t)
	carol := fakegitlab.User{ID: 21, Username: "carol", Name: "Carol", Email: "carol@example.com"}
	if got := e.signIn(carol); got != "/login?error=not_added" {
		t.Fatalf("sign-up off: %q", got)
	}
	if e.user("carol") != nil || e.failedSignIns("not_added") != 1 {
		t.Fatalf("refused sign-in: user %v, %d audited", e.user("carol"), e.failedSignIns("not_added"))
	}

	if code, body := e.admin.do("PATCH", "/api/v1/settings", map[string]any{"auth.gitlab_signup_enabled": true}); code != 200 {
		t.Fatalf("sign-up on = %d %v", code, body)
	}
	if got := e.signIn(carol); got != "/" {
		t.Fatalf("sign-up on: %q", got)
	}
	if u := e.user("carol"); u == nil || u["role"] != "viewer" || u["source"] != "gitlab" || u["pending"] != false {
		t.Fatalf("carol = %v", u)
	}

	if code, body := e.admin.do("PATCH", "/api/v1/settings", map[string]any{"auth.gitlab_signup_enabled": false}); code != 200 {
		t.Fatalf("sign-up off = %d %v", code, body)
	}
	dave := fakegitlab.User{ID: 22, Username: "dave"}
	if got := e.signIn(dave); got != "/login?error=not_added" || e.user("dave") != nil {
		t.Fatalf("sign-up off again: %q, %v", got, e.user("dave"))
	}
	// carol has an account now: she signs in whatever the switch says.
	if got := e.signIn(carol); got != "/" {
		t.Fatalf("carol again: %q", got)
	}
}

// TestIntegrationAddLocalUser adds a local account on the running server
// and signs in with its temporary password: two-factor enrolment and the
// password change come first. A reset password signs the account out.
func TestIntegrationAddLocalUser(t *testing.T) {
	admin, base := bootAdmin(t)
	code, created := admin.do("POST", "/api/v1/users", map[string]any{
		"source": "local", "username": "alice", "name": "Alice Example", "email": "alice@example.com",
	})
	user, _ := created["user"].(map[string]any)
	temp, _ := created["temporary_password"].(string)
	if code != 201 || user["role"] != "viewer" || user["pending"] != false || len(temp) != 20 {
		t.Fatalf("create = %d %v", code, created)
	}
	id := strconv.FormatInt(int64(user["id"].(float64)), 10)

	alice := &client{t: t, base: base}
	if code, body := alice.do("POST", "/api/v1/auth/local/login", map[string]string{"username": "alice", "password": temp}); code != 204 {
		t.Fatalf("sign-in = %d %v", code, body)
	}
	if code, me := alice.do("GET", "/api/v1/me", nil); code != 200 || me["must_change_password"] != true || me["mfa_enrolled"] != false {
		t.Fatalf("me = %d %v", code, me)
	}
	if code, body := alice.do("GET", "/api/v1/portfolio", nil); code != 403 || errCode(body) != "mfa_enrollment_required" {
		t.Fatalf("before enrolment = %d %v", code, body)
	}
	_, enr := alice.do("POST", "/api/v1/auth/mfa/enrollment", nil)
	otp, err := totp.GenerateCode(enr["secret"].(string), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if code, body := alice.do("POST", "/api/v1/auth/mfa/enrollment/confirm", map[string]string{"code": otp}); code != 200 {
		t.Fatalf("confirm = %d %v", code, body)
	}
	if code, body := alice.do("GET", "/api/v1/portfolio", nil); code != 403 || errCode(body) != "password_change_required" {
		t.Fatalf("before the password change = %d %v", code, body)
	}
	if code, body := alice.do("POST", "/api/v1/me/password", map[string]string{"current_password": temp, "new_password": "alice's own long password"}); code != 204 {
		t.Fatalf("password change = %d %v", code, body)
	}
	if code, body := alice.do("GET", "/api/v1/portfolio", nil); code != 200 {
		t.Fatalf("after the password change = %d %v", code, body)
	}

	// A reset gives a new temporary password and signs alice out.
	code, reset := admin.do("POST", "/api/v1/users/"+id+"/password", nil)
	temp2, _ := reset["temporary_password"].(string)
	if code != 200 || len(temp2) != 20 || temp2 == temp {
		t.Fatalf("reset = %d %v", code, reset)
	}
	if code, _ := alice.do("GET", "/api/v1/me", nil); code != 401 {
		t.Fatalf("alice still signed in: %d", code)
	}
	again := &client{t: t, base: base}
	if code, _ := again.do("POST", "/api/v1/auth/local/login", map[string]string{"username": "alice", "password": "alice's own long password"}); code != 401 {
		t.Fatalf("old password = %d", code)
	}
	if code, _ := again.do("POST", "/api/v1/auth/local/login", map[string]string{"username": "alice", "password": temp2}); code != 204 {
		t.Fatalf("new temporary password = %d", code)
	}

	// The name and e-mail, and the audit log, which never holds a password.
	if code, body := admin.do("PATCH", "/api/v1/users/"+id, map[string]any{"name": "Alice E.", "email": ""}); code != 200 || body["name"] != "Alice E." || body["email"] != "" {
		t.Fatalf("edit = %d %v", code, body)
	}
	code, page := admin.do("GET", "/api/v1/admin/audit", nil)
	raw, _ := json.Marshal(page)
	for _, want := range []string{"user.created", "user.password_reset", "user.updated"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("audit lacks %s", want)
		}
	}
	if code != 200 || strings.Contains(string(raw), temp) || strings.Contains(string(raw), temp2) {
		t.Fatalf("audit = %d, or holds a temporary password", code)
	}
	if code, body := admin.do("POST", "/api/v1/users", map[string]any{"source": "local", "username": "alice"}); code != 409 || errCode(body) != "username_taken" {
		t.Fatalf("duplicate = %d %v", code, body)
	}
}

// TestIntegrationAddGitLabUser: a GitLab user an administrator added is tied
// to the account at the first sign-in, in any letter case, and keeps the
// role the administrator chose, while GitLab sign-up is off.
func TestIntegrationAddGitLabUser(t *testing.T) {
	e := newGitLabEnv(t)
	code, created := e.admin.do("POST", "/api/v1/users", map[string]any{"source": "gitlab", "username": "Erin", "role": "admin"})
	if user, _ := created["user"].(map[string]any); code != 201 || user["pending"] != true || created["temporary_password"] != nil {
		t.Fatalf("add = %d %v", code, created)
	}
	if code, body := e.admin.do("POST", "/api/v1/users", map[string]any{"source": "gitlab", "username": "erin"}); code != 409 || errCode(body) != "username_taken" {
		t.Fatalf("duplicate = %d %v", code, body)
	}
	erin := fakegitlab.User{ID: 31, Username: "erin", Name: "Erin Example", Email: "erin@example.com"}
	if got := e.signIn(erin); got != "/" {
		t.Fatalf("sign-in = %q", got)
	}
	u := e.user("erin")
	if u == nil || u["pending"] != false || u["role"] != "admin" || u["name"] != "Erin Example" || u["last_login_at"] == nil {
		t.Fatalf("erin = %v", u)
	}
	// Someone else who takes the name later is not erin.
	if got := e.signIn(fakegitlab.User{ID: 32, Username: "erin"}); got != "/login?error=not_added" {
		t.Fatalf("another erin = %q", got)
	}
}
