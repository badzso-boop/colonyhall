// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"colonyhall/internal/fakeagent"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/server"
)

func TestFakeAgentSessionScenarios(t *testing.T) {
	e := newEnvWith(t, func(o *server.Options) {
		o.FeatureFocus = true
	})
	ctx := context.Background()

	var chans struct {
		Channels []struct{ ID, Name string } `json:"channels"`
	}
	e.do("GET", "/api/v1/channels", server.DevAdminToken, nil, &chans)
	chID := chans.Channels[0].ID

	// 1. Scenario: updates name, state, and decision log.
	scUpdate, err := fakeagent.Load(filepath.Join("..", "..", "scenarios", "session_update.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m1, st := e.send(server.DevAdminToken, chID, map[string]any{"body": "@fake-agent fix oauth callback"})
	if st != http.StatusCreated {
		t.Fatalf("send m1: %d", st)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	mcpSess, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", server.DevAgentToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mcpSess.Close() }()
	fa := &fakeagent.Agent{Session: mcpSess, Scenario: scUpdate}
	n, err := fa.RunOnce(ctx)
	if err != nil || n == 0 {
		t.Fatalf("fakeagent update scenario: n=%d err=%v", n, err)
	}
	var listResp struct {
		Sessions []struct {
			ID             string `json:"id"`
			Name           string `json:"name"`
			Status         string `json:"status"`
			CurrentVersion int    `json:"current_version"`
		} `json:"sessions"`
	}
	e.do("GET", "/api/v1/threads/"+m1.ID+"/sessions", server.DevAdminToken, nil, &listResp)
	if len(listResp.Sessions) != 1 || listResp.Sessions[0].Name != "fix-oauth-callback-prod" || listResp.Sessions[0].CurrentVersion != 2 {
		t.Fatalf("expected updated session v2, got %+v", listResp.Sessions)
	}
	var logResp struct {
		Entries []struct {
			Kind     string `json:"kind"`
			Decision string `json:"decision"`
		} `json:"entries"`
	}
	e.do("GET", "/api/v1/sessions/"+listResp.Sessions[0].ID+"/log", server.DevAdminToken, nil, &logResp)
	if len(logResp.Entries) != 1 || logResp.Entries[0].Kind != sessions.LogDecision {
		t.Fatalf("expected 1 decision log entry, got %+v", logResp.Entries)
	}

	// 2. Scenario: optimistic locking conflict verified inside scenario.
	scConflict, err := fakeagent.Load(filepath.Join("..", "..", "scenarios", "session_version_conflict.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m2, st := e.send(server.DevAdminToken, chID, map[string]any{"body": "@fake-agent test conflict"})
	if st != http.StatusCreated {
		t.Fatalf("send m2: %d", st)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	fa2 := &fakeagent.Agent{Session: mcpSess, Scenario: scConflict}
	n2, err := fa2.RunOnce(ctx)
	if err != nil || n2 == 0 {
		t.Fatalf("fakeagent conflict scenario: n=%d err=%v", n2, err)
	}
	e.do("GET", "/api/v1/threads/"+m2.ID+"/sessions", server.DevAdminToken, nil, &listResp)
	if len(listResp.Sessions) != 1 || listResp.Sessions[0].Name != "fix-conflict-session-test" || listResp.Sessions[0].CurrentVersion != 2 {
		t.Fatalf("expected conflict session v2, got %+v", listResp.Sessions)
	}
}
