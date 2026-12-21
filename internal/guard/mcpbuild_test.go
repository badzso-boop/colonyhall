// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// An install step of a sandboxed custom project runs arbitrary code (package
// scripts), so it gets the server's sandbox: writable project folder and
// temporary home, no guard token file, network limited to the runtime's
// registry plus the listed addresses, and the memory/CPU limits (#107).
func TestMCPBuildStepSandboxCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bubblewrap sandbox is Linux-only")
	}
	base := t.TempDir()
	colonyBin := filepath.Join(base, "colony")
	if err := os.WriteFile(colonyBin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(base, "host.token")
	if err := os.WriteFile(token, []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:       true,
		StateDir:      filepath.Join(base, "state"),
		MemoryLimitMB: 256,
		Sandbox: &Sandbox{Bwrap: "/usr/bin/bwrap", Home: filepath.Join(base, "home"),
			Root: filepath.Join(base, "sandbox-root"), ColonyBin: colonyBin, Hide: []string{token}},
	})
	dir := filepath.Join(base, "state", "projects", "c1", "v1.tmp")
	home := mgr.projectHome("c1")
	cmd, proxy, err := mgr.sandboxCommand(context.Background(), sandboxSpec{
		connectorID: "c1", cmdPath: "/bin/sh", args: []string{"-c", "npm install"},
		env:     []string{"HOME=" + home},
		network: buildNetwork("node", []string{"api.example.com:443"}),
		rwDirs:  []string{dir, home}, chdir: dir, proxySock: "build-proxy.sock",
		memMB: 256, cpuSec: 300,
	})
	if err != nil {
		t.Fatalf("sandboxCommand: %v", err)
	}
	if proxy == nil {
		t.Fatal("the install step must reach the registry through the filtered proxy")
	}
	defer func() { _ = proxy.Close() }()
	args := strings.Join(cmd.Args, " ")
	for _, want := range []string{"--bind " + dir + " " + dir, "--bind " + home + " " + home, "--chdir " + dir, "--unshare-net"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in %s", want, args)
		}
	}
	if !strings.Contains(args, token) {
		t.Errorf("the guard token file is not hidden: %s", args)
	}
	if _, err := exec.LookPath("prlimit"); err == nil {
		if filepath.Base(cmd.Path) != "prlimit" || !strings.Contains(args, "--data=268435456") || !strings.Contains(args, "--cpu=300") {
			t.Errorf("limits not applied: %s %s", cmd.Path, args)
		}
	}
	if got := buildNetwork("node", []string{"api.example.com:443", "registry.npmjs.org:443"}); !slices.Equal(got, []string{"registry.npmjs.org:443", "api.example.com:443"}) {
		t.Errorf("buildNetwork = %v", got)
	}
	if got := buildNetwork("python", nil); !slices.Equal(got, []string{"pypi.org:443", "files.pythonhosted.org:443"}) {
		t.Errorf("buildNetwork(python) = %v", got)
	}
}

// With a working bubblewrap, the install step really cannot read the guard's
// token file, and can write into the project folder.
func TestMCPBuildStepSandboxHidesGuardSecrets(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("bubblewrap sandbox is Linux-only")
	}
	base := t.TempDir()
	sb := DetectSandbox(context.Background(), filepath.Join(base, "home"), filepath.Join(base, "sandbox-root"))
	if sb == nil {
		t.Skip("bubblewrap is not usable here")
	}
	token := filepath.Join(base, "host.token")
	if err := os.WriteFile(token, []byte("guard-host-token-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	sb.Hide = []string{token}
	mgr := NewMCPManager(MCPManagerConfig{Enabled: true, StateDir: filepath.Join(base, "state"), Sandbox: sb})
	dir := filepath.Join(base, "state", "projects", "c2", "v1.tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// No runtime and no network: no registry proxy (it needs the colony
	// binary; TestMCPBuildStepSandboxCommand covers the network side).
	inst := &managedMCP{spec: HostMCPServer{ConnectorID: "c2", Slug: "own", Sandbox: true,
		Project: &HostMCPProject{Version: 1}}}
	home := mgr.projectHome("c2")
	script := "cat " + token + " > leaked.txt 2>/dev/null; echo built > out.txt"
	if err := mgr.runBuildStep(context.Background(), inst, dir, home, script, []string{"PATH=/usr/bin:/bin", "HOME=" + home}); err != nil {
		t.Fatalf("runBuildStep: %v (output %v)", err, inst.buildOutput)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "out.txt")); err != nil || strings.TrimSpace(string(b)) != "built" {
		t.Fatalf("the project folder must be writable: %q %v", b, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "leaked.txt")); strings.Contains(string(b), "guard-host-token-secret") {
		t.Fatal("the install step read the guard's token file")
	}
}
