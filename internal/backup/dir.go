// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package backup

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ErrFolder means the backup folder is missing or cannot be written. The
// message names the folder and says how to fix it.
var ErrFolder = errors.New("the backup folder cannot be used")

// The sentences for people about a backup folder that cannot be used. They
// name no file: the Backups page shows the folder next to them, and the
// server log has the details.
const (
	folderMissingMessage     = "The backup folder does not exist. Create it and make it writable for the user the server runs as (uid 65532 in the container image), or mount a volume there."
	folderNotDirMessage      = "The backup folder is not a folder. Set SCANOPSIS_BACKUP_DIR to a folder."
	folderUnreadableMessage  = "Scanopsis cannot read the backup folder. Check that it exists, is mounted and may be read by the user the server runs as (uid 65532 in the container image)."
	folderNotWritableMessage = "Scanopsis cannot write to the backup folder. Make it writable for the user the server runs as (uid 65532 in the container image), and check that the disk has free space and is not read-only."
	folderFullMessage        = "The backup folder is full. Free some space, then try again."
)

// publicError is an error with a sentence for people (the Backups page, the
// audit log) next to the error with every detail, which only the server
// log shows.
type publicError struct {
	msg string
	err error
}

func (e *publicError) Error() string {
	if e.err == nil {
		return e.msg
	}
	return e.msg + " (" + e.err.Error() + ")"
}

func (e *publicError) Unwrap() error { return e.err }

// folderProblem is ErrFolder for the folder at path with the sentence msg,
// keeping cause for the log.
func folderProblem(msg, path string, cause error) error {
	if cause == nil {
		return &publicError{msg: msg, err: fmt.Errorf("%w: %s", ErrFolder, path)}
	}
	return &publicError{msg: msg, err: fmt.Errorf("%w: %s: %w", ErrFolder, path, cause)}
}

// writeProblem is folderProblem for a failed write: a full disk and a
// folder that went away say so.
func writeProblem(path string, cause error) error {
	switch {
	case errors.Is(cause, syscall.ENOSPC), errors.Is(cause, syscall.EDQUOT):
		return folderProblem(folderFullMessage, path, cause)
	case errors.Is(cause, os.ErrNotExist):
		return folderProblem(folderMissingMessage, path, cause)
	}
	return folderProblem(folderNotWritableMessage, path, cause)
}

const (
	// staleAfter is how old a partial or upload file must be before OpenDir
	// removes it: a transfer that old is not running any more.
	staleAfter = 24 * time.Hour
	// UploadDir is the sub-folder, inside the backup folder, where uploads
	// are received before they are checked.
	UploadDir = ".uploads"
	partial   = ".partial"
	// probeEvery is how often Usable checks again that the folder can be
	// written.
	probeEvery = 5 * time.Second
)

var fileName = regexp.MustCompile(`^scanopsis-backup-([0-9]{8}T[0-9]{6}Z)-(manual|scheduled|uploaded|before-restore)-[a-z0-9]{6}\.tar\.gz$`)

// Info describes one backup file.
type Info struct {
	Name       string    `json:"name"`
	Kind       Kind      `json:"kind"`
	Size       int64     `json:"size"`
	CreatedAt  time.Time `json:"created_at"`
	CreatedBy  string    `json:"created_by"`
	AppVersion string    `json:"app_version"`
	Schema     int64     `json:"schema"`
	// Note says why the backup was made, in plain text; empty when it has
	// none.
	Note string `json:"note"`
	// KeyMatches is true when the backup was made with the secret key this
	// server runs with, so its encrypted values can be read after a restore.
	KeyMatches bool `json:"key_matches"`
	// Readable is false when the manifest of the file cannot be read; the
	// file is listed with the kind and time of its name so it can be
	// deleted, and cannot be restored.
	Readable bool `json:"readable"`
	// NewerVersion is true when a newer version of Scanopsis made the
	// backup: its format or database schema is newer than this version
	// knows. Such a backup cannot be restored here; one in a newer format
	// is also not Readable.
	NewerVersion bool `json:"newer_version"`
	// UploadedAt and OriginalName describe an uploaded file; they are nil and
	// empty for backups made here.
	UploadedAt   *time.Time `json:"uploaded_at"`
	OriginalName string     `json:"original_name"`
	// Problem says why a file that looked like a backup cannot be used,
	// once a check of the whole file found it damaged; Readable is then
	// false. Empty when no problem is known.
	Problem string `json:"problem,omitempty"`

	// unchecked is true while the whole file, as it is now, was not checked.
	unchecked bool
}

