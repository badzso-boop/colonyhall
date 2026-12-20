//go:build unix

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestTerminalSurvivesProcessGroupKill(t *testing.T) {
	skipIfNoTmux(t)
	tmp := t.TempDir()
	roots := []string{tmp}
	stateDir := filepath.Join(tmp, "state")
	sock := fmt.Sprintf("colonyhall-test-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", sock, "kill-server").Run()
	})

	tm := NewTerminalManager(stateDir, roots, tmp)
	tm.SetSocketName(sock)

	// Simulate an agent run process in its own process group
	// The process starts a terminal via tm.Start, then waits
	readyFile := filepath.Join(tmp, "ready")
	runnerScript := fmt.Sprintf(`
		%s
		echo ready > %s
		sleep 100
	`, "", readyFile)

	// Start sub-process with setpgid
	cmd := exec.Command("sh", "-c", runnerScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("cmd.Start failed: %v", err)
	}
	pgid := cmd.Process.Pid

	// Inside this run's scope, the terminal is started
	_, err := tm.Start("agent-1", "bot", "survivor", "sleep 60", tmp, "ch", "", nil)
	if err != nil {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		t.Fatalf("Start failed: %v", err)
	}

	// Verify terminal is running
	session := tm.sessionName("bot", "survivor")
	if !tm.hasSession(session) {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		t.Fatal("expected tmux session to be alive")
	}

	// Now simulate the end of the run: killing the whole process group with SIGKILL
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	_ = cmd.Wait() // runner is dead

	// Check if tmux session survived the death of the process group!
	if !tm.hasSession(session) {
		t.Fatal("tmux session was killed when runner process group died! It should have survived.")
	}

	// Clean up
	_ = tm.Kill("bot", "survivor", "test-cleanup")
}
