// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const (
	maxMCPArchiveBytes  = 50 << 20  // 50 MiB compressed
	maxMCPUnpackedBytes = 200 << 20 // 200 MiB unpacked
	maxMCPArchiveFiles  = 5000
	mcpMaxBuildLines    = 100
)

func cleanArchiveMemberPath(raw string) (string, error) {
	if raw == "" || strings.ContainsRune(raw, '\x00') || strings.ContainsRune(raw, '\\') || strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("unsafe archive path %q", raw)
	}
	if len(raw) >= 2 && ((raw[0] >= 'A' && raw[0] <= 'Z') || (raw[0] >= 'a' && raw[0] <= 'z')) && raw[1] == ':' {
		return "", fmt.Errorf("unsafe archive path %q", raw)
	}
	trimmed := strings.TrimPrefix(raw, "./")
	if trimmed == "" || trimmed == "." {
		return "", nil
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("path traversal in archive entry %q", raw)
		}
	}
	clean := path.Clean(trimmed)
	if clean == "." || clean == "" {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("path traversal in archive entry %q", raw)
	}
	return clean, nil
}

// extractArchiveSafely verifies SHA-256 and extracts a .zip or .tar.gz archive
// into destDir while enforcing size, file count, path-traversal, and no-link limits.
func extractArchiveSafely(raw []byte, expectedSHA, format, destDir string) error {
	if len(raw) == 0 {
		return errors.New("empty archive")
	}
	if int64(len(raw)) > maxMCPArchiveBytes {
		return errors.New("archive exceeds 50 MiB size limit")
	}
	if expectedSHA != "" {
		sum := sha256.Sum256(raw)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), expectedSHA) {
			return errors.New("archive SHA-256 mismatch")
		}
	}
	if format == "" {
		if len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' {
			format = "zip"
		} else if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
			format = "tar.gz"
		}
	}
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return err
	}
	switch format {
	case "zip":
		return extractZipSafely(raw, destDir)
	case "tar.gz":
		return extractTarGzSafely(raw, destDir)
	default:
		return fmt.Errorf("unsupported archive format %q", format)
	}
}

func commonTopPrefix(paths []string) string {
	prefix := ""
	for i, p := range paths {
		seg, _, ok := strings.Cut(p, "/")
		if !ok || seg == "" {
			return ""
		}
		if i == 0 {
			prefix = seg + "/"
		} else if !strings.HasPrefix(p, prefix) {
			return ""
		}
	}
	return prefix
}

func safeDestPath(destDir, rel string) (string, error) {
	base := filepath.Clean(destDir)
	target := filepath.Join(base, filepath.FromSlash(rel))
	r, err := filepath.Rel(base, target)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", fmt.Errorf("archive path escapes project folder: %q", rel)
	}
	return target, nil
}

func extractZipSafely(raw []byte, destDir string) error {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return fmt.Errorf("invalid zip archive: %w", err)
	}
	if len(zr.File) > maxMCPArchiveFiles {
		return errors.New("archive exceeds file count limit")
	}
	var filePaths []string
	for _, f := range zr.File {
		clean, err := cleanArchiveMemberPath(f.Name)
		if err != nil {
			return err
		}
		mode := f.FileInfo().Mode()
		if mode&os.ModeSymlink != 0 || (mode.Type() != 0 && !f.FileInfo().IsDir()) {
			return fmt.Errorf("symlinks and special files are not allowed in archive: %q", f.Name)
		}
		if !f.FileInfo().IsDir() && clean != "" {
			filePaths = append(filePaths, clean)
		}
	}
	prefix := commonTopPrefix(filePaths)

	var total int64
	for _, f := range zr.File {
		clean, err := cleanArchiveMemberPath(f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() || clean == "" {
			continue
		}
		rel := strings.TrimPrefix(clean, prefix)
		if rel == "" {
			continue
		}
		target, err := safeDestPath(destDir, rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := os.FileMode(0o600)
		if f.Mode()&0o111 != 0 {
			perm = 0o700
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			_ = rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, maxMCPUnpackedBytes-total+1))
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		total += n
		if total > maxMCPUnpackedBytes {
			return errors.New("archive exceeds 200 MiB unpacked size limit")
		}
	}
	return nil
}

