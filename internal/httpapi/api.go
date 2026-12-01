// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/siyamsarker/scanopsis/internal/audit"
	"github.com/siyamsarker/scanopsis/internal/auth"
	"github.com/siyamsarker/scanopsis/internal/store"
)

const (
	defaultLimit = 50
	maxLimit     = 200
	maxPatchBody = 8 << 10
	readyTimeout = 2 * time.Second
)

type apiError struct {
	Error apiErrorBody `json:"error"`
}

type apiErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type healthBody struct {
	Status   string `json:"status"`
	Server   string `json:"server"`
	Database string `json:"database"`
}

type userJSON struct {
	ID          int64      `json:"id"`
	Source      string     `json:"source"`
	Username    string     `json:"username"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Role        string     `json:"role"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
	DisabledAt  *time.Time `json:"disabled_at"`
	// MFAEnrolled reports a confirmed TOTP enrolment.
	MFAEnrolled bool `json:"mfa_enrolled"`
	// Pending marks a GitLab user an administrator added who has not
	// signed in yet.
	Pending bool `json:"pending"`
}

type meJSON struct {
	userJSON
	MFAVerified        bool `json:"mfa_verified"`
	MustChangePassword bool `json:"must_change_password"`
}

type userPage struct {
	Items     []userJSON `json:"items"`
	NextAfter *int64     `json:"next_after"`
}

func toUser(u store.User) userJSON {
	out := userJSON{
		ID: u.ID, Source: u.Source, Username: u.Username, Name: u.Name, Email: u.Email,
		Role: u.Role, CreatedAt: u.CreatedAt.Time, MFAEnrolled: u.TotpEnabledAt.Valid, Pending: u.Pending(),
	}
	if u.LastLoginAt.Valid {
		t := u.LastLoginAt.Time
		out.LastLoginAt = &t
	}
	if u.DisabledAt.Valid {
		t := u.DisabledAt.Time
		out.DisabledAt = &t
	}
	return out
}

// writeJSON writes v as JSON. API responses can carry user data and depend
// on the session, so no browser or proxy may store them.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, apiError{apiErrorBody{Code: code, Message: message}})
}

// WriteJSON writes v as a JSON response with Cache-Control: no-store. Feature
// packages use it so that every API response has the same form.
func WriteJSON(w http.ResponseWriter, status int, v any) { writeJSON(w, status, v) }

// WriteError writes the API's standard error body {"error":{"code","message"}}.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	writeError(w, status, code, message)
}

func (s *server) internalError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	s.Log.ErrorContext(r.Context(), msg, "error", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "Something went wrong. Try again later.")
}

// healthz is the one health check: the server answers, and the database
// can be reached over a connection of its own, so it answers while requests
// wait for the pool. 503 names the part that fails, never the error.
func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()
	err := s.ready.check(ctx, func(ctx context.Context) error {
		err := s.DB.Ping(ctx)
		if err != nil {
			s.Log.ErrorContext(ctx, "health check: database unreachable", "error", err)
		}
		return err
	})
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, healthBody{Status: "fail", Server: "ok", Database: "unreachable"})
		return
	}
	writeJSON(w, http.StatusOK, healthBody{Status: "ok", Server: "ok", Database: "ok"})
}

// readyzRemoved answers the address of the separate readiness check that
// /healthz replaced. Without it the path would reach the web interface,
// which answers 200, and a monitor would never see a failure.
func (s *server) readyzRemoved(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "/readyz was removed. Use /healthz, which checks the server and the database.")
}

func (s *server) version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Build)
}

// updatesBody is the answer of GET /api/v1/updates.
type updatesBody struct {
	Enabled   bool       `json:"enabled"`
	Current   string     `json:"current"`
	Latest    string     `json:"latest"`
	Available bool       `json:"available"`
	CheckedAt *time.Time `json:"checked_at"`
	Error     string     `json:"error"`
	NotesURL  string     `json:"notes_url"`
	Command   string     `json:"command"`
}