type cached struct {
	size   int64
	mtime  time.Time
	m      Manifest
	ok     bool
	newer  bool // the manifest is of a newer format
	upload uploadMeta
}

// uploadMeta is kept next to an uploaded backup, in a hidden file named
// after it, so the list can tell when the file arrived and what it was
// called. The backup file itself is never changed.
type uploadMeta struct {
	UploadedAt   time.Time `json:"uploaded_at"`
	OriginalName string    `json:"original_name"`
}

// metaName is the name of the file that holds the uploadMeta of the backup
// called name.
func metaName(name string) string { return "." + name + ".json" }

// checksFile, in the folder, keeps the outcome of the checks of whole
// backup files, so a file is not read again after a restart.
const checksFile = ".checked.json"

// checkMark is the outcome of a check of the whole backup file of the
// given size and modification time: Problem says why it cannot be used,
// empty when it passed. A file that changed is checked again.
type checkMark struct {
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
	Problem string `json:"problem,omitempty"`
}

func (m checkMark) of(fi os.FileInfo) bool {
	return m.Size == fi.Size() && m.ModTime == fi.ModTime().UnixNano()
}

// Dir is the folder that holds backup files.
type Dir struct {
	path        string
	fingerprint string
	freeBytes   func() (uint64, error) // replaced in tests

	mu    sync.Mutex
	cache map[string]cached
	// checks holds the outcome of the checks of whole files, by name; it is
	// kept in checksFile, whose writes saveMu orders.
	checks map[string]checkMark
	saveMu sync.Mutex

	// probeMu guards the last check that the folder can be written; it is
	// repeated at most every probeEvery.
	probeMu    sync.Mutex
	probedAt   time.Time
	probeErr   error
	probeEvery time.Duration
}

// OpenDir checks that path is a writable folder, removes partial files and
// uploads older than 24 hours, and returns the Dir. keyFingerprint is the
// fingerprint of the running secret key (see KeyFingerprint).
func OpenDir(path string, keyFingerprint string) (*Dir, error) {
	st, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, folderProblem(folderMissingMessage, path, err)
	case err != nil:
		return nil, folderProblem(folderUnreadableMessage, path, err)
	case !st.IsDir():
		return nil, folderProblem(folderNotDirMessage, path, nil)
	}
	if err := probeWrite(path); err != nil {
		return nil, err
	}

	d := &Dir{
		path: path, fingerprint: keyFingerprint, freeBytes: func() (uint64, error) { return statfsFree(path) },
		cache: map[string]cached{}, probeEvery: probeEvery, probedAt: time.Now(),
		checks: map[string]checkMark{},
	}
	if b, err := os.ReadFile(filepath.Join(path, checksFile)); err == nil { //nolint:gosec // a fixed name in the folder
		// An unreadable file only means the files are checked again.
		_ = json.Unmarshal(b, &d.checks)
		if d.checks == nil {
			d.checks = map[string]checkMark{}
		}
	}
	d.sweep(time.Now())
	return d, nil
}

// probeWrite creates and removes a file in the folder at path, and
// reports why it cannot, as a folderProblem.
func probeWrite(path string) error {
	probe, err := os.CreateTemp(path, ".write-test-*")
	if err != nil {
		return writeProblem(path, err)
	}
	cerr := probe.Close()
	rerr := os.Remove(probe.Name())
	if err := errors.Join(cerr, rerr); err != nil {
		return writeProblem(path, err)
	}
	return nil
}

// sweep removes stale partial files and uploads. Failures are ignored: a
// file that cannot be removed now is tried again at the next start.
func (d *Dir) sweep(now time.Time) {
	remove := func(dir string, match func(string) bool) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() || !match(e.Name()) {
				continue
			}
			if fi, err := e.Info(); err == nil && now.Sub(fi.ModTime()) > staleAfter {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	remove(d.path, func(n string) bool { return strings.HasSuffix(n, partial) })
	remove(filepath.Join(d.path, UploadDir), func(string) bool { return true })
	// The upload details of a backup that was removed by hand.
	remove(d.path, func(n string) bool {
		name, ok := strings.CutSuffix(strings.TrimPrefix(n, "."), ".json")
		if !ok || !strings.HasPrefix(n, ".") || !fileName.MatchString(name) {
			return false
		}
		_, err := os.Stat(filepath.Join(d.path, name))
		return errors.Is(err, os.ErrNotExist)
	})
}

// Root returns the folder path.
func (d *Dir) Root() string { return d.path }

// NewName returns a new unique file name for a backup of the given kind.
func (d *Dir) NewName(kind Kind, t time.Time) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic("backup: random source failed: " + err.Error())
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return fmt.Sprintf("scanopsis-backup-%s-%s-%s.tar.gz", t.UTC().Format("20060102T150405Z"), kind, b)
}

