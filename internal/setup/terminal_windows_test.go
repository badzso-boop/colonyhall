// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package setup

import "os/exec"

// detachTerminal does nothing: install.sh does not support Windows.
func detachTerminal(*exec.Cmd) {}