// updates reports what the check for new versions found.
func (s *server) updates(w http.ResponseWriter, r *http.Request) {
	if s.Updates == nil {
		NotEnabled("The update check").ServeHTTP(w, r)
		return
	}
	st := s.Updates()
	writeJSON(w, http.StatusOK, updatesBody{
		Enabled: st.Enabled, Current: st.Current, Latest: st.Latest, Available: st.Available,
		CheckedAt: st.CheckedAt, Error: st.Error, NotesURL: st.NotesURL(), Command: st.Command(),
	})
}

func (s *server) authMethods(w http.ResponseWriter, _ *http.Request) {
	gitlab, local := s.GitLabLogin != nil, s.LocalLogin != nil
	if s.Methods != nil {
		gitlab, local = s.Methods()
	}
	writeJSON(w, http.StatusOK, map[string]bool{"gitlab": gitlab, "local": local})
}

// NotEnabled answers 404 not_enabled, naming the feature. Handlers that can
// be switched off at run time use it when they are off.
func NotEnabled(what string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_enabled", what+" is not enabled on this server.")
	})
}

// optional delegates to h, or answers 404 not_enabled when h is nil.
func (s *server) optional(h http.Handler, what string) http.Handler {
	if h != nil {
		return h
	}
	return NotEnabled(what)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	// Logging out must work even if the session cannot be read, so errors
	// other than "no session" are logged and otherwise ignored.
	actor := ""
	p, err := s.Sessions.Authenticate(r)
	switch {
	case err == nil && p != nil:
		actor = p.Source + ":" + p.Username
	case err != nil && !errors.Is(err, auth.ErrNoSession):
		s.Log.ErrorContext(r.Context(), "cannot check session on logout", "error", err)
	}
	if err := s.Sessions.End(w, r); err != nil {
		s.internalError(w, r, "cannot end session", err)
		return
	}
	if actor != "" {
		s.Audit.Record(r.Context(), actor, audit.ActionLogout, nil)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	u, err := s.Users.GetUser(r.Context(), p.UserID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
	case err != nil:
		s.internalError(w, r, "cannot load user", err)
	default:
		user := toUser(u)
		// The session's view of the enrolment decides the next step, as everywhere else.
		user.MFAEnrolled = p.MFAEnrolled
		writeJSON(w, http.StatusOK, meJSON{
			userJSON: user, MFAVerified: p.MFAVerified, MustChangePassword: p.MustChangePassword,
		})
	}
}

func (s *server) listUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	after, limit := int64(0), int64(defaultLimit)
	var err error
	if v := q.Get("after"); v != "" {
		if after, err = strconv.ParseInt(v, 10, 64); err != nil || after < 0 {
			writeError(w, http.StatusBadRequest, "invalid_parameter", "after must be an integer of 0 or more.")
			return
		}
	}
	if v := q.Get("limit"); v != "" {
		if limit, err = strconv.ParseInt(v, 10, 64); err != nil || limit < 1 || limit > maxLimit {
			writeError(w, http.StatusBadRequest, "invalid_parameter", fmt.Sprintf("limit must be an integer from 1 to %d.", maxLimit))
			return
		}
	}
	rows, err := s.Users.ListUsers(r.Context(), store.ListUsersParams{AfterID: after, MaxRows: int32(limit) + 1}) //nolint:gosec // limit <= maxLimit.
	if err != nil {
		s.internalError(w, r, "cannot list users", err)
		return
	}
	page := userPage{Items: []userJSON{}}
	if int64(len(rows)) > limit {
		rows = rows[:limit]
		next := rows[len(rows)-1].ID
		page.NextAfter = &next
	}
	for _, u := range rows {
		page.Items = append(page.Items, toUser(u))
	}
	writeJSON(w, http.StatusOK, page)
}

