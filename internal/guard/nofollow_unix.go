//go:build !windows

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"fmt"
	"os"
	"syscall"
)

// openNoFollowAppend opens p for append/create without following a symlink at p.
func openNoFollowAppend(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o644)
}

// verifyOpenedPath confirms the open file descriptor still refers to realPath
// (not a symlink swapped in between the path check and os.Open).
func verifyOpenedPath(f *os.File, realPath string) error {
	if opened, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd())); err == nil && opened != realPath {
		return fmt.Errorf("path changed after the check: %s", opened)
	}
	return nil
}
