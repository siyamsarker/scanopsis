// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siyamsarker/scanopsis/internal/audit"
	"github.com/siyamsarker/scanopsis/internal/auth"
	"github.com/siyamsarker/scanopsis/internal/backup"
	"github.com/siyamsarker/scanopsis/internal/config"
	"github.com/siyamsarker/scanopsis/internal/ingest"
	"github.com/siyamsarker/scanopsis/internal/settings"
	"github.com/siyamsarker/scanopsis/internal/store"
)

const adminUsage = `Usage: scanopsis admin <command>

Administration commands that run on the server, against the database. They
read only SCANOPSIS_DATABASE_URL (or SCANOPSIS_DATABASE_URL_FILE) from the
environment. The backup and restore commands also read the secret key and the
backup folder. The server must have been started once so the schema exists.

Commands:
  create-user [--role viewer|admin] [--name <name>] [--email <address>] <username>
      Create a local account, a viewer unless --role admin is given, with
      the username rules of the setup page. The temporary password is
      printed once; the user must choose a new one, and set up two-factor
      authentication, at the first sign-in. GitLab users are added on the
      Users page. Write -- before a username that starts with "-".

  reset-password <username>
      Set a new temporary password for a local account and sign it out
      everywhere. The temporary password is printed once; the user must
      choose a new one at the next sign-in.

  reset-2fa <account>
      Remove the two-factor enrolment and recovery codes of an account and
      sign it out everywhere. The user enrols again at the next sign-in.

  disable-user [--force] <account>
      Refuse every sign-in of the account and sign it out everywhere. The
      last enabled administrator cannot be disabled, nor the last one who
      can sign in with a sign-in method that is on, unless you add --force.

  enable-user <account>
      Let a disabled account sign in again.

  delete-user [--force] <account>
      Delete the account with its sessions and recovery codes. The audit log
      keeps its entries. A GitLab user who signs in again comes back as a new
      viewer while GitLab sign-up is on; disable the account instead to keep
      it out. The last enabled administrator cannot be deleted, nor the last
      one who can sign in with a sign-in method that is on, unless you add
      --force.

  export-report <scan-id>
      Write the original Trivy report of a scan to standard output as JSON,
      for example to check it with "trivy convert". The scan ID is the number
      in the scan's address or in the API. The report is cleared by data
      retention 30 days after the scan unless the scan is current; the
      command then fails. In the container:
      docker compose exec scanopsis /scanopsis admin export-report 42 > report.json

  backup [--note <text>]
      Write a backup into the backup folder, the same as Back up now on the
      Backups page, and print "Backup written: <file name>". The note says
      why it was made. It needs SCANOPSIS_SECRET_KEY (or _FILE) and uses
      SCANOPSIS_BACKUP_DIR, as the server does.

  restore --at-backup-schema <file name>
      Replace all data with a backup from the backup folder and leave the
      database at the schema version of the backup, so the version that made
      it can run again. It is for going back to an older version; a normal
      restore is on the Backups page. Scanopsis must be stopped first, so
      run it in a one-off container of the new image:
      docker compose stop scanopsis
      docker compose run --rm --no-deps scanopsis admin restore --at-backup-schema <file name>
      The file name is a name in the backup folder, not a path. It prints
      "Restored <file name> (database schema <n>)."

--force (disable-user and delete-user only) makes the change even for the
last enabled administrator or the last one who can sign in, for example to
lock out a compromised administrator at once, and also when the sign-in
settings cannot be read. The command then prints a warning that says how to
get an administrator back, and the audit log marks the change as forced. On
any other account --force changes nothing.

An account is written one of these ways:
  local:<username>   a local account
  gitlab:<username>  a GitLab account; refused if the name matches more than
                     one account (users of different GitLab instances)
  gitlab-id:<n>      the GitLab account with GitLab user id n
  id:<n>             the account with Scanopsis user id n (as in the API)

Exit status: 0 on success, 1 on failure, 2 on a usage error.
`

const (
	actorCLI       = "cli"
	actionMFAReset = "mfa.reset"
)

