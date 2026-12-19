//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandle = modKernel32.NewProc("GetFinalPathNameByHandleW")
)

// openNoFollowAppend opens p for append/create on Windows, refusing symlinks
// and NTFS reparse points (junctions, symlinks) both before and after open.
func openNoFollowAppend(p string) (*os.File, error) {
	if err := rejectReparsePoint(p); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	if err := rejectReparsePoint(p); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// verifyOpenedPath confirms the opened file handle on Windows still points to
// realPath and that realPath was not swapped for a symlink or reparse point.
func verifyOpenedPath(f *os.File, realPath string) error {
	if err := rejectReparsePoint(realPath); err != nil {
		return fmt.Errorf("path changed after the check: %w", err)
	}
	opened, err := finalPathByHandle(syscall.Handle(f.Fd()))
	if err == nil && opened != "" {
		want := filepath.Clean(realPath)
		if resolved, rerr := filepath.EvalSymlinks(want); rerr == nil {
			want = filepath.Clean(resolved)
		}
		if !strings.EqualFold(filepath.Clean(opened), want) {
			return fmt.Errorf("path changed after the check: %s", opened)
		}
	}
	return nil
}

func finalPathByHandle(h syscall.Handle) (string, error) {
	buf := make([]uint16, 512)
	for {
		n, _, err := procGetFinalPathNameByHandle.Call(
			uintptr(h),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0, // FILE_NAME_NORMALIZED | VOLUME_NAME_DOS
		)
		if n == 0 {
			return "", err
		}
		if int(n) < len(buf) {
			s := syscall.UTF16ToString(buf[:n])
			// Strip Windows extended-length path prefix (`\\?\` or `\\?\UNC\`).
			if strings.HasPrefix(s, `\\?\UNC\`) {
				s = `\\` + s[len(`\\?\UNC\`):]
			} else if strings.HasPrefix(s, `\\?\`) {
				s = s[len(`\\?\`):]
			}
			return s, nil
		}
		buf = make([]uint16, n+1)
	}
}

func rejectReparsePoint(p string) error {
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", p)
	}
	if attr, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		if attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("%s is a reparse point", p)
		}
	}
	return nil
}
