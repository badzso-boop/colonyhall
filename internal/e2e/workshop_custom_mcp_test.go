// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/guard"
	"colonyhall/internal/server"
)

func buildTestZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func postMultipart(t *testing.T, url, token string, fields map[string]string, filename string, fileBytes []byte, dst any) int {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(fileBytes); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if dst != nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, dst)
	}
	return resp.StatusCode
}

func e2eNodeMCPServer(tag string) string {
	return `const readline = require("readline");
const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on("line", (line) => {
  if (!line.trim()) return;
  let msg;
  try { msg = JSON.parse(line); } catch { return; }
  if (msg.method === "initialize") {
    process.stdout.write(JSON.stringify({
      jsonrpc: "2.0", id: msg.id,
      result: { protocolVersion: (msg.params && msg.params.protocolVersion) || "2025-06-18", capabilities: { tools: {} }, serverInfo: { name: "e2e-node", version: "1.0.0" } }
    }) + "\n");
  } else if (msg.method === "tools/list") {
    process.stdout.write(JSON.stringify({
      jsonrpc: "2.0", id: msg.id,
      result: { tools: [
        { name: "hello", description: "Hello tool", inputSchema: { type: "object", properties: { name: { type: "string" } } }, annotations: { readOnlyHint: true } }
      ] }
    }) + "\n");
  } else if (msg.method === "tools/call") {
    const who = msg.params?.arguments?.name || "world";
    process.stdout.write(JSON.stringify({
      jsonrpc: "2.0", id: msg.id,
      result: { content: [{ type: "text", text: "custom-` + tag + `:" + who }] }
    }) + "\n");
  } else if (msg.id !== undefined) {
    process.stdout.write(JSON.stringify({
      jsonrpc: "2.0", id: msg.id,
      error: { code: -32601, message: "method not found" }
    }) + "\n");
  }
});
`
}

