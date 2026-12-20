// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"colonyhall/internal/apispec"
)

func TestLoadDeploySecretsAndCleanCommandPath(t *testing.T) {
	dir := t.TempDir()
	secFile := filepath.Join(dir, "deploy.env")
	if err := os.WriteFile(secFile, []byte("# comment\nAPI_KEY=\"super_secret_12345\"\nUNUSED_KEY=ignore_me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if _, _, err := loadDeploySecrets(secFile, []string{"API_KEY"}); err == nil {
			t.Fatal("expected mode 0644 secret file to be refused")
		}
	}
	if err := os.Chmod(secFile, 0o600); err != nil {
		t.Fatal(err)
	}
	env, vals, err := loadDeploySecrets(secFile, []string{"API_KEY"})
	if err != nil {
		t.Fatalf("loadDeploySecrets: %v", err)
	}
	if !slices.Equal(env, []string{"API_KEY=super_secret_12345"}) || !slices.Equal(vals, []string{"super_secret_12345"}) {
		t.Fatalf("unexpected env/vals: %v %v", env, vals)
	}
	if _, _, err := loadDeploySecrets(secFile, []string{"MISSING_KEY"}); err == nil {
		t.Fatal("expected missing secret key error")
	}

	if scrubbed := RedactSecrets("connected with super_secret_12345!", vals); strings.Contains(scrubbed, "super_secret_12345") {
		t.Fatalf("secret not scrubbed: %s", scrubbed)
	}

	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "scripts", "deploy.sh"), []byte("echo ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := cleanCommandPath(repo, "../deploy.env"); err == nil {
		t.Fatal("expected parent traversal rejection")
	}
	if _, err := cleanCommandPath(repo, filepath.Join(dir, "abs-file")); err == nil {
		t.Fatal("expected absolute path rejection")
	}
	cleaned, err := cleanCommandPath(repo, "scripts/deploy.sh")
	if err != nil || cleaned != filepath.Join("scripts", "deploy.sh") {
		t.Fatalf("cleanCommandPath: %q %v", cleaned, err)
	}
}

func TestGuardExecuteDeployAndRedactSecrets(t *testing.T) {
	dir := t.TempDir()
	cleanupWritable(t, dir)
	repo := filepath.Join(dir, "app")
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	scriptRel := "scripts/deploy.sh"
	scriptBody := "#!/bin/sh\necho token_is_$DEPLOY_SECRET\n"
	if runtime.GOOS == "windows" {
		scriptRel = "scripts/deploy.cmd"
		scriptBody = "@echo token_is_%DEPLOY_SECRET%\r\n"
	}
	if err := os.WriteFile(filepath.Join(repo, filepath.FromSlash(scriptRel)), []byte(scriptBody), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
		{"add", "."},
		{"commit", "-m", "init"},
	} {
		c := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	secFile := filepath.Join(dir, "deploy.env")
	if err := os.WriteFile(secFile, []byte("DEPLOY_SECRET=topsecretvalue999\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	projID := uuid.New()
	deployID := uuid.New()
	hostID := uuid.New()
	req := apispec.DeployRequest{
		Id:              deployID,
		ProjectId:       projID,
		EnvironmentName: "staging",
		Kind:            apispec.DeployKindScript,
		HostId:          &hostID,
		CommandPath:     scriptRel,
		GitRef:          "main",
		SecretNames:     []string{"DEPLOY_SECRET"},
		State:           apispec.DeployStateQueued,
	}

	var uploadedLogs []apispec.HostDeployLogEntry
	var finished apispec.HostFinishDeployRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/host/deploys":
			_ = json.NewEncoder(w).Encode(apispec.DeployList{Deploys: []apispec.DeployRequest{req}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/host/deploys/"+deployID.String()+"/claim":
			req.State = apispec.DeployStateRunning
			_ = json.NewEncoder(w).Encode(req)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/host/deploys/"+deployID.String()+"/logs":
			var body apispec.HostDeployLogsRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			uploadedLogs = append(uploadedLogs, body.Entries...)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/host/deploys/"+deployID.String()+"/finish":
			_ = json.NewDecoder(r.Body).Decode(&finished)
			req.State = apispec.DeployState(finished.Status)
			_ = json.NewEncoder(w).Encode(req)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	sup := &Supervisor{
		Cfg: Config{
			Server:        srv.URL,
			HostTokenFile: filepath.Join(dir, "host.token"),
			SandboxDir:    filepath.Join(dir, "sandbox"),
			Projects:      ProjectsConfig{RunDeploys: true, DeployEnvFile: secFile},
		},
		host:        &Client{BaseURL: srv.URL, Token: "colh_test", HTTP: srv.Client()},
		projectLocs: []ProjectLocation{{ProjectID: projID.String(), Path: repo}},
	}

	sup.drainDeployQueue(context.Background())

	if finished.Status != apispec.HostFinishDeployStatusSucceeded {
		t.Fatalf("finish status = %q err=%v", finished.Status, finished.ErrorMessage)
	}
	joined := ""
	for _, e := range uploadedLogs {
		joined += e.Line + "\n"
	}
	if strings.Contains(joined, "topsecretvalue999") || !strings.Contains(joined, "[REDACTED]") {
		t.Fatalf("logs did not redact injected secret cleanly:\n%s", joined)
	}
}
