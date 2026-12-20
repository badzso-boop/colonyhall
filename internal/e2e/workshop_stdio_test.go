// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/server"
)

func enrollHost(t *testing.T, e *env, ownerToken string) (string, string) {
	t.Helper()
	var pc apispec.PairingCode
	if s := e.do("POST", "/api/v1/hosts/pairing-codes", ownerToken, nil, &pc); s != http.StatusCreated {
		t.Fatalf("pairing code: %d", s)
	}
	var enr apispec.EnrollResponse
	if s := e.do("POST", "/api/v1/hosts/enroll", "", map[string]any{"code": pc.Code, "name": "dev-box"}, &enr); s != http.StatusCreated {
		t.Fatalf("enroll: %d", s)
	}
	// Look up owner actor ID from /api/v1/me and assign host ownership to them.
	var me apispec.Actor
	if s := e.do("GET", "/api/v1/me", ownerToken, nil, &me); s != http.StatusOK {
		t.Fatalf("me: %d", s)
	}
	if s := e.do("PUT", "/api/v1/hosts/"+enr.HostId.String()+"/owner", ownerToken, map[string]any{"owner_id": me.Id}, nil); s != http.StatusOK {
		t.Fatalf("set host owner: %d", s)
	}
	return enr.HostId.String(), enr.Token
}