// Path returns the full path of the backup called name. It accepts only
// names NewName can produce, so a name from a request cannot leave the folder.
func (d *Dir) Path(name string) (string, error) {
	if !fileName.MatchString(name) {
		return "", fmt.Errorf("%q is not the name of a backup file", name)
	}
	return filepath.Join(d.path, name), nil
}

// Delete removes the backup called name.
func (d *Dir) Delete(name string) error {
	p, err := d.Path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		return fmt.Errorf("delete backup: %w", err)
	}
	_ = os.Remove(filepath.Join(d.path, metaName(name))) //nolint:gosec // name matched fileName in Path
	d.mu.Lock()
	delete(d.cache, name)
	_, checked := d.checks[name]
	delete(d.checks, name)
	d.mu.Unlock()
	if checked {
		d.saveChecks()
	}
	return nil
}

// FreeBytes returns the space available to the server in the folder.
func (d *Dir) FreeBytes() (uint64, error) { return d.freeBytes() }

func statfsFree(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, folderProblem(folderUnreadableMessage, path, fmt.Errorf("read the free space: %w", err))
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil //nolint:unconvert // field types differ between platforms
}

func (d *Dir) files() ([]os.DirEntry, error) {
	entries, err := os.ReadDir(d.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, folderProblem(folderMissingMessage, d.path, err)
		}
		return nil, folderProblem(folderUnreadableMessage, d.path, err)
	}
	out := entries[:0]
	for _, e := range entries {
		if !e.IsDir() && fileName.MatchString(e.Name()) {
			out = append(out, e)
		}
	}
	return out, nil
}

// UsedBytes returns the total size of the backup files.
func (d *Dir) UsedBytes() (int64, error) {
	entries, err := d.files()
	if err != nil {
		return 0, err
	}
	var n int64
	for _, e := range entries {
		if fi, err := e.Info(); err == nil {
			n += fi.Size()
		}
	}
	return n, nil
}

// List returns the backups, newest first. The manifest of a file is read once
// and remembered while its size and modification time stay the same. A file
// whose manifest cannot be read is still listed, with the kind and time of
// its name, so it can be deleted.
func (d *Dir) List() ([]Info, error) {
	entries, err := d.files()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(entries))
	out := make([]Info, 0, len(entries))
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil {
			continue // removed since the listing
		}
		name := e.Name()
		seen[name] = true
		out = append(out, d.info(name, fi))
	}
	d.mu.Lock()
	for n := range d.cache {
		if !seen[n] {
			delete(d.cache, n)
		}
	}
	gone := false
	for n := range d.checks {
		if !seen[n] {
			delete(d.checks, n)
			gone = true
		}
	}
	d.mu.Unlock()
	if gone {
		d.saveChecks()
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

func (d *Dir) info(name string, fi os.FileInfo) Info {
	d.mu.Lock()
	c, hit := d.cache[name]
	d.mu.Unlock()
	if !hit || c.size != fi.Size() || !c.mtime.Equal(fi.ModTime()) {
		c = cached{size: fi.Size(), mtime: fi.ModTime()}
		if f, err := os.Open(filepath.Join(d.path, name)); err == nil { //nolint:gosec // name matched fileName
			m, err := ReadManifest(f)
			_ = f.Close()
			c.m, c.ok, c.newer = m, err == nil, errors.Is(err, ErrFormat)
		}
		if b, err := os.ReadFile(filepath.Join(d.path, metaName(name))); err == nil { //nolint:gosec // name matched fileName
			_ = json.Unmarshal(b, &c.upload)
		}
		d.mu.Lock()
		d.cache[name] = c
		d.mu.Unlock()
	}
	info := d.build(name, fi.Size(), c)
	d.mu.Lock()
	mark, checked := d.checks[name]
	d.mu.Unlock()
	switch {
	case checked && mark.of(fi) && mark.Problem != "":
		info.Readable, info.Problem = false, mark.Problem
	case !checked || !mark.of(fi):
		info.unchecked = true
	}
	return info
}

// checkable reports whether a check of the whole file of info can tell
// whether it is damaged: a backup of this key and a version this one reads
// that was not checked yet in its current form.
func (info Info) checkable() bool {
	return info.unchecked && info.Readable && info.KeyMatches && !info.NewerVersion
}

// markChecked records the outcome of a check of the whole backup called
// name, as the file fi was then; problem is empty when it passed. The
// outcome is kept in the folder; when it cannot be written there, it is
// kept until the server stops.
func (d *Dir) markChecked(name string, fi os.FileInfo, problem string) {
	d.mu.Lock()
	if d.checks == nil {
		d.checks = map[string]checkMark{}
	}
	d.checks[name] = checkMark{Size: fi.Size(), ModTime: fi.ModTime().UnixNano(), Problem: problem}
	d.mu.Unlock()
	d.saveChecks()
}

// problemOf returns why the backup called name cannot be used, as a check
// of the whole file as it is now found it, or "".
func (d *Dir) problemOf(name string, fi os.FileInfo) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if mark, ok := d.checks[name]; ok && mark.of(fi) {
		return mark.Problem
	}
	return ""
}

