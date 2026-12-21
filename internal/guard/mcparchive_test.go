// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testBuildZip(t *testing.T, files map[string]string, modes map[string]fs.FileMode) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if m, ok := modes[name]; ok {
			hdr.SetMode(m)
		} else {
			hdr.SetMode(0o644)
		}
		w, err := zw.CreateHeader(hdr)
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
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

// minimalNodeMCPServer is a zero-dependency Node.js stdio MCP server speaking
// JSON-RPC 2.0 (initialize, tools/list, tools/call) so tests run offline.
func minimalNodeMCPServer(tag string) string {
	return `const readline = require("readline");
const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on("line", (line) => {
  if (!line.trim()) return;
  let msg;
  try { msg = JSON.parse(line); } catch { return; }
  if (msg.method === "initialize") {
    process.stdout.write(JSON.stringify({
      jsonrpc: "2.0", id: msg.id,
      result: { protocolVersion: (msg.params && msg.params.protocolVersion) || "2025-06-18", capabilities: { tools: {} }, serverInfo: { name: "node-demo", version: "1.0.0" } }
    }) + "\n");
  } else if (msg.method === "tools/list") {
    process.stdout.write(JSON.stringify({
      jsonrpc: "2.0", id: msg.id,
      result: { tools: [
        { name: "hello", description: "Say hello", inputSchema: { type: "object", properties: { name: { type: "string" } } }, annotations: { readOnlyHint: true } },
        { name: "env_check", description: "Check env isolation", inputSchema: { type: "object", properties: {} }, annotations: { readOnlyHint: true } }
      ] }
    }) + "\n");
  } else if (msg.method === "tools/call") {
    const name = msg.params?.name;
    let text = "";
    if (name === "hello") {
      text = "node-` + tag + `:" + (msg.params?.arguments?.name || "world");
    } else if (name === "env_check") {
      text = JSON.stringify({
        guardToken: process.env.GUARD_HOST_SECRET_TOKEN || "",
        claudeToken: process.env.CLAUDE_CODE_OAUTH_TOKEN || "",
        ownPlain: process.env.OWN_PLAIN || "",
        ownSecret: process.env.OWN_SECRET || ""
      });
    }
    process.stdout.write(JSON.stringify({
      jsonrpc: "2.0", id: msg.id,
      result: { content: [{ type: "text", text }] }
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

// minimalPythonMCPServer is a zero-dependency Python 3 stdio MCP server.
func minimalPythonMCPServer(tag string) string {
	return `import json, os, sys
while True:
    line = sys.stdin.readline()
    if not line:
        break
    line = line.strip()
    if not line:
        continue
    msg = json.loads(line)
    m = msg.get("method")
    if m == "initialize":
        pv = (msg.get("params") or {}).get("protocolVersion") or "2025-06-18"
        out = {"jsonrpc": "2.0", "id": msg["id"], "result": {"protocolVersion": pv, "capabilities": {"tools": {}}, "serverInfo": {"name": "py-demo", "version": "1.0.0"}}}
        sys.stdout.write(json.dumps(out) + "\n")
        sys.stdout.flush()
    elif m == "tools/list":
        out = {"jsonrpc": "2.0", "id": msg["id"], "result": {"tools": [
            {"name": "greet", "description": "Greet", "inputSchema": {"type": "object", "properties": {"who": {"type": "string"}}}, "annotations": {"readOnlyHint": True}}
        ]}}
        sys.stdout.write(json.dumps(out) + "\n")
        sys.stdout.flush()
    elif m == "tools/call":
        who = (msg.get("params", {}).get("arguments") or {}).get("who", "world")
        out = {"jsonrpc": "2.0", "id": msg["id"], "result": {"content": [{"type": "text", "text": "python-` + tag + `:" + who}]}}
        sys.stdout.write(json.dumps(out) + "\n")
        sys.stdout.flush()
    elif "id" in msg:
        out = {"jsonrpc": "2.0", "id": msg["id"], "error": {"code": -32601, "message": "method not found"}}
        sys.stdout.write(json.dumps(out) + "\n")
        sys.stdout.flush()
`
}

func TestExtractArchiveSafelyRefusesMaliciousInputs(t *testing.T) {
	// Path traversal
	rawTrav, shaTrav := testBuildZip(t, map[string]string{"../escape.txt": "bad"}, nil)
	if err := extractArchiveSafely(rawTrav, shaTrav, "zip", t.TempDir()); err == nil {
		t.Fatal("expected traversal zip to be rejected")
	}

	// Symlink in zip
	rawSym, shaSym := testBuildZip(t, map[string]string{"link": "/etc/passwd"}, map[string]fs.FileMode{"link": fs.ModeSymlink | 0o777})
	if err := extractArchiveSafely(rawSym, shaSym, "zip", t.TempDir()); err == nil {
		t.Fatal("expected symlink zip to be rejected")
	}

	// Symlink in tar.gz
	var tbuf bytes.Buffer
	gw := gzip.NewWriter(&tbuf)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	_ = tw.Close()
	_ = gw.Close()
	if err := extractArchiveSafely(tbuf.Bytes(), "", "tar.gz", t.TempDir()); err == nil {
		t.Fatal("expected symlink tar.gz to be rejected")
	}

	// Zip bomb (>200 MiB unpacked)
	var bomb bytes.Buffer
	zw := zip.NewWriter(&bomb)
	w, _ := zw.Create("zeros.bin")
	chunk := make([]byte, 1<<20)
	for range 205 {
		_, _ = w.Write(chunk)
	}
	_ = zw.Close()
	if err := extractArchiveSafely(bomb.Bytes(), "", "zip", t.TempDir()); err == nil {
		t.Fatal("expected zip bomb to be rejected")
	}

	// SHA mismatch
	rawOK, _ := testBuildZip(t, map[string]string{"index.js": "1"}, nil)
	if err := extractArchiveSafely(rawOK, "0000", "zip", t.TempDir()); err == nil {
		t.Fatal("expected SHA mismatch to be rejected")
	}
}

func TestMCPManagerCustomProjectNodeUpdateRollbackSecretsAndDelete(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	t.Setenv("GUARD_HOST_SECRET_TOKEN", "guard-secret-must-never-leak")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "claude-secret-must-never-leak")

	v1Zip, v1SHA := testBuildZip(t, map[string]string{
		"demo/package.json": `{"name":"demo","main":"index.js"}`,
		"demo/index.js":     minimalNodeMCPServer("v1"),
	}, nil)
	v2Zip, v2SHA := testBuildZip(t, map[string]string{
		"demo/package.json": `{"name":"demo","main":"index.js"}`,
		"demo/index.js":     minimalNodeMCPServer("v2"),
	}, nil)
	archives := map[int][]byte{1: v1Zip, 2: v2Zip}

	stateDir := t.TempDir()
	const ownSecret = "connector-own-secret-99999"
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:            true,
		AllowCustomUploads: true,
		AllowUnsandboxed:   true,
		StateDir:           stateDir,
		FetchSecrets: func(_ context.Context, _ string) (map[string]string, error) {
			return map[string]string{"OWN_SECRET": ownSecret}, nil
		},
		FetchArchive: func(_ context.Context, _ string, ver int) ([]byte, error) {
			return archives[ver], nil
		},
		Backoff: func(int) time.Duration { return 5 * time.Millisecond },
	})
	defer mgr.StopAll()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	makeSpec := func(ver int, sha, rev string) HostMCPServer {
		return HostMCPServer{
			ConnectorID:   "custom-node-1",
			Slug:          "nodedemo",
			Command:       nodeBin,
			Args:          []string{"index.js"},
			Env:           map[string]string{"OWN_PLAIN": "yes"},
			SecretEnvKeys: []string{"OWN_SECRET"},
			Sandbox:       false,
			Revision:      rev,
			Project: &HostMCPProject{
				Version:       ver,
				SourceKind:    "archive",
				ArchiveSHA256: sha,
				ArchiveFormat: "zip",
				Runtime:       "node",
				BuildCommand:  `node -e "console.log('built-v` + string(rune('0'+ver)) + `')"`,
				StartCommand:  nodeBin,
				StartArgs:     []string{"index.js"},
			},
		}
	}

	// 1. Upload & start v1.
	mgr.Reconcile(ctx, []HostMCPServer{makeSpec(1, v1SHA, "rev-v1")})
	rep := waitMCPState(t, mgr, "custom-node-1", mcpStateRunning, 10*time.Second)
	if rep.ActiveVersion != 1 || !strings.Contains(strings.Join(rep.BuildOutput, "\n"), "built-v1") {
		t.Fatalf("unexpected v1 report: %+v", rep)
	}
	out1, isErr, err := mgr.CallTool(ctx, "custom-node-1", "hello", map[string]any{"name": "norbi"})
	if err != nil || isErr || out1 != "node-v1:norbi" {
		t.Fatalf("v1 hello: out=%q isErr=%v err=%v", out1, isErr, err)
	}

	// 2. Verify guard secrets are NOT visible and own secret is redacted from output.
	envOut, isErr, err := mgr.CallTool(ctx, "custom-node-1", "env_check", nil)
	if err != nil || isErr {
		t.Fatalf("env_check: %v", err)
	}
	if strings.Contains(envOut, "guard-secret-must-never-leak") || strings.Contains(envOut, "claude-secret-must-never-leak") {
		t.Fatalf("guard secrets leaked to custom MCP server: %s", envOut)
	}
	if strings.Contains(envOut, ownSecret) || !strings.Contains(envOut, "[secret]") {
		t.Fatalf("own secret not redacted: %s", envOut)
	}
	if !strings.Contains(envOut, `"ownPlain":"yes"`) {
		t.Fatalf("own plain env missing: %s", envOut)
	}

	// 3. Upgrade to v2.
	mgr.Reconcile(ctx, []HostMCPServer{makeSpec(2, v2SHA, "rev-v2")})
	waitMCPState(t, mgr, "custom-node-1", mcpStateRunning, 10*time.Second)
	out2, isErr, err := mgr.CallTool(ctx, "custom-node-1", "hello", map[string]any{"name": "norbi"})
	if err != nil || isErr || out2 != "node-v2:norbi" {
		t.Fatalf("v2 hello: out=%q isErr=%v err=%v", out2, isErr, err)
	}

	// 4. Roll back to v1.
	mgr.Reconcile(ctx, []HostMCPServer{makeSpec(1, v1SHA, "rev-v1-rollback")})
	waitMCPState(t, mgr, "custom-node-1", mcpStateRunning, 10*time.Second)
	outBack, isErr, err := mgr.CallTool(ctx, "custom-node-1", "hello", map[string]any{"name": "norbi"})
	if err != nil || isErr || outBack != "node-v1:norbi" {
		t.Fatalf("rollback v1 hello: out=%q isErr=%v err=%v", outBack, isErr, err)
	}

	// 5. Deleting the server stops the process and removes its project folder.
	projDir := filepath.Join(stateDir, "projects", "custom-node-1")
	if _, err := os.Stat(projDir); err != nil {
		t.Fatalf("expected project dir to exist before delete: %v", err)
	}
	mgr.Reconcile(ctx, nil)
	if _, err := os.Stat(projDir); !os.IsNotExist(err) {
		t.Fatalf("expected project dir to be removed on delete, stat err=%v", err)
	}
}

func findWorkingPython(t *testing.T) string {
	t.Helper()
	for _, cand := range []string{"python3", "python"} {
		p, err := exec.LookPath(cand)
		if err != nil {
			continue
		}
		if exec.Command(p, "--version").Run() == nil {
			return p
		}
	}
	return ""
}

func TestMCPManagerCustomProjectPythonAndBuildFailure(t *testing.T) {
	pyBin := findWorkingPython(t)
	if pyBin == "" {
		t.Skip("python not installed")
	}
	pyZip, pySHA := testBuildZip(t, map[string]string{
		"server.py": minimalPythonMCPServer("v1"),
	}, nil)
	stateDir := t.TempDir()
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:            true,
		AllowCustomUploads: true,
		AllowUnsandboxed:   true,
		StateDir:           stateDir,
		FetchArchive: func(_ context.Context, _ string, _ int) ([]byte, error) {
			return pyZip, nil
		},
		Backoff: func(int) time.Duration { return 5 * time.Millisecond },
	})
	defer mgr.StopAll()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Working Python MCP project.
	mgr.Reconcile(ctx, []HostMCPServer{{
		ConnectorID: "custom-py-1",
		Slug:        "pydemo",
		Command:     pyBin,
		Args:        []string{"server.py"},
		Sandbox:     false,
		Revision:    "py-v1",
		Project: &HostMCPProject{
			Version:       1,
			SourceKind:    "archive",
			ArchiveSHA256: pySHA,
			ArchiveFormat: "zip",
			Runtime:       "python",
			StartCommand:  pyBin,
			StartArgs:     []string{"server.py"},
		},
	}})
	waitMCPState(t, mgr, "custom-py-1", mcpStateRunning, 10*time.Second)
	out, isErr, err := mgr.CallTool(ctx, "custom-py-1", "greet", map[string]any{"who": "colony"})
	if err != nil || isErr || out != "python-v1:colony" {
		t.Fatalf("python greet: out=%q isErr=%v err=%v", out, isErr, err)
	}

	// 2. Failing build transitions directly to build_failed with build output.
	mgr.Reconcile(ctx, []HostMCPServer{{
		ConnectorID: "custom-fail-build",
		Slug:        "failbuild",
		Command:     pyBin,
		Args:        []string{"server.py"},
		Sandbox:     false,
		Revision:    "fail-v1",
		Project: &HostMCPProject{
			Version:       1,
			SourceKind:    "archive",
			ArchiveSHA256: pySHA,
			ArchiveFormat: "zip",
			Runtime:       "python",
			BuildCommand:  `"` + pyBin + `" -c "import sys; print('boom-build'); sys.exit(1)"`,
			StartCommand:  pyBin,
			StartArgs:     []string{"server.py"},
		},
	}})
	rep := waitMCPState(t, mgr, "custom-fail-build", mcpStateBuildFailed, 10*time.Second)
	if !strings.Contains(strings.Join(rep.BuildOutput, "\n"), "boom-build") {
		t.Fatalf("expected build output to capture failure, got %+v", rep)
	}
}

func TestMCPManagerCustomUploadsDisabledOrSharedHostedRefuses(t *testing.T) {
	spec := HostMCPServer{
		ConnectorID: "custom-refused",
		Slug:        "refused",
		Command:     "node",
		Sandbox:     false,
		Revision:    "r1",
		Project: &HostMCPProject{
			Version:      1,
			SourceKind:   "archive",
			Runtime:      "node",
			StartCommand: "node",
			StartArgs:    []string{"index.js"},
		},
	}

	mgrOff := NewMCPManager(MCPManagerConfig{Enabled: true, AllowCustomUploads: false, AllowUnsandboxed: true})
	mgrOff.Reconcile(context.Background(), []HostMCPServer{spec})
	repOff := waitMCPState(t, mgrOff, "custom-refused", mcpStateRefused, time.Second)
	if !strings.Contains(repOff.Error, "allow_custom_uploads") {
		t.Fatalf("expected allow_custom_uploads refusal, got %+v", repOff)
	}

	mgrShared := NewMCPManager(MCPManagerConfig{Enabled: true, AllowCustomUploads: true, SharedHosted: true, AllowUnsandboxed: true})
	mgrShared.Reconcile(context.Background(), []HostMCPServer{spec})
	repShared := waitMCPState(t, mgrShared, "custom-refused", mcpStateRefused, time.Second)
	if !strings.Contains(repShared.Error, "shared hosted") {
		t.Fatalf("expected shared hosted refusal, got %+v", repShared)
	}
}

func TestMCPManagerCustomProjectRepeatedCrash(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	crashZip, crashSHA := testBuildZip(t, map[string]string{
		"index.js": `console.error("fatal custom server crash"); process.exit(2);`,
	}, nil)
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:            true,
		AllowCustomUploads: true,
		AllowUnsandboxed:   true,
		StateDir:           t.TempDir(),
		FetchArchive: func(_ context.Context, _ string, _ int) ([]byte, error) {
			return crashZip, nil
		},
		Backoff: func(int) time.Duration { return 5 * time.Millisecond },
	})
	defer mgr.StopAll()

	mgr.Reconcile(context.Background(), []HostMCPServer{{
		ConnectorID: "custom-crash-1",
		Slug:        "crashdemo",
		Command:     nodeBin,
		Args:        []string{"index.js"},
		Sandbox:     false,
		Revision:    "crash-v1",
		Project: &HostMCPProject{
			Version:       1,
			SourceKind:    "archive",
			ArchiveSHA256: crashSHA,
			ArchiveFormat: "zip",
			Runtime:       "node",
			StartCommand:  nodeBin,
			StartArgs:     []string{"index.js"},
		},
	}})
	rep := waitMCPState(t, mgr, "custom-crash-1", mcpStateCrashed, 15*time.Second)
	if !strings.Contains(strings.Join(rep.Stderr, "\n"), "fatal custom server crash") {
		t.Fatalf("expected crash stderr to be captured, got %+v", rep)
	}
}