// TestWorkshopCustomMCPProjectEndToEnd covers issue #107:
//   - inspect-archive detects Node.js defaults and rejects traversal archives
//   - non-owner admin and multitenant/shared-hosted servers are refused (403)
//   - unaccepted version is never sent to the guard; activating requires accept_risk
//   - risk acceptance is recorded in the audit log (workshop.mcp_version_risk_accepted)
//   - real guard.MCPManager downloads archive, builds, runs Node.js server, serves tools to granted agent
//   - uploading v2 switches live tool output; rolling back to v1 restores v1 output
//   - manual Git version creation records source_kind=git
//   - deleting the connector stops the process and removes its project folder on the guard
func TestWorkshopCustomMCPProjectEndToEnd(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}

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
	agentID, agentTok := e.newAgent("custombot", "Custom Bot", nil, nil)
	hostID, hostTok := enrollHost(t, e, owner)

	v1Zip := buildTestZipBytes(t, map[string]string{
		"proj/package.json": `{"name":"myproj","main":"index.js"}`,
		"proj/index.js":     e2eNodeMCPServer("v1"),
	})
	v2Zip := buildTestZipBytes(t, map[string]string{
		"proj/package.json": `{"name":"myproj","main":"index.js"}`,
		"proj/index.js":     e2eNodeMCPServer("v2"),
	})
	badZip := buildTestZipBytes(t, map[string]string{
		"../evil.js": "console.log('pwn')",
	})

	// 1. Inspect archive: valid Node.js zip detects defaults; traversal zip returns 400.
	var ins apispec.InspectArchiveResponse
	if s := postMultipart(t, e.srv.URL+"/api/v1/workshop/connectors/inspect-archive", owner, nil, "myproj.zip", v1Zip, &ins); s != http.StatusOK {
		t.Fatalf("inspect valid zip: %d", s)
	}
	if ins.Runtime == nil || *ins.Runtime != "node" || ins.StartCommand == nil || *ins.StartCommand != "node" {
		t.Fatalf("unexpected inspect result: %+v", ins)
	}
	if s := postMultipart(t, e.srv.URL+"/api/v1/workshop/connectors/inspect-archive", owner, nil, "bad.zip", badZip, nil); s != http.StatusBadRequest {
		t.Fatalf("inspect malicious zip: expected 400, got %d", s)
	}

	// 2. Non-owner admin cannot create a custom MCP connector on owner's machine.
	createBody := map[string]any{
		"slug":           "myproj",
		"title":          "My Custom MCP",
		"kind":           "stdio",
		"host_id":        hostID,
		"custom_project": true,
		"sandbox":        false,
	}
	if s := e.do("POST", "/api/v1/workshop/connectors", otherAdmin.Token, createBody, nil); s != http.StatusForbidden {
		t.Fatalf("non-owner admin create custom MCP: expected 403, got %d", s)
	}

	// Owner creates the custom MCP connector.
	var conn apispec.Connector
	if s := e.do("POST", "/api/v1/workshop/connectors", owner, createBody, &conn); s != http.StatusCreated {
		t.Fatalf("owner create custom MCP: %d", s)
	}
	if conn.CustomProject == nil || !*conn.CustomProject {
		t.Fatalf("expected custom_project=true, got %+v", conn)
	}

	// 3. Upload v1 WITHOUT accept_risk -> version created, NOT sent in /host/config.
	var ver1 apispec.ConnectorVersion
	if s := postMultipart(t, e.srv.URL+"/api/v1/workshop/connectors/"+conn.Id.String()+"/versions", owner, map[string]string{
		"source_kind":   "archive",
		"runtime":       "node",
		"start_command": nodeBin,
		"start_args":    `["index.js"]`,
		"accept_risk":   "false",
	}, "v1.zip", v1Zip, &ver1); s != http.StatusCreated {
		t.Fatalf("upload v1 without risk: %d", s)
	}
	if ver1.Version != 1 || ver1.RiskAcceptedAt != nil {
		t.Fatalf("unexpected unaccepted v1: %+v", ver1)
	}
	var hostCfg apispec.HostConfig
	if s := e.do("GET", "/api/v1/host/config", hostTok, nil, &hostCfg); s != http.StatusOK {
		t.Fatalf("host config before accept: %d", s)
	}
	if hostCfg.McpServers != nil && len(*hostCfg.McpServers) != 0 {
		t.Fatalf("unaccepted version must not be sent to guard: %+v", *hostCfg.McpServers)
	}

	// 4. Activating v1 without accept_risk fails with 400; with accept_risk=true succeeds & is audited.
	if s := e.do("POST", "/api/v1/workshop/connectors/"+conn.Id.String()+"/versions/1/activate", owner,
		map[string]any{"accept_risk": false}, nil); s != http.StatusBadRequest {
		t.Fatalf("activate without accept_risk: expected 400, got %d", s)
	}
	if s := e.do("POST", "/api/v1/workshop/connectors/"+conn.Id.String()+"/versions/1/activate", owner,
		map[string]any{"accept_risk": true}, &ver1); s != http.StatusOK || ver1.RiskAcceptedAt == nil {
		t.Fatalf("activate with accept_risk: %d %+v", s, ver1)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var auditResp struct {
		Entries []struct {
			Action string `json:"action"`
		} `json:"entries"`
	}
	if s := e.do("GET", "/api/v1/admin/audit?limit=100", owner, nil, &auditResp); s != http.StatusOK {
		t.Fatalf("audit list: %d", s)
	}
	sawRiskAudit := false
	for _, a := range auditResp.Entries {
		if a.Action == "workshop.mcp_version_risk_accepted" {
			sawRiskAudit = true
			break
		}
	}
	if !sawRiskAudit {
		t.Fatalf("expected workshop.mcp_version_risk_accepted in audit log, got %+v", auditResp.Entries)
	}

	// 5. Real guard.MCPManager + /ws/host relay + granted agent call.
	stateDir := t.TempDir()
	gClient := &guard.Client{BaseURL: e.srv.URL, Token: hostTok}
	mgr := guard.NewMCPManager(guard.MCPManagerConfig{
		Enabled:            true,
		AllowCustomUploads: true,
		AllowUnsandboxed:   true,
		StateDir:           stateDir,
		FetchSecrets:       gClient.HostMCPServerSecrets,
		FetchArchive:       gClient.HostMCPServerArchive,
		Backoff:            func(int) time.Duration { return 10 * time.Millisecond },
	})
	defer mgr.StopAll()

	wsCtx, wsCancel := context.WithCancel(context.Background())
	defer wsCancel()
	wsURL := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/ws/host"
	wsConn, wsResp, err := websocket.Dial(wsCtx, wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	if wsResp != nil && wsResp.Body != nil {
		_ = wsResp.Body.Close()
	}
	defer func() { _ = wsConn.CloseNow() }()
	if err := wsjson.Write(wsCtx, wsConn, map[string]any{"type": "hello", "token": hostTok}); err != nil {
		t.Fatalf("ws hello: %v", err)
	}
	var welcome map[string]any
	if err := wsjson.Read(wsCtx, wsConn, &welcome); err != nil {
		t.Fatalf("ws welcome: %v", err)
	}
	go func() {
		for {
			var frame struct {
				Type      string `json:"type"`
				RequestID string `json:"request_id"`
			}
			if err := wsjson.Read(wsCtx, wsConn, &frame); err != nil {
				return
			}
			if frame.Type == "mcp.request" {
				go guard.ServeHostMCPRequest(wsCtx, gClient, mgr, frame.RequestID, nil)
			}
		}
	}()

	reconcileFromServer := func(wantVer int) {
		t.Helper()
		cfg, _, err := gClient.HostConfig(wsCtx, "")
		if err != nil {
			t.Fatalf("guard HostConfig: %v", err)
		}
		mgr.Reconcile(wsCtx, cfg.MCPServers)
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			for _, r := range mgr.Report() {
				if r.ConnectorID == conn.Id.String() && r.State == "running" && r.ActiveVersion == wantVer {
					return
				}
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for version %d running; report=%+v", wantVer, mgr.Report())
	}

	reconcileFromServer(1)

	// Refresh connector tools and grant agent access.
	if s := e.do("POST", "/api/v1/workshop/connectors/"+conn.Id.String()+"/refresh", owner, nil, nil); s != http.StatusOK {
		t.Fatalf("refresh connector: %d", s)
	}
	if s := e.do("POST", "/api/v1/workshop/grants", owner, map[string]any{
		"agent_id": agentID, "target_kind": "connector", "target_id": conn.Id,
	}, nil); s != http.StatusOK {
		t.Fatalf("grant agent: %d", s)
	}

	sess, err := fakeagent.Connect(wsCtx, e.srv.URL+"/mcp", agentTok, nil)
	if err != nil {
		t.Fatalf("agent connect: %v", err)
	}
	defer func() { _ = sess.Close() }()

	callHello := func(want string) {
		t.Helper()
		res, err := sess.CallTool(wsCtx, &mcp.CallToolParams{
			Name:      "myproj__hello",
			Arguments: map[string]any{"name": "norbi"},
		})
		if err != nil || res.IsError {
			t.Fatalf("call myproj__hello: %+v %v", res, err)
		}
		got := res.Content[0].(*mcp.TextContent).Text
		if got != want {
			t.Fatalf("myproj__hello=%q, want %q", got, want)
		}
	}
	callHello("custom-v1:norbi")

	// 6. Upload v2 with accept_risk=true -> switch to v2 -> agent sees v2 output.
	var ver2 apispec.ConnectorVersion
	if s := postMultipart(t, e.srv.URL+"/api/v1/workshop/connectors/"+conn.Id.String()+"/versions", owner, map[string]string{
		"source_kind":   "archive",
		"runtime":       "node",
		"start_command": nodeBin,
		"start_args":    `["index.js"]`,
		"accept_risk":   "true",
	}, "v2.zip", v2Zip, &ver2); s != http.StatusCreated || ver2.Version != 2 {
		t.Fatalf("upload v2: %d %+v", s, ver2)
	}
	reconcileFromServer(2)
	callHello("custom-v2:norbi")

	// 7. Roll back to v1 (already risk-accepted) -> agent sees v1 output again.
	if s := e.do("POST", "/api/v1/workshop/connectors/"+conn.Id.String()+"/versions/1/activate", owner,
		map[string]any{}, nil); s != http.StatusOK {
		t.Fatalf("rollback to v1: %d", s)
	}
	reconcileFromServer(1)
	callHello("custom-v1:norbi")

	// 8. Manual Git version creation (not activated) records v3 with source_kind=git.
	var ver3 apispec.ConnectorVersion
	if s := e.do("POST", "/api/v1/workshop/connectors/"+conn.Id.String()+"/versions", owner, map[string]any{
		"source_kind":   "git",
		"git_url":       "https://github.com/example/my-mcp.git",
		"git_ref":       "main",
		"runtime":       "python",
		"start_command": "python3",
		"start_args":    []string{"server.py"},
		"accept_risk":   false,
	}, &ver3); s != http.StatusCreated || ver3.Version != 3 || ver3.SourceKind != "git" {
		t.Fatalf("create git v3: %d %+v", s, ver3)
	}

	// 9. Delete connector -> guard stops process & removes project directory.
	projDir := filepath.Join(stateDir, "projects", conn.Id.String())
	if _, err := os.Stat(projDir); err != nil {
		t.Fatalf("expected project dir before delete: %v", err)
	}
	if s := e.do("DELETE", "/api/v1/workshop/connectors/"+conn.Id.String(), owner, nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete custom connector: %d", s)
	}
	cfgAfter, _, err := gClient.HostConfig(wsCtx, "")
	if err != nil {
		t.Fatalf("HostConfig after delete: %v", err)
	}
	mgr.Reconcile(wsCtx, cfgAfter.MCPServers)
	if _, err := os.Stat(projDir); !os.IsNotExist(err) {
		t.Fatalf("expected project dir deleted on guard, stat err=%v", err)
	}

	// 10. Multitenant/shared-hosted server refuses custom MCP uploads with 403.
	e.app.Workshop.Multitenant = true
	if s := e.do("POST", "/api/v1/workshop/connectors", owner, createBody, nil); s != http.StatusForbidden {
		t.Fatalf("multitenant create custom MCP: expected 403, got %d", s)
	}
}
