// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

//go:build windows

package guard

import (
	"context"
	"os/exec"
	"syscall"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}

// buildShellCommand runs cmdLine with cmd.exe; Windows has no prlimit, so
// exe and args (unchanged by withLimits here) are not used.
func buildShellCommand(ctx context.Context, _ string, _ []string, cmdLine string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: `cmd /S /C "` + cmdLine + `"`,
	}
	return cmd
}

// withLimits cannot limit memory or CPU time on Windows: it reports false
// when a limit was asked for.
func withLimits(exe string, args []string, memMB, cpuSec int) (string, []string, bool) {
	return exe, args, memMB <= 0 && cpuSec <= 0
}
