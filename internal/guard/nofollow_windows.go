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

const (
	winWSAEAddrNotAvail         = syscall.Errno(10049)
	winFileAppendData           = 0x0004
	winFileReadAttributes       = 0x0080
	winSynchronize              = 0x00100000
	winFileFlagOpenReparsePoint = 0x00200000
)

var (
	modKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandle = modKernel32.NewProc("GetFinalPathNameByHandleW")
	procGetLongPathName          = modKernel32.NewProc("GetLongPathNameW")
)

// normalizePath expands Windows 8.3 short path components (e.g. RUNNER~1) to
// their long names via GetLongPathNameW without following symlinks, so paths
// compare consistently against filepath.EvalSymlinks output. If p does not
// exist yet, the deepest existing ancestor is expanded and the remaining
// relative components are reattached.
func normalizePath(p string) string {
	clean := filepath.Clean(p)
	if clean == "" || clean == "." {
		return clean
	}
	if long, err := getLongPathName(clean); err == nil && long != "" {
		return filepath.Clean(long)
	}
	cur := clean
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if long, err := getLongPathName(cur); err == nil && long != "" {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, filepath.Clean(long))
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...)
		}
	}
}

func samePath(a, b string) bool {
	return strings.EqualFold(normalizePath(a), normalizePath(b))
}

func isAddrNotAvail(err error) bool {
	return errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, winWSAEAddrNotAvail)
}

func getLongPathName(p string) (string, error) {
	in, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, len(p)+128)
	for {
		n, _, callErr := procGetLongPathName.Call(
			uintptr(unsafe.Pointer(in)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
		)
		if n == 0 {
			return "", callErr
		}
		if int(n) < len(buf) {
			return syscall.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, n+1)
	}
}

// openNoFollowAppend opens p for append/create on Windows without following
// symlinks or NTFS reparse points. It opens with FILE_FLAG_OPEN_REPARSE_POINT
// and inspects the opened handle directly (GetFileInformationByHandle +
// GetFinalPathNameByHandleW), closing it before any write if it is a reparse
// point, directory, or resolved outside the expected parent directory.
func openNoFollowAppend(p string) (*os.File, error) {
	pPtr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(
		pPtr,
		winFileAppendData|winFileReadAttributes|winSynchronize,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil,
		syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_NORMAL|winFileFlagOpenReparsePoint,
		0,
	)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: p, Err: err}
	}
	if err := verifyHandleRegular(h, p); err != nil {
		_ = syscall.CloseHandle(h)
		return nil, err
	}
	opened, err := finalPathByHandle(h)
	if err != nil || opened == "" {
		_ = syscall.CloseHandle(h)
		return nil, fmt.Errorf("verify opened path %s: %w", p, err)
	}
	cleanP := filepath.Clean(p)
	parent := filepath.Dir(cleanP)
	if resolvedParent, rerr := filepath.EvalSymlinks(parent); rerr == nil {
		parent = resolvedParent
	} else {
		parent = normalizePath(parent)
	}
	want := filepath.Join(parent, filepath.Base(cleanP))
	if !strings.EqualFold(filepath.Clean(opened), filepath.Clean(want)) {
		_ = syscall.CloseHandle(h)
		return nil, fmt.Errorf("path changed during open: %s", opened)
	}
	return os.NewFile(uintptr(h), p), nil
}

// verifyOpenedPath confirms the opened file handle on Windows is a regular
// non-reparse file whose final path matches realPath.
func verifyOpenedPath(f *os.File, realPath string) error {
	h := syscall.Handle(f.Fd())
	if err := verifyHandleRegular(h, realPath); err != nil {
		return fmt.Errorf("path changed after the check: %w", err)
	}
	opened, err := finalPathByHandle(h)
	if err != nil || opened == "" {
		return fmt.Errorf("path changed after the check: %w", err)
	}
	want := normalizePath(realPath)
	if !strings.EqualFold(filepath.Clean(opened), want) {
		return fmt.Errorf("path changed after the check: %s", opened)
	}
	return nil
}

func verifyHandleRegular(h syscall.Handle, p string) error {
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("%s is a reparse point", p)
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return fmt.Errorf("%s is not a regular file", p)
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
