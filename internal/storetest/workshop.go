// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package storetest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/approval"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/secrets"
	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/secretbox"
)

// testSecrets: a sealed value round-trips, is replaced and deleted, and a
// second workspace never sees it (round 56a).
func testSecrets(t *testing.T, b Backend) {
	f := setup(t, b)
	ctx := db.WithWorkspace(context.Background(), f.ws.ID)
	st := b.Secrets
	sec := secrets.Secret{ID: gen.New(), WorkspaceID: f.ws.ID, Kind: secrets.KindConnectorToken, Name: "jira",
		Sealed: secretbox.Sealed{KeyID: "k1", Nonce: []byte{1, 2}, Ciphertext: []byte{3, 4}}, Hint: "wxyz",
		CreatedBy: f.human.ID, CreatedAt: t0}
	must(t, st.Insert(ctx, sec))
	got, err := st.Get(ctx, f.ws.ID, sec.ID)
	must(t, err)
	if got.Name != "jira" || got.Hint != "wxyz" || !bytes.Equal(got.Sealed.Ciphertext, []byte{3, 4}) || got.Sealed.KeyID != "k1" {
		t.Fatalf("get: %+v", got)
	}
	must(t, st.Replace(ctx, f.ws.ID, sec.ID, secretbox.Sealed{KeyID: "k2", Nonce: []byte{5}, Ciphertext: []byte{6}}, "abcd", t0.Add(time.Hour)))
	got, err = st.Get(ctx, f.ws.ID, sec.ID)
	must(t, err)
	if got.Sealed.KeyID != "k2" || got.Hint != "abcd" || got.RotatedAt == nil {
		t.Fatalf("replace: %+v", got)
	}
	stale, err := st.ListForRotation(b.System(ctx), "k3")
	must(t, err)
	if len(stale) != 1 || stale[0].ID != sec.ID {
		t.Fatalf("for rotation: %+v", stale)
	}
	if none, _ := st.ListForRotation(b.System(ctx), "k2"); len(none) != 0 {
		t.Fatalf("already on the active key: %+v", none)
	}
	must(t, st.Reseal(ctx, f.ws.ID, sec.ID, secretbox.Sealed{KeyID: "k3", Nonce: []byte{7}, Ciphertext: []byte{8}}))
	if got, _ := st.Get(ctx, f.ws.ID, sec.ID); got.Sealed.KeyID != "k3" || got.Hint != "abcd" {
		t.Fatalf("reseal: %+v", got)
	}
	if _, err := st.Get(ctx, gen.New(), sec.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("another workspace id: %v", err)
	}
	must(t, st.Delete(ctx, f.ws.ID, sec.ID, t0.Add(2*time.Hour)))
	if _, err := st.Get(ctx, f.ws.ID, sec.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted secret still found: %v", err)
	}
	if err := st.Delete(ctx, f.ws.ID, sec.ID, t0); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

// testWorkshop: connectors (unique live slug, tools cache, update, soft
// delete), grants (one live grant per target, revoke), the call log.
func testWorkshop(t *testing.T, b Backend) {
	f := setup(t, b)
	ctx := db.WithWorkspace(context.Background(), f.ws.ID)
	st := b.Workshop
	c := workshop.Connector{ID: gen.New(), WorkspaceID: f.ws.ID, Slug: "jira", Title: "Jira", Kind: workshop.KindMCP,
		BaseURL: "https://mcp.example.com/mcp", Auth: workshop.AuthNone, RiskOverrides: map[string]string{},
		State: "new", CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.InsertConnector(ctx, c))
	dup := c
	dup.ID = gen.New()
	if err := st.InsertConnector(ctx, dup); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("duplicate live slug: %v", err)
	}
	tools := []workshop.ToolInfo{{Name: "search", Description: "Search issues", InputSchema: []byte(`{"type":"object"}`), Risk: workshop.RiskRead}}
	must(t, st.SetConnectorTools(ctx, f.ws.ID, c.ID, tools, t0.Add(time.Minute), "ok", ""))
	c.Title, c.ApprovalOff, c.RiskOverrides, c.UpdatedAt = "Jira Cloud", true, map[string]string{"search": "external"}, t0.Add(2*time.Minute)
	must(t, st.UpdateConnector(ctx, c))
	got, err := st.GetConnector(ctx, f.ws.ID, c.ID)
	must(t, err)
	if got.Title != "Jira Cloud" || !got.ApprovalOff || got.RiskOverrides["search"] != "external" || got.State != "ok" ||
		len(got.Tools) != 1 || got.Tools[0].Name != "search" || !sameJSON(got.Tools[0].InputSchema, `{"type":"object"}`) ||
		got.ToolsCachedAt == nil {
		t.Fatalf("get: %+v", got)
	}
	list, err := st.ListConnectors(ctx, f.ws.ID)
	must(t, err)
	if len(list) != 1 {
		t.Fatalf("list: %+v", list)
	}
	must(t, st.DeleteConnector(ctx, f.ws.ID, c.ID, t0.Add(time.Hour)))
	if _, err := st.GetConnector(ctx, f.ws.ID, c.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted connector: %v", err)
	}
	must(t, st.InsertConnector(ctx, dup)) // the slug is free again

	// Issue #104: OAuth fields, per-connector lock, and pending PKCE rows.
	oauthConn := workshop.Connector{ID: gen.New(), WorkspaceID: f.ws.ID, Slug: "oauthsrv", Title: "OAuth MCP", Kind: workshop.KindMCP,
		BaseURL: "https://mcp.example.com/oauth", Auth: workshop.AuthOAuth, OAuthClientID: "cid-1", OAuthScopes: "read write",
		OAuthIssuer: "https://auth.example.com", OAuthTokenEndpoint: "https://auth.example.com/token",
		RiskOverrides: map[string]string{}, State: workshop.StateNeedsLogin, CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.InsertConnector(ctx, oauthConn))
	must(t, st.WithConnectorLock(ctx, f.ws.ID, oauthConn.ID, func(ctx context.Context, locked workshop.Connector) error {
		if locked.OAuthClientID != "cid-1" || locked.State != workshop.StateNeedsLogin {
			t.Fatalf("locked connector: %+v", locked)
		}
		return st.SetConnectorState(ctx, f.ws.ID, locked.ID, workshop.StateOK, "", true, t0.Add(3*time.Minute))
	}))
	gotOAuth, err := st.GetConnector(ctx, f.ws.ID, oauthConn.ID)
	must(t, err)
	if gotOAuth.State != workshop.StateOK || !gotOAuth.OAuthNotified || gotOAuth.OAuthIssuer != "https://auth.example.com" ||
		gotOAuth.OAuthTokenEndpoint != "https://auth.example.com/token" {
		t.Fatalf("oauth connector after update: %+v", gotOAuth)
	}
	pending := workshop.OAuthPending{
		ID: gen.New(), WorkspaceID: f.ws.ID, ConnectorID: oauthConn.ID, ActorID: f.human.ID,
		StateHash:      []byte{1, 2, 3, 4, 5, 6, 7, 8},
		VerifierSealed: secretbox.Sealed{KeyID: "k1", Nonce: []byte{9, 10}, Ciphertext: []byte{11, 12}},
		TokenEndpoint:  "https://auth.example.com/token", Scopes: "read", Issuer: "https://auth.example.com",
		RedirectURI: "https://colony.example.com/api/v1/workshop/oauth/callback",
		ExpiresAt:   t0.Add(10 * time.Minute), CreatedAt: t0,
	}
	must(t, st.InsertOAuthPending(ctx, pending))
	gotP, err := st.GetOAuthPendingByHash(ctx, f.ws.ID, pending.StateHash)
	must(t, err)
	if gotP.ID != pending.ID || gotP.TokenEndpoint != pending.TokenEndpoint || !bytes.Equal(gotP.VerifierSealed.Ciphertext, []byte{11, 12}) {
		t.Fatalf("pending get: %+v", gotP)
	}
	must(t, st.DeleteOAuthPending(ctx, f.ws.ID, pending.ID))
	if _, err := st.GetOAuthPendingByHash(ctx, f.ws.ID, pending.StateHash); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted pending still found: %v", err)
	}

	// Issue #107: custom MCP project connector versions & archive reference counting.
	host := hosts.Host{ID: gen.New(), WorkspaceID: f.ws.ID, Name: "dev", Color: "teal", TokenHash: []byte{1, 2, 3, 4},
		State: hosts.StateApproved, OwnerID: f.human.ID, CreatedBy: f.human.ID, CreatedAt: t0}
	must(t, b.Hosts.CreateHost(ctx, host))
	customConn := workshop.Connector{
		ID: gen.New(), WorkspaceID: f.ws.ID, Slug: "myproj", Title: "My Project", Kind: workshop.KindStdio,
		Auth: workshop.AuthNone, HostID: host.ID, Sandbox: true, CustomProject: true, ActiveVersion: 0,
		Args: []string{}, Env: map[string]string{}, SecretEnv: map[string]ids.ID{}, Network: []string{},
		RiskOverrides: map[string]string{}, State: workshop.StateNew, CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0,
	}
	must(t, st.InsertConnector(ctx, customConn))
	cv1 := workshop.ConnectorVersion{
		ID: gen.New(), WorkspaceID: f.ws.ID, ConnectorID: customConn.ID, Version: 1,
		SourceKind: workshop.SourceArchive, ArchiveSHA256: "abc123def456", ArchiveFormat: workshop.ArchiveFormatZip,
		ArchiveSize: 1024, Runtime: workshop.RuntimeNode, InstallCommand: "npm ci", BuildCommand: "npm run build",
		StartCommand: "node", StartArgs: []string{"dist/index.js"}, CreatedBy: f.human.ID, CreatedAt: t0,
	}
	must(t, st.InsertConnectorVersion(ctx, cv1))
	gotCV, err := st.GetConnectorVersion(ctx, f.ws.ID, customConn.ID, 1)
	must(t, err)
	if gotCV.ID != cv1.ID || gotCV.RiskAcceptedAt != nil || gotCV.Runtime != workshop.RuntimeNode || len(gotCV.StartArgs) != 1 {
		t.Fatalf("GetConnectorVersion: %+v", gotCV)
	}
	must(t, st.AcceptConnectorVersionRisk(ctx, f.ws.ID, customConn.ID, 1, f.human.ID, t0.Add(time.Minute)))
	gotCV, err = st.GetConnectorVersion(ctx, f.ws.ID, customConn.ID, 1)
	must(t, err)
	if gotCV.RiskAcceptedBy != f.human.ID || gotCV.RiskAcceptedAt == nil {
		t.Fatalf("AcceptConnectorVersionRisk: %+v", gotCV)
	}
	cvList, err := st.ListConnectorVersions(ctx, f.ws.ID, customConn.ID)
	must(t, err)
	if len(cvList) != 1 {
		t.Fatalf("ListConnectorVersions: %+v", cvList)
	}
	refs, err := st.CountArchiveRefs(ctx, "abc123def456")
	must(t, err)
	if refs != 1 {
		t.Fatalf("CountArchiveRefs: got %d, want 1", refs)
	}
	must(t, st.DeleteConnector(ctx, f.ws.ID, customConn.ID, t0.Add(2*time.Minute)))
	refsAfter, err := st.CountArchiveRefs(ctx, "abc123def456")
	must(t, err)
	if refsAfter != 0 {
		t.Fatalf("CountArchiveRefs after delete: got %d, want 0", refsAfter)
	}
	expiredP := pending
	expiredP.ID = gen.New()
	expiredP.StateHash = []byte{9, 9, 9, 9}
	expiredP.ExpiresAt = t0.Add(-time.Minute)
	must(t, st.InsertOAuthPending(ctx, expiredP))
	swept, err := st.DeleteExpiredOAuthPending(b.System(ctx), t0)
	must(t, err)
	if swept != 1 {
		t.Fatalf("swept=%d, want 1", swept)
	}

	// Issue #106: stdio connector fields round-trip.
	h := hosts.Host{
		ID: gen.New(), WorkspaceID: f.ws.ID, Name: "mcp-host", Color: "blue",
		TokenHash: hosts.Hash("colh_ws_mcp"), State: hosts.StateApproved, CreatedBy: f.human.ID, CreatedAt: t0,
		Report: hosts.Report{Roots: []string{}, Clients: []hosts.Client{}, Rejected: []hosts.Rejected{}},
	}
	must(t, b.Hosts.CreateHost(ctx, h))
	stdioConn := workshop.Connector{
		ID: gen.New(), WorkspaceID: f.ws.ID, Slug: "stdiotest", Title: "Local MCP", Kind: workshop.KindStdio,
		Auth: workshop.AuthNone, HostID: h.ID, Command: "npx", Args: []string{"-y", "mcp-server"},
		Env: map[string]string{"FOO": "bar"}, SecretEnv: map[string]ids.ID{"TOKEN": gen.New()},
		Sandbox: true, Network: []string{"api.example.com:443"},
		RiskOverrides: map[string]string{}, State: workshop.StateNew, CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0,
	}
	must(t, st.InsertConnector(ctx, stdioConn))
	gotStdio, err := st.GetConnector(ctx, f.ws.ID, stdioConn.ID)
	must(t, err)
	if gotStdio.Kind != workshop.KindStdio || gotStdio.HostID != h.ID || gotStdio.Command != "npx" ||
		len(gotStdio.Args) != 2 || gotStdio.Env["FOO"] != "bar" || gotStdio.SecretEnv["TOKEN"] != stdioConn.SecretEnv["TOKEN"] ||
		!gotStdio.Sandbox || len(gotStdio.Network) != 1 {
		t.Fatalf("stdio connector round-trip: %+v", gotStdio)
	}

	g := workshop.Grant{ID: gen.New(), WorkspaceID: f.ws.ID, AgentID: f.agent.ID, TargetKind: workshop.TargetConnector,
		TargetID: dup.ID, GrantedBy: f.human.ID, CreatedAt: t0}
	must(t, st.InsertGrant(ctx, g))
	if err := st.InsertGrant(ctx, workshop.Grant{ID: gen.New(), WorkspaceID: f.ws.ID, AgentID: f.agent.ID,
		TargetKind: workshop.TargetConnector, TargetID: dup.ID, GrantedBy: f.human.ID, CreatedAt: t0}); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("second live grant: %v", err)
	}
	w := workshop.Grant{ID: gen.New(), WorkspaceID: f.ws.ID, AgentID: f.agent.ID, TargetKind: workshop.TargetWorkshop,
		GrantedBy: f.human.ID, CreatedAt: t0.Add(time.Second)}
	must(t, st.InsertGrant(ctx, w))
	mine, err := st.GrantsForAgent(ctx, f.ws.ID, f.agent.ID)
	must(t, err)
	if len(mine) != 2 || mine[1].TargetID != ids.Nil {
		t.Fatalf("grants for agent: %+v", mine)
	}
	must(t, st.RevokeGrantsForTarget(ctx, f.ws.ID, workshop.TargetConnector, dup.ID, t0.Add(time.Hour)))
	all, err := st.ListGrants(ctx, f.ws.ID)
	must(t, err)
	if len(all) != 1 || all[0].ID != w.ID {
		t.Fatalf("after revoking the connector's grants: %+v", all)
	}
	must(t, st.RevokeGrant(ctx, f.ws.ID, w.ID, t0.Add(time.Hour)))
	if err := st.RevokeGrant(ctx, f.ws.ID, w.ID, t0.Add(time.Hour)); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("second revoke: %v", err)
	}

	for i := 0; i < 3; i++ {
		must(t, st.InsertToolCall(ctx, workshop.ToolCall{ID: gen.New(), WorkspaceID: f.ws.ID, ActorID: f.agent.ID,
			TargetKind: workshop.TargetConnector, TargetID: dup.ID, Tool: "search", Risk: workshop.RiskRead,
			StartedAt: t0.Add(time.Duration(i) * time.Minute), DurationMS: 5, InBytes: 10, OutBytes: 20, Outcome: workshop.OutcomeOK}))
	}
	calls, err := st.ListToolCalls(ctx, f.ws.ID, nil, nil, 2)
	must(t, err)
	if len(calls) != 2 || !calls[0].StartedAt.Equal(t0.Add(2*time.Minute)) || calls[0].OutBytes != 20 {
		t.Fatalf("calls: %+v", calls)
	}
	before := calls[1].StartedAt
	older, err := st.ListToolCalls(ctx, f.ws.ID, &dup.ID, &before, 10)
	must(t, err)
	if len(older) != 1 || !older[0].StartedAt.Equal(t0) {
		t.Fatalf("older calls: %+v", older)
	}
}

