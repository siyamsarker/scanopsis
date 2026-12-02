// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package store_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siyamsarker/scanopsis/internal/store"
	"github.com/siyamsarker/scanopsis/internal/store/storetest"
)

// pgCode returns the PostgreSQL error code of err, or "".
func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func addPending(t *testing.T, pool *pgxpool.Pool, issuer, username, role string) store.User {
	t.Helper()
	u, err := store.CreatePendingGitLabUser(context.Background(), pool, issuer, username, role)
	if err != nil {
		t.Fatalf("CreatePendingGitLabUser(%q): %v", username, err)
	}
	return u
}

func signIn(t *testing.T, pool *pgxpool.Pool, id int64, username string, signUp bool) (store.GitLabSignInResult, error) {
	t.Helper()
	return store.SignInGitLabUser(context.Background(), pool, store.GitLabSignIn{
		Issuer: testIssuer, UserID: id, Username: username,
		Name: "Name " + username, Email: username + "@example.com", SignUp: signUp,
		WaitingName: strings.ToLower(username),
	})
}

// TestPendingGitLabRows: the schema lets a GitLab row wait for its GitLab
// user ID, and keeps every rule it had: a local row never has one, one row
// per GitLab user, and one waiting row per GitLab instance and username in
// any letter case.
func TestPendingGitLabRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := storetest.New(t)
	exec := func(sql string, args ...any) error {
		_, err := pool.Exec(ctx, sql, args...)
		return err
	}
	if err := exec(`INSERT INTO users (source, gitlab_issuer, username, role) VALUES ('gitlab', $1, 'bob', 'viewer')`, testIssuer); err != nil {
		t.Fatalf("pending row: %v", err)
	}
	for name, c := range map[string]struct {
		sql  string
		args []any
		code string
	}{
		"local row with a GitLab user ID": {`INSERT INTO users (source, username, role, password_hash, gitlab_user_id) VALUES ('local', 'x', 'viewer', 'h', 3)`, nil, "23514"},
		"GitLab row without an instance":  {`INSERT INTO users (source, username, role) VALUES ('gitlab', 'carol', 'viewer')`, nil, "23514"},
		"second waiting row, other case":  {`INSERT INTO users (source, gitlab_issuer, username, role) VALUES ('gitlab', $1, 'BOB', 'admin')`, []any{testIssuer}, "23505"},
		"second row of one GitLab user": {`INSERT INTO users (source, gitlab_issuer, gitlab_user_id, username, role) VALUES ('gitlab', $1, 9, 'x', 'viewer'), ('gitlab', $1, 9, 'y', 'viewer')`,
			[]any{testIssuer}, "23505"},
	} {
		if err := exec(c.sql, c.args...); pgCode(err) != c.code {
			t.Errorf("%s: %v, want code %s", name, err, c.code)
		}
	}
	// The same name on another GitLab instance is another person.
	if err := exec(`INSERT INTO users (source, gitlab_issuer, username, role) VALUES ('gitlab', 'https://other.example.com', 'bob', 'viewer')`); err != nil {
		t.Fatalf("other instance: %v", err)
	}
}