// adminBackend is what the commands need from the database; runAdmin builds
// it from a connection pool and tests use fakes.
type adminBackend struct {
	localUser func(ctx context.Context, username string) (store.User, error)
	userByID  func(ctx context.Context, id int64) (store.User, error)
	// gitlabByName and gitlabByID list the GitLab accounts with a username
	// or a GitLab user id, of every GitLab instance.
	gitlabByName func(ctx context.Context, username string) ([]store.User, error)
	gitlabByID   func(ctx context.Context, gitlabID int64) ([]store.User, error)
	// setPassword stores the hash with must_change_password set and ends all
	// sessions of the user, in one transaction.
	setPassword func(ctx context.Context, id int64, hash string) error
	resetMFA    func(ctx context.Context, id int64) error
	// rawReport returns the stored, gzip-compressed report of a scan; empty
	// when it was cleared, pgx.ErrNoRows when the scan does not exist.
	rawReport func(ctx context.Context, id int64) ([]byte, error)
	// setDisabled and deleteUser skip the administrator checks when force
	// is not nil, see store.Forced.
	setDisabled func(ctx context.Context, id int64, disabled bool, force *store.Forced) (store.User, error)
	deleteUser  func(ctx context.Context, id int64, force *store.Forced) (store.User, error)
	// createLocal creates a local account (store.CreateLocalUser).
	createLocal func(ctx context.Context, arg store.CreateLocalUserParams) (store.User, error)
	// takeBackup writes a backup with the note; restoreBackup restores the
	// backup called name at its own schema and returns that schema version.
	takeBackup    func(ctx context.Context, note string) (backup.Info, error)
	restoreBackup func(ctx context.Context, name string) (schema int64, err error)
	audit         auth.AuditRecorder
}