// sameJSON compares JSON by value (Postgres jsonb reformats it).
func sameJSON(a []byte, b string) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// testExtensions: extensions (unique live slug, update, error counters,
// soft delete), immutable versions, approvals, the store, the call count.
func testExtensions(t *testing.T, b Backend) {
	f := setup(t, b)
	ctx := db.WithWorkspace(context.Background(), f.ws.ID)
	st := b.Workshop
	e := workshop.Extension{ID: gen.New(), WorkspaceID: f.ws.ID, Slug: "hello", Title: "Hello", MaintainerID: f.human.ID,
		BotID: f.agent.ID, State: workshop.StateDraft, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.InsertExtension(ctx, e))
	dup := e
	dup.ID = gen.New()
	if err := st.InsertExtension(ctx, dup); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("duplicate slug: %v", err)
	}
	m := workshop.Manifest{Store: []string{"visits"}, Tools: []workshop.ManifestTool{{Name: "greet", Kind: workshop.ToolJS, Risk: workshop.RiskRead,
		Input: json.RawMessage(`{"type":"object"}`), Fn: "greet"}}}
	v := workshop.Version{ID: gen.New(), WorkspaceID: f.ws.ID, ExtensionID: e.ID, Version: 1, Manifest: m, Source: "src",
		Bundle: "bundle", BundleSHA256: "abc", CreatedBy: f.human.ID, CreatedAt: t0}
	must(t, st.InsertVersion(ctx, v))
	if err := st.InsertVersion(ctx, v); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("same version twice: %v", err)
	}
	v2 := v
	v2.ID, v2.Version, v2.CreatedAt = gen.New(), 2, t0.Add(time.Minute)
	must(t, st.InsertVersion(ctx, v2))
	got, err := st.GetVersion(ctx, f.ws.ID, e.ID, 1)
	must(t, err)
	if got.Source != "src" || got.Bundle != "bundle" || len(got.Manifest.Tools) != 1 || got.Manifest.Tools[0].Fn != "greet" {
		t.Fatalf("version: %+v", got)
	}
	list, err := st.ListVersions(ctx, f.ws.ID, e.ID)
	must(t, err)
	if len(list) != 2 || list[0].Version != 2 || list[0].Bundle != "" || list[0].Source != "" {
		t.Fatalf("versions (newest first, without code): %+v", list)
	}
	must(t, st.InsertApproval(ctx, workshop.Approval{ID: gen.New(), WorkspaceID: f.ws.ID, ExtensionID: e.ID, Version: 1,
		DecidedBy: f.human.ID, Diff: workshop.Diff{NewStore: []string{"visits"}, CodeChanged: true}, CreatedAt: t0}))
	as, err := st.ListApprovals(ctx, f.ws.ID, e.ID)
	must(t, err)
	if len(as) != 1 || as[0].Diff.NewStore[0] != "visits" {
		t.Fatalf("approvals: %+v", as)
	}
	e.State, e.LiveVersion, e.ApprovalOff, e.UpdatedAt = workshop.StateLive, 1, true, t0.Add(time.Hour)
	must(t, st.UpdateExtension(ctx, e))
	must(t, st.SetExtensionErrors(ctx, f.ws.ID, e.ID, 3, []time.Time{t0, t0.Add(time.Second)}))
	ge, err := st.GetExtension(ctx, f.ws.ID, e.ID)
	must(t, err)
	if ge.State != workshop.StateLive || ge.LiveVersion != 1 || !ge.ApprovalOff || ge.ConsecutiveErrors != 3 || len(ge.RecentErrors) != 2 {
		t.Fatalf("extension: %+v", ge)
	}

	doc := func(id, data string) workshop.StoreDoc {
		return workshop.StoreDoc{WorkspaceID: f.ws.ID, ExtensionID: e.ID, Collection: "visits", DocID: id, Data: json.RawMessage(data),
			SizeBytes: len(data), UpdatedAt: t0}
	}
	must(t, st.PutDoc(ctx, doc("b", `{"n":1}`)))
	must(t, st.PutDoc(ctx, doc("a", `{"n":2}`)))
	must(t, st.PutDoc(ctx, doc("b", `{"n":10}`)))
	d, err := st.GetDoc(ctx, f.ws.ID, e.ID, "visits", "b")
	must(t, err)
	if !sameJSON(d.Data, `{"n":10}`) {
		t.Fatalf("doc: %s", d.Data)
	}
	ds, err := st.ListDocs(ctx, f.ws.ID, e.ID, "visits", "a", 10)
	must(t, err)
	if len(ds) != 1 || ds[0].DocID != "b" {
		t.Fatalf("list after a: %+v", ds)
	}
	n, size, err := st.StoreUsage(ctx, f.ws.ID, e.ID)
	must(t, err)
	if n != 2 || size != len(`{"n":10}`)+len(`{"n":2}`) {
		t.Fatalf("usage: %d %d", n, size)
	}
	must(t, st.DeleteDoc(ctx, f.ws.ID, e.ID, "visits", "a"))
	if _, err := st.GetDoc(ctx, f.ws.ID, e.ID, "visits", "a"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted doc: %v", err)
	}

	for i, outcome := range []string{workshop.OutcomeOK, workshop.OutcomeDenied, workshop.OutcomeError} {
		must(t, st.InsertToolCall(ctx, workshop.ToolCall{ID: gen.New(), WorkspaceID: f.ws.ID, ActorID: f.agent.ID,
			TargetKind: workshop.TargetExtension, TargetID: e.ID, Tool: "greet", Risk: workshop.RiskRead,
			StartedAt: t0.Add(time.Duration(i) * time.Minute), Outcome: outcome}))
	}
	if c, err := st.CountCallsSince(ctx, f.ws.ID, t0); err != nil || c != 2 {
		t.Fatalf("calls since (denied ones do not count): %d %v", c, err)
	}

	must(t, st.DeleteExtension(ctx, f.ws.ID, e.ID, t0.Add(2*time.Hour)))
	if _, err := st.GetExtension(ctx, f.ws.ID, e.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted extension: %v", err)
	}
	must(t, st.InsertExtension(ctx, dup)) // the slug is free again
}

