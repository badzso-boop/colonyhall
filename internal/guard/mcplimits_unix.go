// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

//go:build !windows

package guard

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"syscall"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
}

// buildShellCommand runs exe with args (from MCPManager.limited: /bin/sh -c
// cmdLine, possibly under prlimit).
func buildShellCommand(ctx context.Context, exe string, args []string, _ string) *exec.Cmd {
	return exec.CommandContext(ctx, exe, args...)
}

// withLimits puts exe under prlimit: memMB caps the data segment (the memory
// a process and each child it starts can allocate), cpuSec the CPU time; 0
// skips a limit. It reports false when a limit was asked for but cannot be
// applied: not Linux, or no prlimit (util-linux) on the PATH.
func withLimits(exe string, args []string, memMB, cpuSec int) (string, []string, bool) {
	if memMB <= 0 && cpuSec <= 0 {
		return exe, args, true
	}
	if runtime.GOOS != "linux" {
		return exe, args, false
	}
	prlimit, err := exec.LookPath("prlimit")
	if err != nil {
		return exe, args, false
	}
	pre := make([]string, 0, len(args)+4)
	if memMB > 0 {
		pre = append(pre, fmt.Sprintf("--data=%d", int64(memMB)<<20))
	}
	if cpuSec > 0 {
		pre = append(pre, fmt.Sprintf("--cpu=%d", cpuSec))
	}
	pre = append(pre, "--", exe)
	return prlimit, append(pre, args...), true
}