// runAdmin runs "scanopsis admin ..." and returns the process exit status.
func runAdmin(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, adminUsage)
		return 2
	}
	switch args[0] {
	case "-h", "-help", "--help", "help":
		_, _ = io.WriteString(stdout, adminUsage)
		return 0
	}

	// Check the arguments before touching the database.
	var err error
	var needsBackup bool
	var exec func(context.Context, *adminBackend, io.Writer) error
	switch cmd, rest := args[0], args[1:]; cmd {
	case "create-user":
		c, msg := parseCreateUser(rest)
		if msg != "" {
			return usageError(stderr, msg)
		}
		exec = func(ctx context.Context, b *adminBackend, out io.Writer) error {
			return b.createUser(ctx, c, out)
		}
	case "reset-password":
		if f := unknownFlag(rest); f != "" {
			return usageError(stderr, fmt.Sprintf("unknown flag %q for %s.", f, cmd))
		}
		if len(rest) != 1 || rest[0] == "" {
			return usageError(stderr, "reset-password needs exactly one argument: the username of a local account.")
		}
		exec = func(ctx context.Context, b *adminBackend, out io.Writer) error {
			return b.resetPassword(ctx, rest[0], out)
		}
	case "reset-2fa", "disable-user", "enable-user", "delete-user":
		force := false
		onlyForce := "."
		if cmd == "disable-user" || cmd == "delete-user" {
			if i := slices.Index(rest, "--force"); i >= 0 {
				force = true
				rest = slices.Delete(slices.Clone(rest), i, i+1)
			}
			onlyForce = "; it accepts only --force, once."
		}
		if f := unknownFlag(rest); f != "" {
			return usageError(stderr, fmt.Sprintf("unknown flag %q for %s%s", f, cmd, onlyForce))
		}
		if len(rest) != 1 {
			return usageError(stderr, cmd+" needs exactly one argument: the account, such as local:<username> or gitlab:<username>.")
		}
		ref, ok := parseAccount(rest[0])
		if !ok {
			return usageError(stderr, "the account must be written local:<username>, gitlab:<username>, gitlab-id:<n> or id:<n>.")
		}
		exec = func(ctx context.Context, b *adminBackend, out io.Writer) error {
			if cmd == "reset-2fa" {
				return b.reset2FA(ctx, ref, out)
			}
			return b.changeAccess(ctx, cmd, ref, force, out, stderr)
		}
	case "export-report":
		if f := unknownFlag(rest); f != "" {
			return usageError(stderr, fmt.Sprintf("unknown flag %q for %s.", f, cmd))
		}
		var id int64
		if len(rest) == 1 {
			id, err = strconv.ParseInt(rest[0], 10, 64)
		}
		if len(rest) != 1 || err != nil || id <= 0 {
			return usageError(stderr, "export-report needs exactly one argument: the ID of a scan, a positive number.")
		}
		exec = func(ctx context.Context, b *adminBackend, out io.Writer) error {
			return b.exportReport(ctx, id, out)
		}
	case "backup":
		note, msg := parseBackup(rest)
		if msg != "" {
			return usageError(stderr, msg)
		}
		needsBackup = true
		exec = func(ctx context.Context, b *adminBackend, out io.Writer) error {
			return b.backup(ctx, note, out)
		}
	case "restore":
		name, msg := parseRestore(rest)
		if msg != "" {
			return usageError(stderr, msg)
		}
		needsBackup = true
		exec = func(ctx context.Context, b *adminBackend, out io.Writer) error {
			return b.restore(ctx, name, out)
		}
	default:
		return usageError(stderr, fmt.Sprintf("unknown command %q.", args[0]))
	}

	url, err := databaseURL(getenv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "scanopsis admin: %v\n", err)
		return 1
	}
	var bcfg config.BackupConfig
	if needsBackup {
		if bcfg, err = config.Backup(getenv, os.ReadFile); err != nil {
			_, _ = fmt.Fprintf(stderr, "scanopsis admin: %v\n", err)
			return 1
		}
	}
	openCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	pool, err := store.OpenAs(openCtx, url, store.ApplicationAdmin)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "scanopsis admin: %v\n", err)
		return 1
	}
	defer pool.Close()
	q := store.New(pool)
	b := &adminBackend{
		localUser:    q.GetLocalUserByUsername,
		userByID:     q.GetUser,
		gitlabByName: q.ListGitLabUsersByUsername,
		gitlabByID: func(ctx context.Context, gitlabID int64) ([]store.User, error) {
			return q.ListGitLabUsersByGitLabID(ctx, pgtype.Int8{Int64: gitlabID, Valid: true})
		},
		setPassword: func(ctx context.Context, id int64, hash string) error {
			_, err := store.ResetPassword(ctx, pool, id, hash)
			return err
		},
		resetMFA: func(ctx context.Context, id int64) error { return store.ResetMFA(ctx, pool, id) },
		setDisabled: func(ctx context.Context, id int64, disabled bool, force *store.Forced) (store.User, error) {
			return store.SetUserDisabled(ctx, pool, id, disabled, signInFromSettings(getenv, os.ReadFile), force)
		},
		deleteUser: func(ctx context.Context, id int64, force *store.Forced) (store.User, error) {
			return store.DeleteUser(ctx, pool, id, signInFromSettings(getenv, os.ReadFile), force)
		},
		createLocal: func(ctx context.Context, arg store.CreateLocalUserParams) (store.User, error) {
			return store.CreateLocalUser(ctx, pool, arg)
		},
		rawReport: q.ScanRawReport,
		audit:     audit.New(q, slog.New(slog.NewTextHandler(stderr, nil))),
	}
	if needsBackup {
		b.takeBackup, b.restoreBackup = backupFuncs(pool, bcfg)
	}
	if err := exec(ctx, b, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "scanopsis admin: %s\n", describeAdminError(err))
		return 1
	}
	return 0
}

// signInFromSettings reads the sign-in methods as the server would have them:
// the saved settings, read in the transaction of the change once the
// administrators are locked, so a settings change saved meanwhile counts,
// and for a setting without a saved value the environment, read by the
// server's own loader (files of _FILE variables included).
func signInFromSettings(getenv func(string) string, readFile func(string) ([]byte, error)) store.SignInCheck {
	return func(ctx context.Context, q *store.Queries) (store.SignInMethods, error) {
		seeds, err := config.Seeds(getenv, readFile)
		if err != nil {
			return store.SignInMethods{}, err
		}
		rows, err := q.ListSettings(ctx)
		if err != nil {
			return store.SignInMethods{}, fmt.Errorf("read the settings: %w", err)
		}
		return settings.SignInFromRows(rows, seeds)
	}
}

// createArgs are the arguments of create-user.
type createArgs struct{ username, role, name, email string }

