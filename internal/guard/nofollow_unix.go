//go:build !windows

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func isAddrNotAvail(err error) bool {
	return errors.Is(err, syscall.EADDRNOTAVAIL)
}

func normalizePath(p string) string {
	return filepath.Clean(p)
}

func samePath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

// openNoFollowAppend opens p for append/create without following a symlink at p.
func openNoFollowAppend(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o644)
}

// verifyOpenedPath confirms the opened file descriptor still points to realPath.
func verifyOpenedPath(f *os.File, realPath string) error {
	if opened, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd())); err == nil && filepath.Clean(opened) != filepath.Clean(realPath) {
		return fmt.Errorf("path changed after the check: %s", opened)
	}
	return nil
}
