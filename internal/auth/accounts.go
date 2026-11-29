// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Temporary passwords: TempPasswordLength characters from
// TempPasswordAlphabet, which has no look-alike characters (0/O, 1/l/I).
const (
	TempPasswordAlphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"
	TempPasswordLength   = 20
)

// Limits of the name and e-mail address of a local account.
const (
	maxNameBytes  = 200
	maxEmailBytes = 254
)

// TempPassword returns a new temporary password, drawn without modulo bias.
// It is shown once and must be changed at the next sign-in.
func TempPassword() (string, error) {
	const limit = 256 - 256%len(TempPasswordAlphabet) // bytes at or above this are rejected
	out := make([]byte, 0, TempPasswordLength)
	buf := make([]byte, 2*TempPasswordLength)
	for len(out) < TempPasswordLength {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("generate the password: %w", err)
		}
		for _, c := range buf {
			if int(c) < limit && len(out) < TempPasswordLength {
				out = append(out, TempPasswordAlphabet[int(c)%len(TempPasswordAlphabet)])
			}
		}
	}
	return string(out), nil
}

// CheckUsername returns a message for a username that is not 1 to 200
// bytes of valid text without control characters, or "". The setup page and
// new local accounts use it; GitLab usernames follow CheckGitLabUsername.
func CheckUsername(username string) string {
	if username == "" || len(username) > maxUsernameBytes {
		return "The username must be 1 to 200 bytes long."
	}
	if !utf8.ValidString(username) || strings.ContainsFunc(username, unicode.IsControl) {
		return "The username must not contain control characters."
	}
	return ""
}

// gitlabUsername is GitLab's own rule for usernames, from
// Gitlab::PathRegex.namespace_format_regex in the GitLab source
// (lib/gitlab/path_regex.rb): ASCII letters, digits, '_', '-' and '.', not
// starting with '-', not ending in '.', at most 255 characters
// (Namespace::URL_MAX_LENGTH). The '.git' and '.atom' endings are checked
// apart, as Go has no lookbehind.
var gitlabUsername = regexp.MustCompile(`^(?:[A-Za-z0-9_.][A-Za-z0-9_.-]{0,253}[A-Za-z0-9_-]|[A-Za-z0-9_])$`)

// CheckGitLabUsername returns a message for a name GitLab would not accept
// as a username, or "". GitLab users are added by username and matched in
// any letter case, so only ASCII is ever compared that way.
func CheckGitLabUsername(username string) string {
	if !gitlabUsername.MatchString(username) || strings.HasSuffix(username, ".git") || strings.HasSuffix(username, ".atom") {
		return "A GitLab username can contain only letters, digits, '_', '-' and '.', " +
			"cannot start with '-' or end in '.', '.git' or '.atom', and has at most 255 characters."
	}
	return ""
}

// CleanProfile trims the name and e-mail address of a local account and
// checks them. The name may be empty and has at most 200 bytes of valid
// text without control characters. The e-mail address may be empty, or has
// at most 254 bytes, one "@" with text on both sides, and no spaces or
// control characters; whether it receives mail is not checked. It returns
// a message for the first problem, or "".
func CleanProfile(name, email string) (string, string, string) {
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	if len(name) > maxNameBytes {
		return "", "", "The name must be at most 200 bytes long."
	}
	if !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", "", "The name must not contain control characters."
	}
	if email != "" {
		local, domain, ok := strings.Cut(email, "@")
		if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || len(email) > maxEmailBytes ||
			!utf8.ValidString(email) || strings.ContainsFunc(email, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return "", "", "The e-mail address must be empty or look like name@example.com, without spaces, and at most 254 bytes long."
		}
	}
	return name, email, ""
}