// parseCreateUser reads the arguments of create-user and checks them as the
// Users page does. It returns a message for the first problem, or "".
func parseCreateUser(args []string) (createArgs, string) {
	c := createArgs{role: store.RoleViewer}
	values := map[string]*string{"--role": &c.role, "--name": &c.name, "--email": &c.email}
	seen := map[string]bool{}
	var names []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			// Everything after -- is a username, even one with a dash.
			names = append(names, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			names = append(names, a)
			continue
		}
		flag, value, inline := strings.Cut(a, "=")
		dst, ok := values[flag]
		if !ok {
			return c, fmt.Sprintf("unknown flag %q for create-user; it accepts --role, --name and --email.", flag)
		}
		if seen[flag] {
			return c, flag + " is given twice."
		}
		seen[flag] = true
		if !inline {
			if i+1 >= len(args) {
				return c, flag + " needs a value."
			}
			i++
			value = args[i]
		}
		*dst = value
	}
	if len(names) != 1 {
		return c, "create-user needs exactly one argument: the username of the new local account."
	}
	c.username = names[0]
	if msg := auth.CheckUsername(c.username); msg != "" {
		return c, msg
	}
	if c.role != store.RoleViewer && c.role != store.RoleAdmin {
		return c, fmt.Sprintf("--role must be viewer or admin, got %q.", c.role)
	}
	var msg string
	if c.name, c.email, msg = auth.CleanProfile(c.name, c.email); msg != "" {
		return c, msg
	}
	return c, ""
}

// unknownFlag returns the first argument that is written as a flag, or "".
// A negative number is not a flag.
func unknownFlag(args []string) string {
	for _, a := range args {
		if len(a) > 1 && a[0] == '-' && (a[1] < '0' || a[1] > '9') {
			return a
		}
	}
	return ""
}

func usageError(stderr io.Writer, msg string) int {
	_, _ = fmt.Fprintf(stderr, "scanopsis admin: %s\nRun \"scanopsis admin -h\" for help.\n", msg)
	return 2
}

// accountRef names an account on the command line.
type accountRef struct {
	kind string // "local", "gitlab", "gitlab-id" or "id"
	name string // for local and gitlab
	num  int64  // for gitlab-id and id
}

func (a accountRef) String() string {
	if a.name != "" {
		return a.kind + ":" + a.name
	}
	return a.kind + ":" + strconv.FormatInt(a.num, 10)
}

// parseAccount reads local:<name>, gitlab:<name>, gitlab-id:<n> or id:<n>.
func parseAccount(s string) (accountRef, bool) {
	kind, value, ok := strings.Cut(s, ":")
	if !ok || value == "" {
		return accountRef{}, false
	}
	switch kind {
	case auth.SourceLocal, auth.SourceGitLab:
		return accountRef{kind: kind, name: value}, true
	case "gitlab-id", "id":
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 1 {
			return accountRef{}, false
		}
		return accountRef{kind: kind, num: n}, true
	}
	return accountRef{}, false
}

// databaseURL reads the connection string the way the server does: from
// SCANOPSIS_DATABASE_URL, or from the file named by SCANOPSIS_DATABASE_URL_FILE.
func databaseURL(getenv func(string) string) (string, error) {
	const name = "SCANOPSIS_DATABASE_URL"
	v, path := getenv(name), strings.TrimSpace(getenv(name+"_FILE"))
	switch {
	case v != "" && path != "":
		return "", fmt.Errorf("%s and %s_FILE are both set; set only one", name, name)
	case path != "":
		b, err := os.ReadFile(path) //nolint:gosec // G304: the operator names this file, as for the server.
		if err != nil {
			return "", fmt.Errorf("cannot read %s_FILE: %w", name, err)
		}
		v = strings.TrimRight(string(b), "\r\n")
	}
	if v == "" {
		return "", fmt.Errorf("%s (or %s_FILE) is not set", name, name)
	}
	return v, nil
}

// describeAdminError turns a database error into a message for the operator.
func describeAdminError(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42P01" { // undefined_table
		return "the database has no schema yet: run the server once first so it can create it."
	}
	return err.Error()
}