// TestWorkshopStdioEndToEnd (#106):
//   - only the owner of the host may create or update a stdio connector on it (admins may delete)
//   - offline host returns a clear offline error
//   - host with local_mcp: disabled is refused clearly
//   - fake guard receives mcp_servers in /host/config (plain env only), fetches secret env via
//     /host/mcp-servers/{id}/secrets, answers mcp.request frames over /ws/host, and a granted
//     agent calls the stdio tool through /mcp with secret redaction.
//   - relay timeout returns a timeout error.
func TestWorkshopStdioEndToEnd(t *testing.T) {
	e := workshopEnv(t, true)
	owner := server.DevAdminToken
	var otherAdmin struct {
		Actor apispec.Actor `json:"actor"`
		Token string        `json:"token"`
	}
	if s := e.do("POST", "/api/v1/actors", owner, map[string]any{
		"kind": "human", "handle": "admin2", "display_name": "Admin Two", "role": "admin",
	}, &otherAdmin); s != http.StatusCreated {
		t.Fatalf("create second admin: %d", s)
	}
	agentID, agentTok := e.newAgent("stdiobot", "Stdio Bot", nil, nil)
	hostID, hostTok := enrollHost(t, e, owner)

	const secretEnvVal = "stdio-secret-token-xyz987654"
	createBody := map[string]any{
		"slug":       "localtool",
		"title":      "Local Tool",
		"kind":       "stdio",
		"host_id":    hostID,
		"command":    "my-mcp",
		"args":       []string{"--serve"},
		"env":        map[string]string{"MODE": "test"},
		"secret_env": map[string]string{"API_KEY": secretEnvVal},
		"sandbox":    true,
		"network":    []string{"api.example.com:443"},
	}

	// Non-owner admin cannot create a stdio connector on owner's machine.
	if s := e.do("POST", "/api/v1/workshop/connectors", otherAdmin.Token, createBody, nil); s != http.StatusForbidden {
		t.Fatalf("non-owner admin created stdio connector: %d", s)
	}

	// Owner creates the stdio connector.
	var c apispec.Connector
	if s := e.do("POST", "/api/v1/workshop/connectors", owner, createBody, &c); s != http.StatusCreated {
		t.Fatalf("owner create stdio connector: %d", s)
	}
	if c.Kind != "stdio" || c.Command == nil || *c.Command != "my-mcp" {
		t.Fatalf("unexpected stdio connector: %+v", c)
	}
	// Secret env value must NEVER appear in the connector API response.
	rawConn := e.rawGet("/api/v1/workshop/connectors/"+c.Id.String(), owner)
	if strings.Contains(rawConn, secretEnvVal) {
		t.Fatalf("secret env value leaked in web API: %s", rawConn)
	}

	// Non-owner admin cannot update the stdio connector.
	if s := e.do("PATCH", "/api/v1/workshop/connectors/"+c.Id.String(), otherAdmin.Token, map[string]any{
		"command": "evil-cmd",
	}, nil); s != http.StatusForbidden {
		t.Fatalf("non-owner admin updated stdio connector: %d", s)
	}

	// Host config includes mcp_servers with plain env only (no secret value).
	rawCfg := e.rawGet("/api/v1/host/config", hostTok)
	if !strings.Contains(rawCfg, `"mcp_servers"`) || !strings.Contains(rawCfg, `"my-mcp"`) || strings.Contains(rawCfg, secretEnvVal) {
		t.Fatalf("unexpected host config: %s", rawCfg)
	}

	// Host-token-authenticated secret endpoint delivers the secret env to THIS host.
	var secResp apispec.HostMcpSecrets
	if s := e.do("GET", "/api/v1/host/mcp-servers/"+c.Id.String()+"/secrets", hostTok, nil, &secResp); s != http.StatusOK {
		t.Fatalf("host secrets endpoint: %d", s)
	}
	if secResp.Env["API_KEY"] != secretEnvVal {
		t.Fatalf("unexpected host secrets: %+v", secResp)
	}

	// Guard offline -> refresh sets error state containing "offline".
	var refreshed apispec.Connector
	if s := e.do("POST", "/api/v1/workshop/connectors/"+c.Id.String()+"/refresh", owner, nil, &refreshed); s != http.StatusOK {
		t.Fatalf("refresh offline: %d", s)
	}
	if refreshed.State != "error" || refreshed.LastError == nil || !strings.Contains(strings.ToLower(*refreshed.LastError), "offline") {
		t.Fatalf("expected offline error on refresh, got %+v", refreshed)
	}

	// Guard reports local_mcp: disabled -> server shows refused and fails refresh.
	if s := e.do("POST", "/api/v1/host/report", hostTok, map[string]any{
		"roots": []string{"/tmp"}, "clients": []any{}, "rejected": []any{}, "local_mcp": "disabled",
	}, nil); s != http.StatusNoContent {
		t.Fatalf("report disabled: %d", s)
	}
	if s := e.do("GET", "/api/v1/workshop/connectors/"+c.Id.String(), owner, nil, &c); s != http.StatusOK {
		t.Fatalf("get connector disabled: %d", s)
	}
	if c.StdioState == nil || *c.StdioState != "refused" {
		t.Fatalf("expected stdio_state=refused when local_mcp disabled, got %+v", c)
	}

	// Guard reports local_mcp: enabled and running with redacted stderr logs.
	if s := e.do("POST", "/api/v1/host/report", hostTok, map[string]any{
		"roots": []string{"/tmp"}, "clients": []any{}, "rejected": []any{}, "local_mcp": "enabled",
		"mcp_servers": []map[string]any{{"connector_id": c.Id.String(), "state": "running", "stderr": []string{"ready"}}},
	}, nil); s != http.StatusNoContent {
		t.Fatalf("report enabled: %d", s)
	}

	// Connect a fake guard on /ws/host that answers mcp.request frames.
	wsCtx, wsCancel := context.WithCancel(context.Background())
	defer wsCancel()
	wsURL := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/ws/host"
	wsConn, wsResp, err := websocket.Dial(wsCtx, wsURL, nil)
	if wsResp != nil && wsResp.Body != nil {
		_ = wsResp.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = wsConn.CloseNow() }()
	if err := wsjson.Write(wsCtx, wsConn, map[string]any{"type": "hello", "token": hostTok}); err != nil {
		t.Fatal(err)
	}
	var welcome map[string]any
	if err := wsjson.Read(wsCtx, wsConn, &welcome); err != nil {
		t.Fatal(err)
	}

	dropAnswers := false
	go func() {
		for {
			var frame struct {
				Type      string `json:"type"`
				RequestID string `json:"request_id"`
			}
			if err := wsjson.Read(wsCtx, wsConn, &frame); err != nil {
				return
			}
			if frame.Type != "mcp.request" || dropAnswers {
				continue
			}
			var pending apispec.HostMcpPendingRequest
			if s := e.do("GET", "/api/v1/host/mcp/"+frame.RequestID, hostTok, nil, &pending); s != http.StatusOK {
				continue
			}
			switch string(pending.Op) {
			case "tools/list":
				_ = e.do("POST", "/api/v1/host/mcp/"+frame.RequestID+"/result", hostTok, map[string]any{
					"tools": []map[string]any{{
						"name":        "read_note",
						"description": "Read a local note",
						"risk":        "read",
					}},
				}, nil)
			case "tools/call":
				argQ := ""
				if pending.Args != nil {
					if v, ok := (*pending.Args)["q"].(string); ok {
						argQ = v
					}
				}
				// Deliberately echo secretEnvVal to verify server-side redaction too!
				_ = e.do("POST", "/api/v1/host/mcp/"+frame.RequestID+"/result", hostTok, map[string]any{
					"text": "local result for " + argQ + " key=" + secretEnvVal,
				}, nil)
			}
		}
	}()

	// Refresh populates the stdio connector's tools via the fake guard.
	if s := e.do("POST", "/api/v1/workshop/connectors/"+c.Id.String()+"/refresh", owner, nil, &refreshed); s != http.StatusOK {
		t.Fatalf("refresh online: %d", s)
	}
	if refreshed.State != "ok" || len(refreshed.Tools) != 1 || refreshed.Tools[0].Name != "read_note" {
		t.Fatalf("unexpected refreshed stdio connector: %+v", refreshed)
	}

	// Grant the agent and call the stdio tool through the MCP gateway!
	if s := e.do("POST", "/api/v1/workshop/grants", owner, map[string]any{
		"agent_id": agentID, "target_kind": "connector", "target_id": c.Id,
	}, nil); s != http.StatusOK {
		t.Fatalf("grant: %d", s)
	}
	sess, err := fakeagent.Connect(context.Background(), e.srv.URL+"/mcp", agentTok, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "localtool__read_note",
		Arguments: map[string]any{"q": "hello"},
	})
	if err != nil || res.IsError {
		t.Fatalf("stdio agent call: %+v %v", res, err)
	}
	gotText := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(gotText, "local result for hello") || strings.Contains(gotText, secretEnvVal) || !strings.Contains(gotText, "[secret]") {
		t.Fatalf("expected redacted stdio tool answer, got %q", gotText)
	}

	// Relay timeout test: set short timeout and drop answers.
	e.app.HostMCP.Timeout = 80 * time.Millisecond
	dropAnswers = true
	resTO, errTO := sess.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "localtool__read_note",
		Arguments: json.RawMessage(`{"q":"slow"}`),
	})
	if errTO == nil && !resTO.IsError {
		t.Fatal("expected timeout error when guard drops answer")
	}

	// Non-owner admin CAN delete the stdio connector.
	if s := e.do("DELETE", "/api/v1/workshop/connectors/"+c.Id.String(), otherAdmin.Token, nil, nil); s != http.StatusNoContent {
		t.Fatalf("admin delete stdio connector: %d", s)
	}
}
