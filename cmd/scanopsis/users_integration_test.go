// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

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
	if u := e.user("carol"); u == nil || u["role"] != "viewer" || u["source"] != "gitlab" {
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