func (b *adminBackend) resetPassword(ctx context.Context, username string, stdout io.Writer) error {
	user, err := b.localUser(ctx, username)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("there is no local account named %q", username)
	}
	if err != nil {
		return fmt.Errorf("look up the account: %w", err)
	}
	temp, err := auth.TempPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(ctx, temp)
	if err != nil {
		return fmt.Errorf("hash the password: %w", err)
	}
	if err := b.setPassword(ctx, user.ID, hash); err != nil {
		return fmt.Errorf("save the password: %w", err)
	}
	b.audit.Record(ctx, actorCLI, audit.ActionPasswordReset, map[string]any{"username": user.Username})
	_, _ = fmt.Fprintf(stdout, "The temporary password for the local account %q is:\n\n%s\n\n"+
		"It is shown only now and is not stored anywhere. The account was signed out everywhere, "+
		"and the temporary password must be changed at the next sign-in.\n", user.Username, temp)
	return nil
}

// createUser creates a local account with a temporary password, printed
// once, as the Users page does.
func (b *adminBackend) createUser(ctx context.Context, c createArgs, stdout io.Writer) error {
	temp, err := auth.TempPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(ctx, temp)
	if err != nil {
		return fmt.Errorf("hash the password: %w", err)
	}
	user, err := b.createLocal(ctx, store.CreateLocalUserParams{
		Username: c.username, Role: c.role, Name: c.name, Email: c.email,
		PasswordHash: pgtype.Text{String: hash, Valid: true}, MustChangePassword: true,
	})
	if errors.Is(err, store.ErrUsernameTaken) {
		return fmt.Errorf("there is already a local account named %q", c.username)
	}
	if err != nil {
		return fmt.Errorf("create the account: %w", err)
	}
	b.audit.Record(ctx, actorCLI, audit.ActionUserCreated, map[string]any{
		"user_id": user.ID, "username": user.Username, "source": user.Source, "role": user.Role,
	})
	as := "a viewer"
	if user.Role == store.RoleAdmin {
		as = "an administrator"
	}
	_, _ = fmt.Fprintf(stdout, "The local account %q was created as %s. Its temporary password is:\n\n%s\n\n"+
		"It is shown only now and is not stored anywhere. The password must be changed, and two-factor "+
		"authentication set up, at the first sign-in.\n", user.Username, as, temp)
	return nil
}

func (b *adminBackend) reset2FA(ctx context.Context, ref accountRef, stdout io.Writer) error {
	user, err := b.findUser(ctx, ref)
	if err != nil {
		return err
	}
	if err := b.resetMFA(ctx, user.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("the account %s no longer exists", accountName(user))
		}
		return fmt.Errorf("reset two-factor authentication: %w", err)
	}
	b.audit.Record(ctx, actorCLI, actionMFAReset, map[string]any{"username": user.Username, "source": user.Source})
	_, _ = fmt.Fprintf(stdout, "Two-factor authentication was reset for %s. The account was signed out everywhere "+
		"and enrols again at the next sign-in.\n", accountName(user))
	return nil
}

// exportReport writes the decompressed original report of a scan to stdout.
// Nothing is written unless the report can be read.
func (b *adminBackend) exportReport(ctx context.Context, id int64, stdout io.Writer) error {
	raw, err := b.rawReport(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("there is no scan with ID %d", id)
	}
	if err != nil {
		return fmt.Errorf("read the report: %w", err)
	}
	if len(raw) == 0 {
		return fmt.Errorf("the original report of scan %d was cleared by data retention, 30 days after the scan; "+
			"only the reports of scans that are current are kept", id)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("the stored report of scan %d is not readable: %w", id, err)
	}
	// Decompress fully before writing, so a damaged report leaves stdout empty.
	// A report was limited to this size when it was uploaded.
	var out bytes.Buffer
	n, err := io.Copy(&out, io.LimitReader(zr, ingest.DefaultMaxReportBytes+1))
	if err != nil {
		return fmt.Errorf("the stored report of scan %d is not readable: %w", id, err)
	}
	if n > ingest.DefaultMaxReportBytes {
		return fmt.Errorf("the stored report of scan %d is larger than the upload limit of %d bytes", id, ingest.DefaultMaxReportBytes)
	}
	// Recorded before the report leaves the process, so that an export that
	// is interrupted half way is recorded too. Only the ID, never the content.
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	b.audit.Record(actx, actorCLI, audit.ActionReportExported, map[string]any{"scan_id": id})
	if _, err := out.WriteTo(stdout); err != nil {
		return fmt.Errorf("write the report: %w", err)
	}
	return nil
}