// saveChecks writes the outcomes of the checks to the folder.
func (d *Dir) saveChecks() {
	d.saveMu.Lock()
	defer d.saveMu.Unlock()
	d.mu.Lock()
	checks := make(map[string]checkMark, len(d.checks))
	maps.Copy(checks, d.checks)
	d.mu.Unlock()
	// A folder that cannot be written is reported by Usable.
	if len(checks) == 0 {
		_ = os.Remove(filepath.Join(d.path, checksFile))
		return
	}
	_ = writeFileAtomic(filepath.Join(d.path, checksFile), checks)
}

func (d *Dir) build(name string, size int64, c cached) Info {
	sub := fileName.FindStringSubmatch(name)
	var info Info
	if c.ok {
		info = infoOf(name, size, c.m, d.fingerprint)
	} else {
		at, _ := time.Parse("20060102T150405Z", sub[1])
		info = Info{Name: name, Kind: Kind(sub[2]), Size: size, CreatedAt: at, NewerVersion: c.newer}
	}
	if info.Kind == KindUploaded && !c.upload.UploadedAt.IsZero() {
		at := c.upload.UploadedAt
		info.UploadedAt, info.OriginalName = &at, c.upload.OriginalName
	}
	return info
}

// adopt moves the checked upload at src, a file inside the folder, into the
// folder as a backup of kind uploaded, and records when it arrived and the
// name it had. It returns the new backup's description.
func (d *Dir) adopt(src, originalName string, at time.Time) (Info, error) {
	name := d.NewName(KindUploaded, at)
	final := filepath.Join(d.path, name)
	meta := filepath.Join(d.path, metaName(name))
	// The details come first, so a listed upload always has them.
	if err := writeFileAtomic(meta, uploadMeta{UploadedAt: at.UTC(), OriginalName: originalName}); err != nil {
		return Info{}, d.writeError(err)
	}
	if err := os.Rename(src, final); err != nil { //nolint:gosec // src is an upload named by a random id, final a name from NewName
		_ = os.Remove(meta)
		return Info{}, d.writeError(err)
	}
	if err := syncDir(d.path); err != nil {
		// Without a synced folder the rename may be lost after a crash.
		_ = os.Remove(final)
		_ = os.Remove(meta)
		return Info{}, d.writeError(err)
	}
	fi, err := os.Stat(final)
	if err != nil {
		return Info{}, d.writeError(err)
	}
	// The upload was checked in full before it was adopted.
	d.markChecked(name, fi, "")
	return d.info(name, fi), nil
}

// writeError reports a failure to write into the folder.
func (d *Dir) writeError(err error) error { return writeProblem(d.path, err) }

// syncDir makes the entries of the folder at path durable.
func syncDir(path string) error {
	dir, err := os.Open(path) //nolint:gosec // the backup folder
	if err != nil {
		return err
	}
	err = dir.Sync()
	if cerr := dir.Close(); err == nil {
		err = cerr
	}
	return err
}

// Usable reports why the folder cannot be written now, as a folderProblem,
// or nil. It creates and removes a file in the folder, at most once every
// probeEvery; in between it gives the last answer. The folder can change
// while the server runs, for example when a volume is mounted read-only.
func (d *Dir) Usable() error {
	d.probeMu.Lock()
	defer d.probeMu.Unlock()
	if now := time.Now(); d.probedAt.IsZero() || now.Sub(d.probedAt) >= d.probeEvery {
		d.probeErr, d.probedAt = probeWrite(d.path), now
	}
	return d.probeErr
}
