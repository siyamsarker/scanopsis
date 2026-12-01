// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package store_test

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/siyamsarker/scanopsis/internal/store"
	"github.com/siyamsarker/scanopsis/internal/store/storetest"
)

func TestServerConnected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// ConnString names the shared maintenance database, whose own pool is a
	// server connection; point the URL at this test's database instead.
	cfg := storetest.New(t).Config()
	u, err := url.Parse(cfg.ConnString())
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + cfg.ConnConfig.Database
	base := u.String()

	admin, err := store.OpenAs(ctx, base, store.ApplicationAdmin)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if got, err := store.ServerConnected(ctx, admin); err != nil || got {
		t.Fatalf("with only an admin pool: ServerConnected = %v, %v; want false", got, err)
	}

	server, err := store.Open(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.ServerConnected(ctx, admin); err != nil || !got {
		t.Fatalf("with a server pool: ServerConnected = %v, %v; want true", got, err)
	}

	server.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		got, err := store.ServerConnected(ctx, admin)
		if err != nil {
			t.Fatal(err)
		}
		if !got {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("ServerConnected is still true 2s after the server pool closed")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