// accountName is how output names an account: source:username.
func accountName(u store.User) string { return u.Source + ":" + u.Username }

// changeAccess runs disable-user, enable-user or delete-user. With force,
// disable-user and delete-user skip the administrator checks; when a check
// is bypassed, a warning goes to warn before the change is written and the
// audit event is marked forced.
func (b *adminBackend) changeAccess(ctx context.Context, cmd string, ref accountRef, force bool, stdout, warn io.Writer) error {
	user, err := b.findUser(ctx, ref)
	if err != nil {
		return err
	}
	var forced *store.Forced
	if force {
		forced = &store.Forced{Warn: func(bypassed error) {
			_, _ = fmt.Fprintf(warn, "scanopsis admin: warning: %s\n", forcedWarning(cmd, user, bypassed))
		}}
	}
	var action, done string
	switch cmd {
	case "disable-user":
		_, err = b.setDisabled(ctx, user.ID, true, forced)
		action, done = audit.ActionUserDisabled, "was disabled and signed out everywhere"
	case "enable-user":
		_, err = b.setDisabled(ctx, user.ID, false, nil)
		action, done = audit.ActionUserEnabled, "was enabled and can sign in again"
	default:
		_, err = b.deleteUser(ctx, user.ID, forced)
		action, done = audit.ActionUserDeleted, "was deleted"
	}
	switch {
	case errors.Is(err, store.ErrLastAdmin):
		return fmt.Errorf("%s is the last enabled administrator; enable or promote another administrator first", accountName(user))
	case errors.Is(err, store.ErrNoAdminCanSignIn):
		return fmt.Errorf("no administrator could sign in afterwards: %s is the last administrator who can sign in with a sign-in method that is on; make another account that can sign in an administrator first", accountName(user))
	case errors.Is(err, store.ErrNotFound):
		return fmt.Errorf("the account %s no longer exists", accountName(user))
	case err != nil:
		return fmt.Errorf("%s: %w", cmd, err)
	}
	detail := map[string]any{"user_id": user.ID, "username": user.Username, "source": user.Source}
	if forced != nil && forced.Bypassed != nil {
		detail["forced"] = true
	}
	b.audit.Record(ctx, actorCLI, action, detail)
	_, _ = fmt.Fprintf(stdout, "The account %s %s.\n", accountName(user), done)
	return nil
}

// forcedWarning says what is true after a forced change and how to get an
// administrator back. A compromised account is never given back before its
// password and two-factor setup are replaced, or, for a GitLab account,
// before the GitLab account is secured.
func forcedWarning(cmd string, user store.User, bypassed error) string {
	name := accountName(user)
	const (
		audit = "Then check the Audit log page for changes the account made. "
		guide = `See "Lock out a compromised administrator" in the operations guide.`
	)
	if errors.Is(bypassed, store.ErrSignInUnknown) {
		return bypassed.Error() + ". The change is made anyway. If no administrator can sign in afterwards, " +
			"get one back as the operations guide describes. " + audit + guide
	}
	// back gives the account itself back; a deleted account is gone.
	back := ""
	if cmd == "disable-user" {
		if user.Source == auth.SourceLocal {
			back = "to give " + name + " back once you control it, first run reset-password " + user.Username +
				" and reset-2fa " + name + " while it is still disabled, then enable-user " + name
		} else {
			back = "to give " + name + " back, run enable-user " + name + " only once the GitLab account is secured"
		}
	}
	if errors.Is(bypassed, store.ErrLastAdmin) {
		out := name + " is the last enabled administrator, so no enabled administrator is left afterwards. " +
			"To get one back: if another administrator account is disabled, reset its password and two-factor " +
			"with reset-password and reset-2fa if needed, then run enable-user for it; "
		if back != "" {
			out += back + "; "
		}
		return out + "or, once no administrator account is left at all, restart the server: its log then shows " +
			"a setup token, and the setup page creates a new local administrator. " + audit + guide
	}
	out := "no administrator can sign in afterwards: " + name + " is the last administrator who can sign in " +
		"with a sign-in method that is on. To get one back, turn on the sign-in method of another administrator " +
		`("Turn local sign-in on again" or "Turn GitLab sign-in on again" in the operations guide), then reset that ` +
		"account's password with reset-password if it is a local account"
	if back != "" {
		out += "; or, " + back
	}
	return out + ". " + audit + guide
}

