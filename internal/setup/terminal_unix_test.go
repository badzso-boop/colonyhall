// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

//go:build !windows

package setup

import (
	"os/exec"
	"syscall"
)

// detachTerminal runs cmd in its own session, without a controlling
// terminal: /dev/tty cannot be opened, as in CI.
func detachTerminal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