func extractTarGzSafely(raw []byte, destDir string) error {
	// Pass 1: validate every entry and compute common top-level directory prefix.
	gr1, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("invalid tar.gz archive: %w", err)
	}
	tr1 := tar.NewReader(io.LimitReader(gr1, maxMCPUnpackedBytes+(64<<20)))
	var filePaths []string
	var count int
	for {
		hdr, err := tr1.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			_ = gr1.Close()
			return fmt.Errorf("invalid tar archive: %w", err)
		}
		count++
		if count > maxMCPArchiveFiles {
			_ = gr1.Close()
			return errors.New("archive exceeds file count limit")
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			_ = gr1.Close()
			return fmt.Errorf("symlinks and hard links are not allowed in archive: %q", hdr.Name)
		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue
		case tar.TypeDir:
			if _, err := cleanArchiveMemberPath(hdr.Name); err != nil {
				_ = gr1.Close()
				return err
			}
			continue
		case tar.TypeReg:
			clean, err := cleanArchiveMemberPath(hdr.Name)
			if err != nil {
				_ = gr1.Close()
				return err
			}
			if clean != "" {
				filePaths = append(filePaths, clean)
			}
		default:
			_ = gr1.Close()
			return fmt.Errorf("unsupported tar entry type %q", hdr.Name)
		}
	}
	_ = gr1.Close()

	prefix := commonTopPrefix(filePaths)

	// Pass 2: extract regular files with strict decompressed byte limit.
	gr2, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer func() { _ = gr2.Close() }()
	tr2 := tar.NewReader(io.LimitReader(gr2, maxMCPUnpackedBytes+(64<<20)))
	var total int64
	for {
		hdr, err := tr2.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean, err := cleanArchiveMemberPath(hdr.Name)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(clean, prefix)
		if rel == "" {
			continue
		}
		target, err := safeDestPath(destDir, rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		perm := os.FileMode(0o600)
		if hdr.Mode&0o111 != 0 {
			perm = 0o700
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(tr2, maxMCPUnpackedBytes-total+1))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		total += n
		if total > maxMCPUnpackedBytes {
			return errors.New("archive exceeds 200 MiB unpacked size limit")
		}
	}
	return nil
}

func validateGuardGitURL(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "-") || strings.ContainsAny(s, " \t\r\n\x00") {
		return errors.New("invalid git repository URL")
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "ext::") {
		return errors.New("local git URLs are not allowed")
	}
	return nil
}

func cloneGitProject(ctx context.Context, gitURL, gitRef, destDir string, env []string, logLine func(string)) error {
	if err := validateGuardGitURL(gitURL); err != nil {
		return err
	}
	if strings.HasPrefix(strings.TrimSpace(gitRef), "-") {
		return errors.New("invalid git ref")
	}
	gitEnv := append([]string{}, env...)
	gitEnv = append(gitEnv, "GIT_TERMINAL_PROMPT=0")

	args := []string{"clone", "--depth", "1"}
	if gitRef != "" {
		args = append(args, "--branch", gitRef)
	}
	args = append(args, "--", gitURL, destDir)
	err := runLoggedCommand(ctx, "", "git", args, gitEnv, logLine)
	if err != nil && gitRef != "" {
		// Fallback for commit SHA refs that --branch cannot clone directly.
		_ = os.RemoveAll(destDir)
		if err2 := runLoggedCommand(ctx, "", "git", []string{"clone", "--depth", "1", "--", gitURL, destDir}, gitEnv, logLine); err2 != nil {
			return err2
		}
		if err2 := runLoggedCommand(ctx, destDir, "git", []string{"fetch", "--depth", "1", "origin", gitRef}, gitEnv, logLine); err2 != nil {
			return err2
		}
		if err2 := runLoggedCommand(ctx, destDir, "git", []string{"checkout", "FETCH_HEAD"}, gitEnv, logLine); err2 != nil {
			return err2
		}
	} else if err != nil {
		return err
	}
	return verifyProjectTreeBounds(destDir)
}

// verifyProjectTreeBounds ensures a cloned Git repository obeys the same
// unpacked size, file count, and no-escaping-symlink limits as an archive.
func verifyProjectTreeBounds(root string) error {
	cleanRoot := filepath.Clean(root)
	var totalBytes int64
	var fileCount int
	return filepath.WalkDir(cleanRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		fileCount++
		if fileCount > maxMCPArchiveFiles {
			return errors.New("project exceeds 5000 files limit")
		}
		if d.Type()&os.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(p)
			if err != nil {
				return fmt.Errorf("broken symlink in project: %q", p)
			}
			rel, err := filepath.Rel(cleanRoot, filepath.Clean(target))
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return fmt.Errorf("symlink points outside project folder: %q", p)
			}
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			totalBytes += info.Size()
			if totalBytes > maxMCPUnpackedBytes {
				return errors.New("project exceeds 200 MiB size limit")
			}
		}
		return nil
	})
}