func (b *adminBackend) findUser(ctx context.Context, ref accountRef) (store.User, error) {
	missing := func(err error) bool { return errors.Is(err, pgx.ErrNoRows) || errors.Is(err, store.ErrNotFound) }
	var (
		user  store.User
		users []store.User
		err   error
	)
	switch ref.kind {
	case auth.SourceLocal:
		user, err = b.localUser(ctx, ref.name)
		if missing(err) {
			return store.User{}, fmt.Errorf("there is no local account named %q", ref.name)
		}
	case "id":
		user, err = b.userByID(ctx, ref.num)
		if missing(err) {
			return store.User{}, fmt.Errorf("there is no account with id %d", ref.num)
		}
	case auth.SourceGitLab:
		users, err = b.gitlabByName(ctx, ref.name)
		if err == nil && len(users) == 0 {
			return store.User{}, fmt.Errorf("there is no gitlab account named %q", ref.name)
		}
	default: // gitlab-id
		users, err = b.gitlabByID(ctx, ref.num)
		if err == nil && len(users) == 0 {
			return store.User{}, fmt.Errorf("there is no gitlab account with GitLab user id %d", ref.num)
		}
	}
	if err != nil {
		return store.User{}, fmt.Errorf("look up the account: %w", err)
	}
	if users == nil {
		return user, nil
	}
	if len(users) > 1 {
		return store.User{}, ambiguous(ref, users)
	}
	return users[0], nil
}

// ambiguous explains that ref matches several GitLab accounts, which happens
// when users of different GitLab instances share a name or a user id, or
// when a GitLab user renamed themselves to a username an administrator
// added and that still waits, and how to name each one.
func ambiguous(ref accountRef, users []store.User) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s matches %d accounts; name one of them:", ref, len(users))
	for _, u := range users {
		alt, waiting := fmt.Sprintf("gitlab-id:%d", u.GitlabUserID.Int64), ""
		// A GitLab user who has not signed in yet has no GitLab user id.
		if ref.kind == "gitlab-id" || u.Pending() {
			alt = fmt.Sprintf("id:%d", u.ID)
		}
		if u.Pending() {
			waiting = ", not signed in yet"
		}
		fmt.Fprintf(&b, "\n  %s (%s, GitLab %s%s)", alt, accountName(u), u.GitlabIssuer.String, waiting)
	}
	return errors.New(b.String())
}

// parseBackup reads the arguments of "backup": an optional --note with its
// text. It returns a usage message when they are wrong.
func parseBackup(args []string) (note string, msg string) {
	seen := false
	for i := 0; i < len(args); i++ {
		if args[i] != "--note" {
			if f := unknownFlag(args[i : i+1]); f != "" {
				return "", fmt.Sprintf("unknown flag %q for backup; it accepts only --note <text>.", f)
			}
			return "", "backup takes no argument except --note <text>."
		}
		if seen {
			return "", "--note can be given only once."
		}
		if i+1 >= len(args) {
			return "", "--note needs a value: the reason for the backup."
		}
		seen = true
		note = args[i+1]
		i++
	}
	return note, ""
}