// userID reads the {id} path value, answering 400 itself when it is not a
// positive integer.
func userID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "The user id must be a positive integer.")
		return 0, false
	}
	return id, true
}

func actorName(r *http.Request) (*auth.Principal, string) {
	p, _ := auth.PrincipalFrom(r.Context())
	return p, p.Source + ":" + p.Username
}

// decodeStrict reads one JSON object of at most maxPatchBody bytes into v,
// refusing unknown fields and anything after the object.
func decodeStrict(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPatchBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if extra := dec.Decode(&struct{}{}); !errors.Is(extra, io.EOF) {
		return errors.New("trailing data")
	}
	return nil
}

func validRole(role string) bool { return role == store.RoleAdmin || role == store.RoleViewer }

func (s *server) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	var body struct {
		Role     *string `json:"role"`
		Disabled *bool   `json:"disabled"`
		Name     *string `json:"name"`
		Email    *string `json:"email"`
	}
	err := decodeStrict(w, r, &body)
	if err != nil || (body.Role == nil && body.Disabled == nil && body.Name == nil && body.Email == nil) ||
		(body.Role != nil && !validRole(*body.Role)) {
		writeError(w, http.StatusBadRequest, "invalid_request",
			`The body must be a JSON object with "role" ("admin" or "viewer"), "disabled" (true or false), `+
				`"name" or "email" (strings, local accounts only), or several of them.`)
		return
	}
	actor, name := actorName(r)
	if body.Disabled != nil && *body.Disabled && actor.UserID == id {
		writeError(w, http.StatusConflict, "own_account", "You cannot disable your own account. Ask another administrator.")
		return
	}

	before, err := s.Users.GetUser(r.Context(), id)
	if err != nil {
		s.userError(w, r, err)
		return
	}
	// The name and e-mail are checked before anything is saved.
	profile := body.Name != nil || body.Email != nil
	newName, newEmail := before.Name, before.Email
	if profile {
		if before.Source != auth.SourceLocal {
			writeError(w, http.StatusBadRequest, "gitlab_account", "GitLab provides the name and e-mail address of a GitLab user.")
			return
		}
		if body.Name != nil {
			newName = *body.Name
		}
		if body.Email != nil {
			newEmail = *body.Email
		}
		var msg string
		if newName, newEmail, msg = auth.CleanProfile(newName, newEmail); msg != "" {
			writeError(w, http.StatusBadRequest, "invalid_request", msg)
			return
		}
	}
	change := store.UserChange{Role: body.Role, Disabled: body.Disabled}
	profileChanged := profile && (newName != before.Name || newEmail != before.Email)
	if profileChanged {
		change.Profile = &store.Profile{Name: newName, Email: newEmail}
	}
	updated := before
	if change.Role != nil || change.Disabled != nil || change.Profile != nil {
		if updated, err = s.Users.UpdateUser(r.Context(), id, change); err != nil {
			s.userError(w, r, err)
			return
		}
	}
	if body.Role != nil {
		s.Audit.Record(r.Context(), name, audit.ActionRoleChanged, map[string]any{
			"user_id": updated.ID, "username": updated.Username, "from": before.Role, "to": updated.Role,
		})
	}
	if body.Disabled != nil {
		action := audit.ActionUserEnabled
		if *body.Disabled {
			action = audit.ActionUserDisabled
		}
		s.Audit.Record(r.Context(), name, action, map[string]any{
			"user_id": updated.ID, "username": updated.Username, "source": updated.Source,
		})
	}
	if profileChanged {
		var changes []map[string]any
		if newName != before.Name {
			changes = append(changes, map[string]any{"field": "name", "from": before.Name, "to": newName})
		}
		if newEmail != before.Email {
			changes = append(changes, map[string]any{"field": "email", "from": before.Email, "to": newEmail})
		}
		s.Audit.Record(r.Context(), name, audit.ActionUserUpdated, map[string]any{
			"user_id": updated.ID, "username": updated.Username, "source": updated.Source, "changes": changes,
		})
	}
	writeJSON(w, http.StatusOK, toUser(updated))
}

