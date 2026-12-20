// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/platform/db/system"
	"colonyhall/internal/server"
)

// TestWorkshopCatalogAndTestBeforeSave (#105):
//   - catalog lists built-in entries (admin only)
//   - POST /workshop/connectors/test returns tools on success and error on failure,
//     storing neither connector nor secret in either case
//   - end-to-end from a catalog entry (pointed at the fake MCP server) through
//     test, save, grant, and granted agent call.
func TestWorkshopCatalogAndTestBeforeSave(t *testing.T) {
	e := workshopEnv(t, true)
	jira := newFakeJira(t)
	admin := server.DevAdminToken
	_, memberTok := e.createUser("bela", "Béla")
	agentID, agentTok := e.newAgent("catbot", "Catalog Bot", nil, nil)

	if s := e.do("GET", "/api/v1/workshop/catalog", memberTok, nil, nil); s != http.StatusForbidden {
		t.Fatalf("member read catalog: %d", s)
	}
	var cat apispec.CatalogList
	if s := e.do("GET", "/api/v1/workshop/catalog", admin, nil, &cat); s != http.StatusOK {
		t.Fatalf("get catalog: %d", s)
	}
	var entry *apispec.CatalogEntry
	for i := range cat.Entries {
		if cat.Entries[i].Id == "context7" {
			entry = &cat.Entries[i]
			break
		}
	}
	if entry == nil {
		t.Fatalf("expected context7 in catalog: %+v", cat.Entries)
	}

	// Test before saving: success returns tools and stores nothing.
	var testOK apispec.TestConnectorResponse
	if s := e.do("POST", "/api/v1/workshop/connectors/test", admin, map[string]any{
		"kind": "mcp", "base_url": jira.url, "auth": string(entry.Auth), "secret": jiraSecret,
	}, &testOK); s != http.StatusOK {
		t.Fatalf("test connector ok: %d", s)
	}
	if !testOK.Ok || len(testOK.Tools) != 2 {
		t.Fatalf("unexpected test OK result: %+v", testOK)
	}

	// Test before saving: failure returns ok=false + error and stores nothing.
	var testBad apispec.TestConnectorResponse
	if s := e.do("POST", "/api/v1/workshop/connectors/test", admin, map[string]any{
		"kind": "mcp", "base_url": "http://127.0.0.1:1/unreachable", "auth": "bearer", "secret": jiraSecret,
	}, &testBad); s != http.StatusOK {
		t.Fatalf("test connector bad: %d", s)
	}
	if testBad.Ok || testBad.Error == nil || *testBad.Error == "" {
		t.Fatalf("unexpected test failure result: %+v", testBad)
	}

	// Verify ZERO connectors and ZERO secrets were stored by either test call.
	var list apispec.ConnectorList
	if s := e.do("GET", "/api/v1/workshop/connectors", admin, nil, &list); s != http.StatusOK {
		t.Fatalf("list connectors: %d", s)
	}
	if len(list.Connectors) != 0 {
		t.Fatalf("test endpoint stored connectors: %+v", list.Connectors)
	}
	if stale, err := e.app.Secrets.Store.ListForRotation(system.Context(context.Background()), "never-matches"); err != nil || len(stale) != 0 {
		t.Fatalf("test endpoint stored secrets: %d %v", len(stale), err)
	}

	// Now save the connector from the catalog entry (pointed at fake server), grant agent, and call!
	var created apispec.Connector
	if s := e.do("POST", "/api/v1/workshop/connectors", admin, map[string]any{
		"slug": entry.Id, "title": entry.Title, "kind": "mcp",
		"base_url": jira.url, "auth": string(entry.Auth), "secret": jiraSecret,
	}, &created); s != http.StatusCreated {
		t.Fatalf("create connector from catalog: %d", s)
	}
	if s := e.do("POST", "/api/v1/workshop/grants", admin, map[string]any{
		"agent_id": agentID, "target_kind": "connector", "target_id": created.Id,
	}, nil); s != http.StatusOK {
		t.Fatalf("grant: %d", s)
	}
	sess, err := fakeagent.Connect(context.Background(), e.srv.URL+"/mcp", agentTok, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      entry.Id + "__search",
		Arguments: map[string]any{"q": "docs"},
	})
	if err != nil || res.IsError {
		t.Fatalf("call catalog connector tool: %+v %v", res, err)
	}
	if got := res.Content[0].(*mcp.TextContent).Text; got != "PROJ-1 for docs" {
		t.Fatalf("unexpected result: %q", got)
	}
}