// parseRestore reads the arguments of "restore": --at-backup-schema and the
// name of a file in the backup folder.
func parseRestore(args []string) (name string, msg string) {
	atSchema := false
	var names []string
	for _, a := range args {
		switch {
		case a == "--at-backup-schema":
			atSchema = true
		case unknownFlag([]string{a}) != "":
			return "", fmt.Sprintf("unknown flag %q for restore; it accepts only --at-backup-schema.", a)
		default:
			names = append(names, a)
		}
	}
	switch {
	case !atSchema:
		return "", "restore needs --at-backup-schema. It is for going back to an older version; restore a backup normally on the Backups page."
	case len(names) != 1:
		return "", "restore --at-backup-schema needs exactly one argument: the file name of a backup in the backup folder."
	case names[0] == "" || names[0] == "." || names[0] == ".." || strings.ContainsAny(names[0], `/\`):
		return "", "the backup must be given as a name in the backup folder, such as scanopsis-backup-20261201T120000Z-manual-abc123.tar.gz, not as a path."
	}
	return names[0], ""
}

// errBackupBusy is the answer while another backup or restore holds the
// backup lock.
var errBackupBusy = errors.New("a backup or restore is already running on this database; try again when it has finished")

// holdBackupLock takes the backup lock on a connection of its own, like the
// server's backup and restore jobs, and returns the function that releases
// it. It refuses with errBackupBusy while another backup or restore runs.
func holdBackupLock(ctx context.Context, pool *pgxpool.Pool) (func(), error) {
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, fmt.Errorf("connect to the database: %w", err)
	}
	release := func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(cctx)
	}
	var ok bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", backup.AdvisoryLockKey).Scan(&ok); err != nil {
		release()
		return nil, fmt.Errorf("take the backup lock: %w", err)
	}
	if !ok {
		release()
		return nil, errBackupBusy
	}
	return release, nil
}

// backupFuncs returns the backup and restore operations on pool, built as
// the server builds its backup folder and dumper.
func backupFuncs(pool *pgxpool.Pool, cfg config.BackupConfig) (
	take func(context.Context, string) (backup.Info, error),
	restore func(context.Context, string) (int64, error),
) {
	open := func() (*backup.Dir, string, []byte, error) {
		fingerprint, signingKey, err := backupKeys(cfg.SecretKey)
		if err != nil {
			return nil, "", nil, err
		}
		dir, err := backup.OpenDir(cfg.BackupDir, fingerprint)
		return dir, fingerprint, signingKey, err
	}
	take = func(ctx context.Context, note string) (backup.Info, error) {
		dir, fingerprint, signingKey, err := open()
		if err != nil {
			return backup.Info{}, err
		}
		// Like the server's jobs, hold the backup lock for the length of the
		// dump.
		release, err := holdBackupLock(ctx, pool)
		if err != nil {
			return backup.Info{}, err
		}
		defer release()
		return newDumper(pool, dir, fingerprint, signingKey).DumpWithNote(ctx, backup.KindManual, actorCLI, note, nil)
	}
	restore = func(ctx context.Context, name string) (int64, error) {
		dir, fingerprint, signingKey, err := open()
		if err != nil {
			return 0, err
		}
		path, err := dir.Path(name)
		if err != nil {
			return 0, err
		}
		f, err := os.Open(path) //nolint:gosec // Dir.Path accepts only backup file names
		switch {
		case errors.Is(err, os.ErrNotExist):
			return 0, fmt.Errorf("there is no backup called %s in the backup folder %s", name, cfg.BackupDir)
		case err != nil:
			return 0, err
		}
		m, err := backup.ReadManifest(f)
		_ = f.Close()
		if err != nil {
			return 0, fmt.Errorf("read %s: %w", name, err)
		}
		// The same lock as a backup: a scheduled backup or a backup from the
		// command line must not run while the data is replaced.
		release, err := holdBackupLock(ctx, pool)
		if err != nil {
			return 0, err
		}
		defer release()
		err = backup.Restore(ctx, pool, path, backup.RestoreOptions{
			AtBackupSchema: true, Actor: actorCLI,
			KeyFingerprint: fingerprint, SigningKey: signingKey,
		})
		return m.Schema, err
	}
	return take, restore
}

// backup writes a backup and records it in the audit log like Back up now.
func (b *adminBackend) backup(ctx context.Context, note string, stdout io.Writer) error {
	info, err := b.takeBackup(ctx, note)
	if err != nil {
		return err
	}
	b.audit.Record(context.WithoutCancel(ctx), actorCLI, audit.ActionBackupCreated, map[string]any{"name": info.Name, "kind": info.Kind, "size": info.Size})
	_, err = fmt.Fprintf(stdout, "Backup written: %s\n", info.Name)
	return err
}

// restore restores the backup called name at its own schema. The restore
// records itself in the audit log.
func (b *adminBackend) restore(ctx context.Context, name string, stdout io.Writer) error {
	schema, err := b.restoreBackup(ctx, name)
	if errors.Is(err, backup.ErrServerRunning) {
		return errors.New("Scanopsis is still running on this database. Stop it with docker compose stop scanopsis, then try again.") //nolint:staticcheck // ST1005: shown to the operator as a sentence
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "Restored %s (database schema %d).\n", name, schema)
	return err
}
