// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

package auth_test

import (
	"strings"
	"testing"

	"github.com/siyamsarker/scanopsis/internal/auth"
)

func TestTempPassword(t *testing.T) {
	seen := map[string]bool{}
	counts := map[rune]int{}
	for range 500 {
		p, err := auth.TempPassword()
		if err != nil || len(p) != 20 {
			t.Fatalf("password %q, %v", p, err)
		}
		for _, c := range p {
			if !strings.ContainsRune(auth.TempPasswordAlphabet, c) {
				t.Fatalf("%q contains %q outside the alphabet", p, c)
			}
			counts[c]++
		}
		if seen[p] {
			t.Fatalf("duplicate password %q", p)
		}
		seen[p] = true
		if err := auth.CheckPassword(p, "admin"); err != nil {
			t.Fatalf("%q fails the password policy: %v", p, err)
		}
	}
	if len(counts) != len(auth.TempPasswordAlphabet) {
		t.Fatalf("%d distinct characters in 10000 draws; want all %d", len(counts), len(auth.TempPasswordAlphabet))
	}
	for _, bad := range "0O1lI" {
		if strings.ContainsRune(auth.TempPasswordAlphabet, bad) {
			t.Fatalf("alphabet contains the look-alike %q", bad)
		}
	}
}

func TestCheckUsername(t *testing.T) {
	for name, want := range map[string]string{
		"alice":                  "",
		"Bob Example":            "",
		"":                       "The username must be 1 to 200 bytes long.",
		strings.Repeat("a", 201): "The username must be 1 to 200 bytes long.",
		"a\tb":                   "The username must not contain control characters.",
		"a\xffb":                 "The username must not contain control characters.",
	} {
		if got := auth.CheckUsername(name); got != want {
			t.Errorf("CheckUsername(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCleanProfile(t *testing.T) {
	const badEmail = "The e-mail address must be empty or look like name@example.com, without spaces, and at most 254 bytes long."
	for _, c := range []struct {
		name, email         string
		wantName, wantEmail string
		msg                 string
	}{
		{"  Alice Example ", " alice@example.com ", "Alice Example", "alice@example.com", ""},
		{"", "", "", "", ""},
		{"Bob", "bob@localhost", "Bob", "bob@localhost", ""},
		{strings.Repeat("n", 201), "", "", "", "The name must be at most 200 bytes long."},
		{"a\nb", "", "", "", "The name must not contain control characters."},
		{"a\xffb", "", "", "", "The name must not contain control characters."},
		{"", "alice", "", "", badEmail},
		{"", "@example.com", "", "", badEmail},
		{"", "alice@", "", "", badEmail},
		{"", "a@b@example.com", "", "", badEmail},
		{"", "al ice@example.com", "", "", badEmail},
		{"", "alice@exa\x01mple.com", "", "", badEmail},
		{"", strings.Repeat("a", 250) + "@example.com", "", "", badEmail},
	} {
		name, email, msg := auth.CleanProfile(c.name, c.email)
		if msg != c.msg || (msg == "" && (name != c.wantName || email != c.wantEmail)) {
			t.Errorf("CleanProfile(%q, %q) = %q, %q, %q; want %q, %q, %q", c.name, c.email, name, email, msg, c.wantName, c.wantEmail, c.msg)
		}
	}
}

// TestCheckGitLabUsername accepts what GitLab accepts as a username
// (Gitlab::PathRegex.namespace_format_regex) and nothing else, so only
// ASCII is ever compared in any letter case.
func TestCheckGitLabUsername(t *testing.T) {
	const msg = "A GitLab username can contain only letters, digits, '_', '-' and '.', " +
		"cannot start with '-' or end in '.', '.git' or '.atom', and has at most 255 characters."
	for _, ok := range []string{"a", "_", "alice", "Alice.Smith", "a-b_c.d", ".hidden", "_x-", "a1", "a.gitx", strings.Repeat("a", 255)} {
		if got := auth.CheckGitLabUsername(ok); got != "" {
			t.Errorf("%q refused: %q", ok, got)
		}
	}
	for _, bad := range []string{"", "-a", "a.", ".", "-", "a b", "a/b", "a@b", "Kate", "İlker", "ä", "a.git", "a.atom", strings.Repeat("a", 256)} {
		if got := auth.CheckGitLabUsername(bad); got != msg {
			t.Errorf("%q: %q, want the rule", bad, got)
		}
	}
}