// defaultBuildHosts are the package registries a custom project's install
// step may reach from the sandbox, besides the server's own network list.
var defaultBuildHosts = map[string][]string{
	"node":   {"registry.npmjs.org:443"},
	"python": {"pypi.org:443", "files.pythonhosted.org:443"},
}

// buildNetwork is what an install or build step may reach: the runtime's
// package registry and the addresses the person listed for the server.
func buildNetwork(runtimeName string, extra []string) []string {
	out := append([]string{}, defaultBuildHosts[runtimeName]...)
	for _, h := range extra {
		if !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// runBuildStep runs one install or build command of a custom project. It runs
// arbitrary code (package scripts), so it gets the same sandbox as the server
// when the server is sandboxed: the project folder and a temporary home are
// writable, the guard's token files and the real home are not visible, and
// the network is limited to buildNetwork. Memory and CPU time are limited.
func (m *MCPManager) runBuildStep(ctx context.Context, inst *managedMCP, dir, home, cmdLine string, env []string) error {
	cpuSec := int(m.cfg.BuildTimeout.Seconds())
	if !inst.spec.Sandbox {
		exe, args := m.limited("/bin/sh", []string{"-c", cmdLine}, m.cfg.MemoryLimitMB, cpuSec)
		return runPreparedCommand(buildShellCommand(ctx, exe, args, cmdLine), dir, env, inst.appendBuildLine)
	}
	runtimeName := ""
	if inst.spec.Project != nil {
		runtimeName = inst.spec.Project.Runtime
	}
	cmd, proxy, err := m.sandboxCommand(ctx, sandboxSpec{
		connectorID: inst.spec.ConnectorID,
		cmdPath:     "/bin/sh",
		args:        []string{"-c", cmdLine},
		env:         env,
		network:     buildNetwork(runtimeName, inst.spec.Network),
		rwDirs:      []string{dir, home},
		chdir:       dir,
		proxySock:   "build-proxy.sock",
		memMB:       m.cfg.MemoryLimitMB,
		cpuSec:      cpuSec,
	})
	if err != nil {
		return err
	}
	if proxy != nil {
		defer func() { _ = proxy.Close() }()
	}
	return runPreparedCommand(cmd, "", cmd.Env, inst.appendBuildLine)
}

func runLoggedCommand(ctx context.Context, dir, exe string, args []string, env []string, logLine func(string)) error {
	return runPreparedCommand(exec.CommandContext(ctx, exe, args...), dir, env, logLine)
}

func runPreparedCommand(cmd *exec.Cmd, dir string, env []string, logLine func(string)) error {
	if dir != "" {
		cmd.Dir = dir
	}
	if env == nil {
		env = []string{}
	}
	cmd.Env = env
	configureProcessGroup(cmd)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			if logLine != nil {
				logLine(sc.Text())
			}
		}
	}()
	err := cmd.Run()
	_ = pw.Close()
	<-done
	_ = pr.Close()
	return err
}

// cleanProjectEnv builds an isolated environment for building or running a
// custom MCP project: only minimal OS path/temp variables plus the connector's
// own explicit env (never inheriting guard tokens or Claude credentials).
func cleanProjectEnv(base map[string]string, tempHome string) []string {
	merged := make(map[string]string, len(base)+4)
	if p := os.Getenv("PATH"); p != "" {
		merged["PATH"] = p
	}
	if runtime.GOOS == "windows" {
		if sr := os.Getenv("SystemRoot"); sr != "" {
			merged["SystemRoot"] = sr
		}
		if cs := os.Getenv("COMSPEC"); cs != "" {
			merged["COMSPEC"] = cs
		}
	}
	if tempHome != "" {
		merged["HOME"] = tempHome
		merged["TMPDIR"] = tempHome
		if runtime.GOOS == "windows" {
			merged["USERPROFILE"] = tempHome
			merged["TEMP"] = tempHome
			merged["TMP"] = tempHome
		}
	}
	for k, v := range base {
		merged[k] = v
	}
	out := make([]string, 0, len(merged))
	for k, v := range merged {
		out = append(out, k+"="+v)
	}
	return out
}