// TestMigration00017Down removes the waiting GitLab rows, which the older
// schema cannot hold, and keeps every other row.
func TestMigration00017Down(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, p := atVersion(t, 17)
	q := store.New(pool)
	ada := upsert(t, q, 5, "ada")
	addPending(t, pool, testIssuer, "bob", store.RoleAdmin)
	if _, err := p.DownTo(ctx, 16); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := count(t, pool, "SELECT count(*) FROM users"); n != 1 || count(t, pool, "SELECT count(*) FROM users WHERE id = $1", ada.ID) != 1 {
		t.Fatalf("%d rows after down", n)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (source, gitlab_issuer, username, role) VALUES ('gitlab', $1, 'bob', 'viewer')`, testIssuer); pgCode(err) != "23514" {
		t.Fatalf("a waiting row after down: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// TestCountsIgnoreWaitingAdmins: a GitLab administrator who has not signed
// in yet may never match anyone, so neither the setup page nor the
// administrator checks count them.
func TestCountsIgnoreWaitingAdmins(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := storetest.New(t)
	q := store.New(pool)
	pending := addPending(t, pool, testIssuer, "bob", store.RoleAdmin)
	if n, err := q.CountAdmins(ctx); err != nil || n != 0 {
		t.Fatalf("CountAdmins = %d, %v; want 0", n, err)
	}
	root := mustLocal(t, q, "root", store.RoleAdmin)
	if n, err := q.CountAdmins(ctx); err != nil || n != 1 {
		t.Fatalf("CountAdmins = %d, %v; want 1", n, err)
	}
	failing := func(context.Context, *store.Queries) (store.SignInMethods, error) {
		return store.SignInMethods{}, errors.New("the methods were asked")
	}
	// root is the last administrator: the waiting one does not count.
	if _, err := store.SetUserDisabled(ctx, pool, root.ID, true, bothOn, nil); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("disable root: %v, want ErrLastAdmin", err)
	}
	// Changing the waiting administrator is never refused, and needs no methods.
	if _, err := store.UpdateUser(ctx, pool, pending.ID, roleChange(store.RoleViewer), failing); err != nil {
		t.Fatalf("demote: %v", err)
	}
	if _, err := store.UpdateUser(ctx, pool, pending.ID, roleChange(store.RoleAdmin), failing); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if _, err := store.SetUserDisabled(ctx, pool, pending.ID, true, failing, nil); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := store.DeleteUser(ctx, pool, pending.ID, failing, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

// TestCreatePendingGitLabUser refuses a username the GitLab instance already
// has in Scanopsis, waiting or signed in, in any letter case.
func TestCreatePendingGitLabUser(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	q := store.New(pool)
	upsert(t, q, 5, "ada")
	bob := addPending(t, pool, testIssuer, "Bob", store.RoleAdmin)
	if !bob.Pending() || bob.Source != "gitlab" || bob.Role != store.RoleAdmin || bob.GitlabIssuer.String != testIssuer || bob.Username != "Bob" {
		t.Fatalf("pending row = %+v", bob)
	}
	for _, name := range []string{"bob", "BOB", "ada", "ADA"} {
		if _, err := store.CreatePendingGitLabUser(context.Background(), pool, testIssuer, name, store.RoleViewer); !errors.Is(err, store.ErrUsernameTaken) {
			t.Errorf("%s: %v, want ErrUsernameTaken", name, err)
		}
	}
	addPending(t, pool, "https://other.example.com", "bob", store.RoleViewer)
}

// TestSignInGitLabUser covers the first and later sign-ins of a GitLab user.
func TestSignInGitLabUser(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("signed in before", func(t *testing.T) {
		t.Parallel()
		pool := storetest.New(t)
		q := store.New(pool)
		ada := upsert(t, q, 5, "ada")
		if _, err := q.SetUserRole(ctx, store.SetUserRoleParams{ID: ada.ID, Role: store.RoleAdmin}); err != nil {
			t.Fatal(err)
		}
		r, err := signIn(t, pool, 5, "ada.l", false)
		if err != nil || r.User.ID != ada.ID || r.User.Username != "ada.l" || r.User.Role != store.RoleAdmin || r.Bound || r.Created || !r.User.LastLoginAt.Valid {
			t.Fatalf("result %+v, %v", r, err)
		}
	})

	t.Run("added by an administrator", func(t *testing.T) {
		t.Parallel()
		pool := storetest.New(t)
		bob := addPending(t, pool, testIssuer, "Bob", store.RoleAdmin)
		r, err := signIn(t, pool, 7, "bob", false)
		if err != nil || !r.Bound || r.Created || r.User.ID != bob.ID {
			t.Fatalf("result %+v, %v", r, err)
		}
		u := r.User
		if u.Pending() || u.GitlabUserID.Int64 != 7 || u.Username != "bob" || u.Name != "Name bob" || u.Email != "bob@example.com" ||
			u.Role != store.RoleAdmin || !u.LastLoginAt.Valid {
			t.Fatalf("bound row = %+v", u)
		}
		// Tied for good: the next sign-in finds it by the GitLab user ID.
		if r, err := signIn(t, pool, 7, "robert", false); err != nil || r.User.ID != bob.ID || r.Bound {
			t.Fatalf("second sign-in %+v, %v", r, err)
		}
		// Another GitLab user who now has the old name is someone else.
		if _, err := signIn(t, pool, 8, "bob", false); !errors.Is(err, store.ErrNotAdded) {
			t.Fatalf("other user: %v, want ErrNotAdded", err)
		}
	})

	t.Run("no waiting name", func(t *testing.T) {
		t.Parallel()
		pool := storetest.New(t)
		kate := addPending(t, pool, testIssuer, "kate", store.RoleAdmin)
		// A username outside the rule, which would fold to the waiting name
		// in the database, matches nothing: refused without sign-up, a new
		// viewer with it, and the entry keeps waiting either way.
		in := store.GitLabSignIn{Issuer: testIssuer, UserID: 21, Username: "\u212Aate"}
		if _, err := store.SignInGitLabUser(ctx, pool, in); !errors.Is(err, store.ErrNotAdded) {
			t.Fatalf("sign-up off: %v, want ErrNotAdded", err)
		}
		in.SignUp = true
		r, err := store.SignInGitLabUser(ctx, pool, in)
		if err != nil || !r.Created || r.Bound || r.User.ID == kate.ID || r.User.Role != store.RoleViewer {
			t.Fatalf("sign-up on: %+v, %v", r, err)
		}
		if n := count(t, pool, "SELECT count(*) FROM users WHERE id = $1 AND gitlab_user_id IS NULL", kate.ID); n != 1 {
			t.Fatalf("waiting entry changed (%d)", n)
		}
		// A known user is found by the ID whatever the username is.
		in.Username = "\u212Aate2"
		if r, err := store.SignInGitLabUser(ctx, pool, in); err != nil || r.Created || r.Bound {
			t.Fatalf("known user: %+v, %v", r, err)
		}
	})

	t.Run("sign-up", func(t *testing.T) {
		t.Parallel()
		pool := storetest.New(t)
		if _, err := signIn(t, pool, 9, "carol", false); !errors.Is(err, store.ErrNotAdded) {
			t.Fatalf("sign-up off: %v, want ErrNotAdded", err)
		}
		if n := count(t, pool, "SELECT count(*) FROM users"); n != 0 {
			t.Fatalf("%d rows after a refusal", n)
		}
		r, err := signIn(t, pool, 9, "carol", true)
		if err != nil || !r.Created || r.Bound || r.User.Role != store.RoleViewer || r.User.GitlabUserID.Int64 != 9 {
			t.Fatalf("sign-up on: %+v, %v", r, err)
		}
	})

	t.Run("disabled while waiting", func(t *testing.T) {
		t.Parallel()
		pool := storetest.New(t)
		dan := addPending(t, pool, testIssuer, "dan", store.RoleViewer)
		if _, err := store.SetUserDisabled(ctx, pool, dan.ID, true, bothOn, nil); err != nil {
			t.Fatal(err)
		}
		// The sign-in is refused as disabled, and the entry keeps waiting:
		// disabling it holds it until an administrator decides.
		r, err := signIn(t, pool, 11, "dan", true)
		if err != nil || r.Bound || r.Created || r.User.ID != dan.ID || !r.User.DisabledAt.Valid || r.User.LastLoginAt.Valid {
			t.Fatalf("result %+v, %v", r, err)
		}
		if n := count(t, pool, "SELECT count(*) FROM users WHERE id = $1 AND gitlab_user_id IS NULL AND last_login_at IS NULL", dan.ID); n != 1 {
			t.Fatal("the disabled entry was tied to the GitLab user")
		}
		if n := count(t, pool, "SELECT count(*) FROM users"); n != 1 {
			t.Fatalf("%d rows: sign-up made an account for the name", n)
		}
		// Enabled again, the next sign-in ties it.
		if _, err := store.SetUserDisabled(ctx, pool, dan.ID, false, bothOn, nil); err != nil {
			t.Fatal(err)
		}
		if r, err := signIn(t, pool, 11, "dan", false); err != nil || !r.Bound || r.User.GitlabUserID.Int64 != 11 {
			t.Fatalf("after enabling: %+v, %v", r, err)
		}
	})

	t.Run("renamed onto a waiting name", func(t *testing.T) {
		t.Parallel()
		pool := storetest.New(t)
		q := store.New(pool)
		ada := upsert(t, q, 5, "ada")
		erin := addPending(t, pool, testIssuer, "erin", store.RoleAdmin)
		// ada renamed herself erin in GitLab: she already has an account,
		// which keeps its role. The row an administrator added for erin is
		// kept but paused (disabled): a renamed user can neither take its
		// role nor remove it, and a later holder of the name cannot get it
		// until an administrator checked and enabled it again.
		r, err := signIn(t, pool, 5, "Erin", false)
		if err != nil || r.User.ID != ada.ID || r.User.Username != "Erin" || r.User.Role != store.RoleViewer || r.Bound ||
			r.Paused == nil || r.Paused.ID != erin.ID {
			t.Fatalf("result %+v, %v", r, err)
		}
		if n := count(t, pool, "SELECT count(*) FROM users WHERE id = $1 AND gitlab_user_id IS NULL AND role = 'admin' AND disabled_at IS NOT NULL", erin.ID); n != 1 {
			t.Fatal("the waiting row was not kept and paused")
		}
		// A paused row is paused once, not again at every sign-in.
		if r, err := signIn(t, pool, 5, "Erin", false); err != nil || r.Paused != nil {
			t.Fatalf("second sign-in: %+v, %v", r, err)
		}
		// ada gives the name up; the next GitLab user with it is refused
		// as long as the row is paused, and nothing is tied.
		if _, err := signIn(t, pool, 5, "ada", false); err != nil {
			t.Fatal(err)
		}
		if r, err := signIn(t, pool, 13, "erin", false); err != nil || r.Bound || r.User.ID != erin.ID || !r.User.DisabledAt.Valid {
			t.Fatalf("sign-in while paused: %+v, %v", r, err)
		}
		// An administrator enables it again; then the next sign-in ties it.
		if _, err := store.SetUserDisabled(ctx, pool, erin.ID, false, bothOn, nil); err != nil {
			t.Fatal(err)
		}
		if r, err := signIn(t, pool, 13, "erin", false); err != nil || !r.Bound || r.User.ID != erin.ID || r.User.Role != store.RoleAdmin {
			t.Fatalf("bind after enabling: %+v, %v", r, err)
		}
	})

	t.Run("other instance", func(t *testing.T) {
		t.Parallel()
		pool := storetest.New(t)
		addPending(t, pool, "https://other.example.com", "fay", store.RoleAdmin)
		if _, err := signIn(t, pool, 12, "fay", false); !errors.Is(err, store.ErrNotAdded) {
			t.Fatalf("%v, want ErrNotAdded", err)
		}
	})
}

// TestSignInGitLabUserConcurrently: first sign-ins of one waiting user at
// the same time tie one row, once.
func TestSignInGitLabUserConcurrently(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	gus := addPending(t, pool, testIssuer, "gus", store.RoleViewer)
	const n = 8
	results := make([]store.GitLabSignInResult, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			results[i], errs[i] = store.SignInGitLabUser(context.Background(), pool, store.GitLabSignIn{
				Issuer: testIssuer, UserID: 13, Username: "gus", WaitingName: "gus", SignUp: true,
			})
		})
	}
	wg.Wait()
	bound := 0
	for i := range n {
		if errs[i] != nil || results[i].User.ID != gus.ID || results[i].Created {
			t.Fatalf("sign-in %d: %+v, %v", i, results[i], errs[i])
		}
		if results[i].Bound {
			bound++
		}
	}
	if bound != 1 || count(t, pool, "SELECT count(*) FROM users") != 1 {
		t.Fatalf("bound %d times, %d rows", bound, count(t, pool, "SELECT count(*) FROM users"))
	}
}

// TestCreateLocalUserAndPassword: a new local account must change its
// temporary password, a duplicate name is refused, and a password reset
// signs the account out everywhere.
func TestCreateLocalUserAndPassword(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := storetest.New(t)
	q := store.New(pool)
	alice, err := store.CreateLocalUser(ctx, pool, store.CreateLocalUserParams{
		Username: "alice", Role: store.RoleViewer, PasswordHash: text("h1"), Name: "Alice", Email: "alice@example.com", MustChangePassword: true,
	})
	if err != nil || !alice.MustChangePassword || alice.Name != "Alice" || alice.Email != "alice@example.com" || alice.Pending() {
		t.Fatalf("created %+v, %v", alice, err)
	}
	if _, err := store.CreateLocalUser(ctx, pool, store.CreateLocalUserParams{Username: "alice", Role: store.RoleAdmin, PasswordHash: text("h2")}); !errors.Is(err, store.ErrUsernameTaken) {
		t.Fatalf("duplicate: %v", err)
	}

	addSessionAndCodes(t, pool, alice.ID)
	if _, err := q.RecordMFAFailure(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	u, err := store.ResetPassword(ctx, pool, alice.ID, "h4")
	if err != nil || u.PasswordHash.String != "h4" || !u.MustChangePassword || u.MfaFailedAttempts != 0 {
		t.Fatalf("reset %+v, %v", u, err)
	}
	if n := count(t, pool, "SELECT count(*) FROM sessions WHERE user_id = $1", alice.ID); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
	ada := upsert(t, q, 5, "ada")
	for _, id := range []int64{ada.ID, 999} {
		if _, err := store.ResetPassword(ctx, pool, id, "h5"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("reset %d: %v, want ErrNotFound", id, err)
		}
	}
}

// TestUpdateUserProfile changes the name and e-mail of local accounts only.
func TestUpdateUserProfile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := storetest.New(t)
	q := store.New(pool)
	root := mustLocal(t, q, "root", store.RoleAdmin)
	u, err := store.UpdateUser(ctx, pool, root.ID, store.UserChange{Profile: &store.Profile{Name: "Root User", Email: "root@example.com"}}, bothOn)
	if err != nil || u.Name != "Root User" || u.Email != "root@example.com" {
		t.Fatalf("%+v, %v", u, err)
	}
	ada := upsert(t, q, 5, "ada")
	if _, err := store.UpdateUser(ctx, pool, ada.ID, store.UserChange{Profile: &store.Profile{Name: "x"}}, bothOn); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("gitlab: %v, want ErrNotFound", err)
	}
}

// TestUpdateUserIsAtomic applies a role, an access and a profile change in
// one transaction: when one part fails, none is saved.
func TestUpdateUserIsAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, root, ada := rootAndAda(t)
	q := store.New(pool)
	viewer, yes := store.RoleViewer, true
	profile := &store.Profile{Name: "Ada L.", Email: "ada@example.org"}

	// A GitLab user has no profile to change: the demotion goes too.
	if _, err := store.UpdateUser(ctx, pool, ada.ID, store.UserChange{Role: &viewer, Profile: profile}, bothOn); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("gitlab profile: %v, want ErrNotFound", err)
	}
	if u, _ := q.GetUser(ctx, ada.ID); u.Role != store.RoleAdmin || u.Name != ada.Name {
		t.Fatalf("a part was saved: %+v", u)
	}
	// A refused check saves the profile neither.
	if _, err := store.UpdateUser(ctx, pool, root.ID, store.UserChange{Disabled: &yes, Profile: profile}, localOnly); !errors.Is(err, store.ErrNoAdminCanSignIn) {
		t.Fatalf("refused: %v", err)
	}
	if u, _ := q.GetUser(ctx, root.ID); u.Name != "" || u.DisabledAt.Valid {
		t.Fatalf("a part was saved: %+v", u)
	}
	// All parts together.
	addSessionAndCodes(t, pool, root.ID)
	u, err := store.UpdateUser(ctx, pool, root.ID, store.UserChange{Role: &viewer, Disabled: &yes, Profile: profile}, bothOn)
	if err != nil || u.Role != store.RoleViewer || !u.DisabledAt.Valid || u.Name != "Ada L." || u.Email != "ada@example.org" {
		t.Fatalf("%+v, %v", u, err)
	}
	if n := count(t, pool, "SELECT count(*) FROM sessions WHERE user_id = $1", root.ID); n != 0 {
		t.Fatalf("%d sessions left after disabling", n)
	}
	if _, err := store.UpdateUser(ctx, pool, 999, store.UserChange{Role: &viewer}, bothOn); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
}
