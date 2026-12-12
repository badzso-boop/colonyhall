// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A project's test dependencies (Focus plan, docs/27 §10.5): the
// integration and E2E levels may need a database or the running app. The
// project lists them in compose.test.yaml; the guard starts it under the
// preview rules (the same strict check, its own ports from the preview
// range, default limits), with throwaway data, and removes it, volumes
// included, when the run ends. The unit level never starts it.

// TestComposeFile is the file name the guard looks for in the checkout.
const TestComposeFile = "compose.test.yaml"

const (
	// testStackUpTimeout bounds `up --wait` (image pulls, health checks).
	testStackUpTimeout = 10 * time.Minute
	// testStackDownTimeout bounds the removal.
	testStackDownTimeout = 2 * time.Minute
)

// TestStackRunner starts and removes a test compose stack. Unlike a
// preview, the stack is waited on until healthy and its volumes go with it.
type TestStackRunner interface {
	UpWait(ctx context.Context, project, composePath, overridePath string) error
	DownPurge(ctx context.Context, project, composePath, overridePath string) error
}

// TestStack is a running compose.test.yaml stack.
type TestStack struct {
	// Env tells the test command where the services listen:
	// COLONY_TEST_HOST, and COLONY_TEST_<SERVICE>_PORT_<container port>
	// (plus COLONY_TEST_<SERVICE>_PORT for a service's first port).
	Env  []string
	stop func()
}

// Stop removes the stack; it is safe to call more than once.
func (t *TestStack) Stop() {
	if t != nil && t.stop != nil {
		t.stop()
		t.stop = nil
	}
}

// needsTestStack reports whether a run at level in dir starts compose.test.yaml.
func needsTestStack(dir, level string) bool {
	if level == "unit" {
		return false
	}
	st, err := os.Lstat(filepath.Join(dir, TestComposeFile))
	return err == nil && st.Mode().IsRegular()
}

// startTestStack validates dir's compose.test.yaml with the preview rules,
// gives its published ports free host ports and starts it. stateDir holds
// the override file. The caller must Stop the returned stack.
func startTestStack(ctx context.Context, runner TestStackRunner, pool *PortPool, host, dir, stateDir, runID string) (*TestStack, error) {
	if runner == nil || pool == nil {
		return nil, errors.New("test stacks are not available on this machine")
	}
	composePath := filepath.Join(dir, TestComposeFile)
	info, err := ValidateComposeFile(composePath, dir)
	if err != nil {
		return nil, err
	}
	if host == "" {
		host = "127.0.0.1"
	}
	owner := "test-run:" + runID
	ports := info.Ports
	if len(ports) > 0 {
		alloc, err := pool.Allocate(owner, owner, len(ports))
		if err != nil {
			return nil, err
		}
		ports = make([]ComposeServicePort, len(info.Ports))
		for i, p := range info.Ports {
			p.HostPort = alloc[i]
			ports[i] = p
		}
	}
	release := func() { pool.Free(owner) }

	override, err := GenerateOverrideContent(host, ports, info.NeedsDefaultLimits, info.ServicesWithPorts, nil, nil)
	if err != nil {
		release()
		return nil, err
	}
	odir := filepath.Join(stateDir, "test-stacks", runID)
	if err := os.MkdirAll(odir, 0o700); err != nil {
		release()
		return nil, err
	}
	overridePath := filepath.Join(odir, "override.yaml")
	if err := os.WriteFile(overridePath, override, 0o600); err != nil {
		release()
		_ = os.RemoveAll(odir)
		return nil, err
	}
	project := testStackProject(runID)
	down := func() {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), testStackDownTimeout)
		defer cancel()
		_ = runner.DownPurge(c, project, composePath, overridePath)
		release()
		_ = os.RemoveAll(odir)
	}
	if err := runner.UpWait(ctx, project, composePath, overridePath); err != nil {
		down() // a half-started stack must not stay
		return nil, err
	}
	return &TestStack{Env: testStackEnv(host, ports), stop: down}, nil
}

// testStackProject is the compose project name of a run's stack.
func testStackProject(runID string) string {
	id := strings.ReplaceAll(runID, "-", "")
	if len(id) > 16 {
		id = id[:16]
	}
	return "colony-test-" + strings.ToLower(id)
}

var nonEnvChars = regexp.MustCompile(`[^A-Z0-9]+`)

// testStackEnv lists where the stack's services listen.
func testStackEnv(host string, ports []ComposeServicePort) []string {
	env := []string{"COLONY_TEST_HOST=" + host}
	first := map[string]bool{}
	for _, p := range ports {
		svc := nonEnvChars.ReplaceAllString(strings.ToUpper(p.Service), "_")
		hp := strconv.Itoa(p.HostPort)
		env = append(env, fmt.Sprintf("COLONY_TEST_%s_PORT_%d=%s", svc, p.ContainerPort, hp))
		if !first[svc] {
			first[svc] = true
			env = append(env, fmt.Sprintf("COLONY_TEST_%s_PORT=%s", svc, hp))
		}
	}
	return env
}

// UpWait starts the stack and waits until its services run (and are
// healthy where they have a health check).
func (r *ExecDockerRunner) UpWait(ctx context.Context, project, composePath, overridePath string) error {
	return composeRun(ctx, testStackUpTimeout, project, composePath, overridePath, "up", "-d", "--wait")
}

// DownPurge removes the stack with its volumes and orphans.
func (r *ExecDockerRunner) DownPurge(ctx context.Context, project, composePath, overridePath string) error {
	return composeRun(ctx, testStackDownTimeout, project, composePath, overridePath, "down", "--volumes", "--remove-orphans")
}

func composeRun(ctx context.Context, to time.Duration, project, composePath, overridePath string, args ...string) error {
	cctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	full := append([]string{"compose", "-p", project, "-f", composePath, "-f", overridePath}, args...)
	out, err := exec.CommandContext(cctx, "docker", full...).CombinedOutput() // #nosec G204 -- fixed docker compose subcommands
	if err != nil {
		return fmt.Errorf("docker compose %s (%w): %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// UpWait records the call like Up.
func (f *FakeDockerRunner) UpWait(ctx context.Context, project, composePath, overridePath string) error {
	return f.Up(ctx, project, composePath, overridePath)
}

// DownPurge records the call like Down.
func (f *FakeDockerRunner) DownPurge(ctx context.Context, project, composePath, overridePath string) error {
	return f.Down(ctx, project, composePath, overridePath)
}