// withPassword is a user with a temporary password, which is in this
// response only: it is never stored, logged or audited.
type withPassword struct {
	User              userJSON `json:"user"`
	TemporaryPassword *string  `json:"temporary_password"`
}

// tempPassword returns a new temporary password and its hash, answering
// the request itself on failure.
func (s *server) tempPassword(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	temp, err := auth.TempPassword()
	if err != nil {
		s.internalError(w, r, "cannot generate a temporary password", err)
		return "", "", false
	}
	hash, err := auth.HashPassword(r.Context(), temp)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		writeError(w, http.StatusServiceUnavailable, "busy", "The server is busy. Try again in a moment.")
		return "", "", false
	}
	if err != nil {
		s.internalError(w, r, "cannot hash a temporary password", err)
		return "", "", false
	}
	return temp, hash, true
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source   *string `json:"source"`
		Username *string `json:"username"`
		Role     *string `json:"role"`
		Name     *string `json:"name"`
		Email    *string `json:"email"`
	}
	err := decodeStrict(w, r, &body)
	if err != nil || body.Source == nil || (*body.Source != auth.SourceLocal && *body.Source != auth.SourceGitLab) ||
		body.Username == nil || (body.Role != nil && !validRole(*body.Role)) {
		writeError(w, http.StatusBadRequest, "invalid_request",
			`The body must be a JSON object with "source" ("local" or "gitlab"), "username", and optionally `+
				`"role" ("admin" or "viewer", viewer by default) and, for a local account, "name" and "email".`)
		return
	}
	username, role := *body.Username, store.RoleViewer
	if body.Role != nil {
		role = *body.Role
	}
	// A local username follows the setup page; a GitLab username what
	// GitLab allows.
	check := auth.CheckUsername
	if *body.Source == auth.SourceGitLab {
		check = auth.CheckGitLabUsername
	}
	if msg := check(username); msg != "" {
		writeError(w, http.StatusBadRequest, "invalid_request", msg)
		return
	}
	_, actor := actorName(r)
	var (
		user store.User
		temp *string
	)
	if *body.Source == auth.SourceGitLab {
		if body.Name != nil || body.Email != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "GitLab provides the name and e-mail address of a GitLab user. Leave them out.")
			return
		}
		user, err = s.Users.CreateGitLabUser(r.Context(), username, role)
		switch {
		case errors.Is(err, ErrNoGitLabURL):
			writeError(w, http.StatusConflict, "gitlab_not_configured", "Save the GitLab URL on the Settings page before adding GitLab users.")
			return
		case errors.Is(err, store.ErrUsernameTaken):
			writeError(w, http.StatusConflict, "username_taken", fmt.Sprintf("A GitLab user named %q was already added or has signed in.", username))
			return
		case err != nil:
			s.internalError(w, r, "cannot add a GitLab user", err)
			return
		}
	} else {
		var name, email, msg string
		if body.Name != nil {
			name = *body.Name
		}
		if body.Email != nil {
			email = *body.Email
		}
		if name, email, msg = auth.CleanProfile(name, email); msg != "" {
			writeError(w, http.StatusBadRequest, "invalid_request", msg)
			return
		}
		password, hash, ok := s.tempPassword(w, r)
		if !ok {
			return
		}
		user, err = s.Users.CreateLocalUser(r.Context(), store.CreateLocalUserParams{
			Username: username, Role: role, Name: name, Email: email,
			PasswordHash: pgtype.Text{String: hash, Valid: true}, MustChangePassword: true,
		})
		switch {
		case errors.Is(err, store.ErrUsernameTaken):
			writeError(w, http.StatusConflict, "username_taken", fmt.Sprintf("A local account named %q already exists.", username))
			return
		case err != nil:
			s.internalError(w, r, "cannot create a local account", err)
			return
		}
		temp = &password
	}
	s.Audit.Record(r.Context(), actor, audit.ActionUserCreated, map[string]any{
		"user_id": user.ID, "username": user.Username, "source": user.Source, "role": user.Role,
	})
	writeJSON(w, http.StatusCreated, withPassword{User: toUser(user), TemporaryPassword: temp})
}