// testRoutines: routine state (upsert keeps one row per routine, due,
// webhook hash) and the run queue (claimed once, finished).
func testRoutines(t *testing.T, b Backend) {
	f := setup(t, b)
	ctx := db.WithWorkspace(context.Background(), f.ws.ID)
	st := b.Workshop
	e := workshop.Extension{ID: gen.New(), WorkspaceID: f.ws.ID, Slug: "rt", Title: "Rt", MaintainerID: f.human.ID,
		BotID: f.agent.ID, State: workshop.StateLive, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.InsertExtension(ctx, e))
	next := t0.Add(time.Hour)
	rs := workshop.RoutineState{ID: gen.New(), WorkspaceID: f.ws.ID, ExtensionID: e.ID, Routine: "daily", NextRunAt: &next}
	must(t, st.UpsertRoutineState(ctx, rs))
	later := t0.Add(2 * time.Hour)
	must(t, st.UpsertRoutineState(ctx, workshop.RoutineState{ID: gen.New(), WorkspaceID: f.ws.ID, ExtensionID: e.ID, Routine: "daily", NextRunAt: &later}))
	list, err := st.ListRoutineStates(ctx, f.ws.ID, e.ID)
	must(t, err)
	if len(list) != 1 || list[0].ID != rs.ID || !list[0].NextRunAt.Equal(later) {
		t.Fatalf("upsert: %+v", list)
	}
	sys := b.System(ctx)
	if due, _ := st.DueRoutines(sys, t0, 10); len(due) != 0 {
		t.Fatalf("due too early: %+v", due)
	}
	due, err := st.DueRoutines(sys, later, 10)
	must(t, err)
	if len(due) != 1 {
		t.Fatalf("due: %+v", due)
	}
	must(t, st.SetRoutineNext(ctx, f.ws.ID, rs.ID, nil, &later))
	must(t, st.SetRoutineWebhook(ctx, f.ws.ID, rs.ID, []byte{1, 2, 3}))
	got, err := st.GetRoutineState(ctx, f.ws.ID, rs.ID)
	must(t, err)
	if got.NextRunAt != nil || got.LastRunAt == nil || len(got.WebhookTokenHash) != 3 {
		t.Fatalf("state: %+v", got)
	}
	run := workshop.RoutineRun{ID: gen.New(), WorkspaceID: f.ws.ID, ExtensionID: e.ID, Routine: "daily", Trigger: workshop.TriggerCron,
		Input: json.RawMessage(`{"kind":"cron"}`), CreatedAt: t0}
	must(t, st.InsertRoutineRun(ctx, run))
	claimed, err := st.ClaimRoutineRuns(sys, t0, 10)
	must(t, err)
	if len(claimed) != 1 || claimed[0].State != workshop.RunRunning {
		t.Fatalf("claim: %+v", claimed)
	}
	if again, _ := st.ClaimRoutineRuns(sys, t0, 10); len(again) != 0 {
		t.Fatalf("claimed twice: %+v", again)
	}
	must(t, st.FinishRoutineRun(ctx, f.ws.ID, run.ID, workshop.RunFailed, "boom", ids.Nil, t0.Add(time.Minute)))
	runs, err := st.ListRoutineRuns(ctx, f.ws.ID, e.ID, 10)
	must(t, err)
	if len(runs) != 1 || runs[0].State != workshop.RunFailed || runs[0].Error != "boom" || runs[0].FinishedAt == nil {
		t.Fatalf("runs: %+v", runs)
	}

	// Automations (#108): CRUD, conditional ClaimRoutineState, runs, retention.
	auto := workshop.Automation{
		ID: gen.New(), WorkspaceID: f.ws.ID, CreatedBy: f.human.ID, Title: "Daily report",
		State:     workshop.AutoActive,
		Trigger:   workshop.AutomationTrigger{Kind: workshop.TriggerCron, Cron: "0 9 * * *", Timezone: "Europe/Budapest", CatchUp: "once"},
		Action:    workshop.AutomationAction{Kind: workshop.ActionPostMessage, Body: "hello"},
		Output:    workshop.AutomationOutput{ChannelID: f.channel.ID},
		CreatedAt: t0, UpdatedAt: t0,
	}
	must(t, st.InsertAutomation(ctx, auto))
	gotAuto, err := st.GetAutomation(ctx, f.ws.ID, auto.ID)
	must(t, err)
	if gotAuto.Title != "Daily report" || gotAuto.Action.Body != "hello" {
		t.Fatalf("GetAutomation: %+v", gotAuto)
	}
	auto.Title = "Daily report v2"
	auto.UpdatedAt = t0.Add(time.Minute)
	must(t, st.UpdateAutomation(ctx, auto))
	autos, err := st.ListAutomations(ctx, f.ws.ID)
	must(t, err)
	if len(autos) != 1 || autos[0].Title != "Daily report v2" {
		t.Fatalf("ListAutomations: %+v", autos)
	}
	dueAt := t0.Add(time.Hour)
	ast := workshop.RoutineState{ID: gen.New(), WorkspaceID: f.ws.ID, AutomationID: auto.ID, Routine: "automation", NextRunAt: &dueAt}
	must(t, st.UpsertAutomationRoutineState(ctx, ast))
	gotAST, err := st.GetRoutineStateByAutomation(ctx, f.ws.ID, auto.ID)
	must(t, err)
	if gotAST.AutomationID != auto.ID || gotAST.NextRunAt == nil || !gotAST.NextRunAt.Equal(dueAt) {
		t.Fatalf("GetRoutineStateByAutomation: %+v", gotAST)
	}
	nextDue := dueAt.Add(24 * time.Hour)
	ok, err := st.ClaimRoutineState(ctx, f.ws.ID, ast.ID, dueAt, &nextDue, dueAt)
	must(t, err)
	if !ok {
		t.Fatal("first ClaimRoutineState should succeed")
	}
	ok2, err := st.ClaimRoutineState(ctx, f.ws.ID, ast.ID, dueAt, &nextDue, dueAt)
	must(t, err)
	if ok2 {
		t.Fatal("second ClaimRoutineState for same dueAt must fail")
	}
	msgID := gen.New()
	arun := workshop.RoutineRun{ID: gen.New(), WorkspaceID: f.ws.ID, AutomationID: auto.ID, Routine: auto.Title,
		Trigger: workshop.TriggerCron, Input: json.RawMessage(`{"kind":"cron"}`), DueAt: &dueAt, Manual: true, CreatedAt: t0.Add(-100 * 24 * time.Hour)}
	must(t, st.InsertRoutineRun(ctx, arun))
	must(t, st.SetRoutineRunState(ctx, f.ws.ID, arun.ID, workshop.RunAwaitingApproval))
	must(t, st.FinishRoutineRun(ctx, f.ws.ID, arun.ID, workshop.RunDone, "", msgID, t0))
	must(t, st.RecordAutomationRun(ctx, f.ws.ID, auto.ID, t0, msgID, ""))
	must(t, st.SetAutomationFailureState(ctx, f.ws.ID, auto.ID, 3, true))
	aruns, err := st.ListAutomationRuns(ctx, f.ws.ID, auto.ID, 10)
	must(t, err)
	if len(aruns) != 1 || aruns[0].MessageID != msgID || !aruns[0].Manual || aruns[0].State != workshop.RunDone {
		t.Fatalf("ListAutomationRuns: %+v", aruns)
	}
	deleted, err := st.DeleteRoutineRunsBefore(sys, t0.Add(-90*24*time.Hour))
	must(t, err)
	if deleted != 1 {
		t.Fatalf("DeleteRoutineRunsBefore: got %d, want 1", deleted)
	}
	must(t, st.DeleteAutomation(ctx, f.ws.ID, auto.ID, t0.Add(2*time.Minute)))
	if _, err := st.GetAutomation(ctx, f.ws.ID, auto.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted automation should not be found: %v", err)
	}

	// Agent drafts (#111): CountOpenDraftsByAgent, ListAutomationsByDrafter, GetAutomationByApproval, ActivateDraftAutomation, ExpireDraftAutomations.
	appReq := approval.ApprovalRequest{ID: gen.New(), WorkspaceID: f.ws.ID, AgentID: f.agent.ID, ChannelID: f.channel.ID,
		ToolName: "automation_draft", Input: "{}", State: approval.StatePending, CreatedAt: t0, ExpiresAt: t0.Add(7 * 24 * time.Hour)}
	must(t, b.Approval.Create(ctx, appReq))
	expFuture := t0.Add(7 * 24 * time.Hour)
	expPast := t0.Add(-time.Hour)
	draft1 := workshop.Automation{
		ID: gen.New(), WorkspaceID: f.ws.ID, CreatedBy: f.agent.ID, DraftedBy: f.agent.ID,
		Title: "Draft 1", State: workshop.AutoDraft, DraftOp: workshop.DraftOpCreate,
		Trigger: auto.Trigger, Action: auto.Action, Output: auto.Output,
		ApprovalID: appReq.ID, ExpiresAt: &expFuture, CreatedAt: t0, UpdatedAt: t0,
	}
	draftOld := draft1
	draftOld.ID, draftOld.Title, draftOld.ApprovalID, draftOld.ExpiresAt = gen.New(), "Expired Draft", ids.Nil, &expPast
	must(t, st.InsertAutomation(ctx, draft1))
	must(t, st.InsertAutomation(ctx, draftOld))
	cnt, err := st.CountOpenDraftsByAgent(ctx, f.ws.ID, f.agent.ID, t0)
	must(t, err)
	if cnt != 1 {
		t.Fatalf("CountOpenDraftsByAgent: got %d, want 1", cnt)
	}
	byApp, err := st.GetAutomationByApproval(ctx, f.ws.ID, appReq.ID)
	must(t, err)
	if byApp.ID != draft1.ID {
		t.Fatalf("GetAutomationByApproval: %+v", byApp)
	}
	must(t, st.ActivateDraftAutomation(ctx, f.ws.ID, draft1.ID, f.human.ID, t0.Add(time.Minute)))
	actAuto, err := st.GetAutomation(ctx, f.ws.ID, draft1.ID)
	must(t, err)
	if actAuto.State != workshop.AutoActive || actAuto.CreatedBy != f.human.ID || actAuto.DraftedBy != f.agent.ID {
		t.Fatalf("after ActivateDraftAutomation: %+v", actAuto)
	}
	byDrafter, err := st.ListAutomationsByDrafter(ctx, f.ws.ID, f.agent.ID)
	must(t, err)
	if len(byDrafter) != 2 {
		t.Fatalf("ListAutomationsByDrafter: %+v", byDrafter)
	}
	expired, err := st.ExpireDraftAutomations(sys, t0)
	must(t, err)
	if expired != 1 {
		t.Fatalf("ExpireDraftAutomations: got %d, want 1", expired)
	}

	// Atomic draft activation: if UpsertAutomationRoutineState fails once,
	// the draft stays untouched (rolled back on Postgres) and retrying the
	// approval event produces an active, runnable automation with RoutineState.
	testDraftActivationAtomicRetry(t, b, f, ctx, sys)
}

