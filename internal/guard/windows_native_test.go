//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

var procGetShortPathName = modKernel32.NewProc("GetShortPathNameW")

func getShortPathName(p string) (string, error) {
	in, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, len(p)+128)
	for {
		n, _, callErr := procGetShortPathName.Call(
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

// TestWindowsShortName83Paths verifies that 8.3 short paths (such as
// C:\Users\RUNNER~1\... on Windows GitHub Actions runners) compare equal to
// their long names in within(), samePath(), CheckGrant(), CheckFileFetch(),
// and normalizePath() while symlinks remain rejected.
func TestWindowsShortName83Paths(t *testing.T) {
	base := normalizePath(t.TempDir())
	longRoot := filepath.Join(base, "RunnerAdminLongRootFolder")
	subDir := filepath.Join(longRoot, "ProjectSubFolder")
	sshDir := filepath.Join(longRoot, ".ssh")
	for _, d := range []string{subDir, sshDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	sampleFile := filepath.Join(subDir, "hello.txt")
	if err := os.WriteFile(sampleFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	shortRoot, err := getShortPathName(longRoot)
	if err != nil {
		t.Fatalf("GetShortPathNameW(%q): %v", longRoot, err)
	}
	shortSub, err := getShortPathName(subDir)
	if err != nil {
		t.Fatalf("GetShortPathNameW(%q): %v", subDir, err)
	}

	if !samePath(longRoot, shortRoot) {
		t.Fatalf("samePath(%q, %q) = false, want true", longRoot, shortRoot)
	}
	if !within(sampleFile, shortRoot) {
		t.Fatalf("within(%q, %q) = false, want true", sampleFile, shortRoot)
	}
	if !within(filepath.Join(shortSub, "hello.txt"), longRoot) {
		t.Fatalf("within(short child, long root) = false, want true")
	}
	// Non-existent leaf under a short-name ancestor also normalizes.
	futureShort := filepath.Join(shortRoot, "not-yet-created", "new.txt")
	futureLong := filepath.Join(longRoot, "not-yet-created", "new.txt")
	if !within(futureShort, longRoot) || !samePath(futureShort, futureLong) {
		t.Fatalf("non-existent leaf normalization failed: short=%q long=%q", normalizePath(futureShort), normalizePath(futureLong))
	}

	// CheckGrant with 8.3 short paths for root, grant, and home.
	real, reason := CheckGrant(shortSub, []string{shortRoot}, shortRoot)
	if reason != "" || !samePath(real, subDir) {
		t.Fatalf("CheckGrant(shortSub) = (%q, %q), want (%q, \"\")", real, reason, subDir)
	}
	if _, denyReason := CheckGrant(filepath.Join(shortRoot, ".ssh"), []string{shortRoot}, shortRoot); !strings.Contains(denyReason, "deny list") {
		t.Fatalf("CheckGrant(short .ssh) = %q, want deny list refusal", denyReason)
	}

	// CheckFileFetch with short-name root/grant and long-name file (and vice versa).
	fetchedReal, _, _, fetchErr := CheckFileFetch(sampleFile, []string{shortRoot}, []Grant{{Path: shortSub, Mode: "read"}}, true, shortRoot, nil, "")
	if fetchErr != "" || !samePath(fetchedReal, sampleFile) {
		t.Fatalf("CheckFileFetch(longFile, shortGrant) = (%q, %q), want success", fetchedReal, fetchErr)
	}
	fetchedShort, _, _, fetchErr2 := CheckFileFetch(filepath.Join(shortSub, "hello.txt"), []string{longRoot}, []Grant{{Path: subDir, Mode: "read"}}, true, longRoot, nil, "")
	if fetchErr2 != "" || !samePath(fetchedShort, sampleFile) {
		t.Fatalf("CheckFileFetch(shortFile, longGrant) = (%q, %q), want success", fetchedShort, fetchErr2)
	}

	// A symlink is NOT equal to its target under samePath() because
	// GetLongPathNameW expands 8.3 names without following symlinks.
	linkDir := filepath.Join(base, "LinkToSub")
	if err := os.Symlink(subDir, linkDir); err == nil {
		if samePath(subDir, linkDir) {
			t.Fatalf("samePath(%q, %q) = true for symlink, want false", subDir, linkDir)
		}
	}

	// Also exercise a real 8.3 system path if present when the temp volume
	// has 8.3 name creation disabled.
	if shortRoot == longRoot {
		if _, err := os.Stat(`C:\PROGRA~1`); err == nil {
			norm := normalizePath(`C:\PROGRA~1`)
			if strings.Contains(norm, "~") {
				t.Fatalf("normalizePath(C:\\PROGRA~1) = %q, expected expanded long name", norm)
			}
			if !within(`C:\Program Files\Common Files`, `C:\PROGRA~1`) {
				t.Fatalf("within failed for C:\\PROGRA~1 vs C:\\Program Files")
			}
		}
	}
}

// TestWindowsOpenNoFollowAppendAndVerify verifies handle-based reparse-point
// rejection (no TOCTOU window between Lstat and OpenFile) and regular append.
func TestWindowsOpenNoFollowAppendAndVerify(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "exclude")

	f, err := openNoFollowAppend(target)
	if err != nil {
		t.Fatalf("openNoFollowAppend create: %v", err)
	}
	if _, err := f.WriteString("first\n"); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := verifyOpenedPath(f, target); err != nil {
		_ = f.Close()
		t.Fatalf("verifyOpenedPath on created file: %v", err)
	}
	_ = f.Close()

	f2, err := openNoFollowAppend(target)
	if err != nil {
		t.Fatalf("openNoFollowAppend append: %v", err)
	}
	if _, err := f2.WriteString("second\n"); err != nil {
		_ = f2.Close()
		t.Fatal(err)
	}
	_ = f2.Close()

	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "first\nsecond\n" {
		t.Fatalf("content = %q, want %q", raw, "first\nsecond\n")
	}

	// Symlink at the target path must be refused without touching the link target.
	outside := filepath.Join(dir, "outside.txt")
	if err := os.WriteFile(outside, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "exclude-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if bad, err := openNoFollowAppend(link); err == nil {
		_ = bad.Close()
		t.Fatal("openNoFollowAppend followed a symlink")
	}
	after, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != "untouched\n" {
		t.Fatalf("symlink target was modified: %q", after)
	}

	// Opening a directory must also be refused.
	sub := filepath.Join(dir, "adir")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if bad, err := openNoFollowAppend(sub); err == nil {
		_ = bad.Close()
		t.Fatal("openNoFollowAppend opened a directory")
	}
}