func (s *server) resetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	actor, name := actorName(r)
	if actor.UserID == id {
		writeError(w, http.StatusConflict, "own_account", "You cannot reset your own password. Ask another administrator, or run reset-password on the server.")
		return
	}
	u, err := s.Users.GetUser(r.Context(), id)
	if err != nil {
		s.userError(w, r, err)
		return
	}
	if u.Source != auth.SourceLocal {
		writeError(w, http.StatusBadRequest, "gitlab_account", "GitLab users sign in with GitLab and have no password in Scanopsis.")
		return
	}
	temp, hash, ok := s.tempPassword(w, r)
	if !ok {
		return
	}
	if u, err = s.Users.ResetPassword(r.Context(), id, hash); err != nil {
		s.userError(w, r, err)
		return
	}
	s.Audit.Record(r.Context(), name, audit.ActionPasswordReset, map[string]any{"user_id": u.ID, "username": u.Username})
	writeJSON(w, http.StatusOK, withPassword{User: toUser(u), TemporaryPassword: &temp})
}

func (s *server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	actor, name := actorName(r)
	if actor.UserID == id {
		writeError(w, http.StatusConflict, "own_account", "You cannot delete your own account. Ask another administrator.")
		return
	}
	deleted, err := s.Users.DeleteUser(r.Context(), id)
	if err != nil {
		s.userError(w, r, err)
		return
	}
	s.Audit.Record(r.Context(), name, audit.ActionUserDeleted, map[string]any{
		"user_id": deleted.ID, "username": deleted.Username, "source": deleted.Source,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) resetMFA(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	u, err := s.Users.GetUser(r.Context(), id)
	if err != nil {
		s.userError(w, r, err)
		return
	}
	if err := s.Users.ResetMFA(r.Context(), id); err != nil {
		s.userError(w, r, err)
		return
	}
	actor, _ := auth.PrincipalFrom(r.Context())
	s.Audit.Record(r.Context(), actor.Source+":"+actor.Username, audit.ActionMFAReset, map[string]any{
		"user_id": u.ID, "username": u.Username,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) userError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "No such user.")
	case errors.Is(err, store.ErrLastAdmin):
		writeError(w, http.StatusConflict, "last_admin", "At least one enabled administrator must remain. Promote or enable another administrator first.")
	case errors.Is(err, store.ErrNoAdminCanSignIn):
		writeError(w, http.StatusConflict, "no_admin_can_sign_in", "No administrator could sign in afterwards. Make another account that can sign in an administrator first.")
	default:
		s.internalError(w, r, "cannot update user", err)
	}
}

// apiFallback answers /api/ paths that match no route: 405 with an Allow
// header when the path exists for other methods, 404 otherwise.
func apiFallback(routes []route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, rt := range routes {
			if matchPattern(rt.pattern, r.URL.Path) {
				allowed = append(allowed, rt.method)
			}
		}
		if len(allowed) == 0 {
			writeError(w, http.StatusNotFound, "not_found", "No such endpoint.")
			return
		}
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "This method is not supported on this endpoint.")
	})
}

// matchPattern reports whether path matches pattern, where {name} matches
// any single non-empty segment.
func matchPattern(pattern, path string) bool {
	ps, as := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(ps) != len(as) {
		return false
	}
	for i, p := range ps {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			if as[i] == "" {
				return false
			}
			continue
		}
		if p != as[i] {
			return false
		}
	}
	return true
}