type failOnceRoutineStateStore struct {
	workshop.Store
	t               *testing.T
	failNextUpsert  bool
	sawUpsertInTx   bool
	sawActivateInTx bool
}

func (s *failOnceRoutineStateStore) UpsertAutomationRoutineState(ctx context.Context, st workshop.RoutineState) error {
	if !db.InTransaction(ctx) {
		s.t.Errorf("UpsertAutomationRoutineState must run inside Tx.InTx")
	}
	s.sawUpsertInTx = true
	if s.failNextUpsert {
		s.failNextUpsert = false
		return errors.New("injected routine_state failure")
	}
	return s.Store.UpsertAutomationRoutineState(ctx, st)
}

func (s *failOnceRoutineStateStore) ActivateDraftAutomation(ctx context.Context, workspaceID, id, approverID ids.ID, now time.Time) error {
	if !db.InTransaction(ctx) {
		s.t.Errorf("ActivateDraftAutomation must run inside Tx.InTx")
	}
	s.sawActivateInTx = true
	return s.Store.ActivateDraftAutomation(ctx, workspaceID, id, approverID, now)
}

func testDraftActivationAtomicRetry(t *testing.T, b Backend, f fixture, ctx, sys context.Context) {
	t.Helper()
	appReq := approval.ApprovalRequest{
		ID: gen.New(), WorkspaceID: f.ws.ID, AgentID: f.agent.ID, ChannelID: f.channel.ID,
		ToolName: "automation_draft", Input: "{}", State: approval.StateAllowed,
		CreatedAt: t0, ExpiresAt: t0.Add(7 * 24 * time.Hour),
	}
	must(t, b.Approval.Create(ctx, appReq))
	expFuture := t0.Add(7 * 24 * time.Hour)
	draft := workshop.Automation{
		ID: gen.New(), WorkspaceID: f.ws.ID, CreatedBy: f.agent.ID, DraftedBy: f.agent.ID,
		Title: "Atomic retry draft", State: workshop.AutoDraft, DraftOp: workshop.DraftOpCreate,
		Trigger:    workshop.AutomationTrigger{Kind: workshop.TriggerCron, Cron: "0 9 * * *", Timezone: "UTC", CatchUp: "once"},
		Action:     workshop.AutomationAction{Kind: workshop.ActionPostMessage, Body: "hello"},
		Output:     workshop.AutomationOutput{ChannelID: f.channel.ID},
		ApprovalID: appReq.ID, ExpiresAt: &expFuture, CreatedAt: t0, UpdatedAt: t0,
	}
	must(t, b.Workshop.InsertAutomation(ctx, draft))

	wrapped := &failOnceRoutineStateStore{Store: b.Workshop, t: t, failNextUpsert: true}
	fc := clock.NewManual(t0)
	svc := &workshop.Service{
		Store:     wrapped,
		Directory: b.Identity,
		Events:    b.Events,
		Tx:        b.Tx,
		IDs:       gen,
		Clock:     fc,
	}
	payload, err := json.Marshal(approval.ApprovalDecided{
		ApprovalID: appReq.ID.String(),
		State:      approval.StateAllowed,
		DecidedBy:  f.human.ID.String(),
	})
	must(t, err)
	ev := eventlog.Event{
		WorkspaceID: f.ws.ID,
		Type:        approval.EventApprovalDecided,
		Payload:     payload,
	}

	// First delivery fails on UpsertAutomationRoutineState; draft must remain draft.
	if err := svc.HandleEvent(ctx, ev); err == nil {
		t.Fatal("expected first HandleEvent to fail on injected routine_state error")
	}
	stillDraft, err := b.Workshop.GetAutomation(ctx, f.ws.ID, draft.ID)
	must(t, err)
	if stillDraft.State != workshop.AutoDraft {
		t.Fatalf("after failed activation, state=%q, want %q", stillDraft.State, workshop.AutoDraft)
	}
	if _, err := b.Workshop.GetRoutineStateByAutomation(ctx, f.ws.ID, draft.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("expected no routine_state after failed activation, got %v", err)
	}

	// Retry succeeds atomically and leaves a runnable automation.
	must(t, svc.HandleEvent(ctx, ev))
	if !wrapped.sawUpsertInTx || !wrapped.sawActivateInTx {
		t.Fatalf("expected both store writes inside Tx.InTx: upsert=%v activate=%v", wrapped.sawUpsertInTx, wrapped.sawActivateInTx)
	}
	active, err := b.Workshop.GetAutomation(ctx, f.ws.ID, draft.ID)
	must(t, err)
	if active.State != workshop.AutoActive || active.CreatedBy != f.human.ID {
		t.Fatalf("after retry activation: %+v", active)
	}
	rst, err := b.Workshop.GetRoutineStateByAutomation(ctx, f.ws.ID, draft.ID)
	must(t, err)
	if rst.NextRunAt == nil {
		t.Fatal("expected NextRunAt to be populated after retry activation")
	}
	// Advance clock past NextRunAt and verify TickRoutines claims a run.
	fc.Advance(rst.NextRunAt.Sub(fc.Now()) + time.Minute)
	claimed, err := svc.TickRoutines(sys)
	must(t, err)
	if claimed != 1 {
		t.Fatalf("expected TickRoutines to claim 1 run, got %d", claimed)
	}
	runs, err := b.Workshop.ListAutomationRuns(ctx, f.ws.ID, draft.ID, 10)
	must(t, err)
	if len(runs) != 1 {
		t.Fatalf("expected 1 claimed run after retry activation, got %d", len(runs))
	}
}
