// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Archive and custom MCP project limits (#107).
const (
	MaxArchiveBytes  = 50 << 20  // 50 MiB compressed upload
	MaxUnpackedBytes = 200 << 20 // 200 MiB total decompressed
	MaxArchiveFiles  = 5000      // max file/directory entries in one archive
	maxMetaFileBytes = 256 << 10 // max bytes read from package.json / pyproject.toml
)

// Supported custom MCP runtimes (#107).
const (
	RuntimeNode   = "node"
	RuntimePython = "python"

	SourceArchive = "archive"
	SourceGit     = "git"

	ArchiveFormatZip   = "zip"
	ArchiveFormatTarGz = "tar.gz"
)

// ArchiveInspection summarizes a validated archive and any detected runtime/run defaults.
type ArchiveInspection struct {
	SHA256         string   `json:"sha256"`
	Format         string   `json:"format"`
	ArchiveBytes   int64    `json:"archive_bytes"`
	UnpackedBytes  int64    `json:"unpacked_bytes"`
	FileCount      int      `json:"file_count"`
	Runtime        string   `json:"runtime,omitempty"`
	InstallCommand string   `json:"install_command,omitempty"`
	BuildCommand   string   `json:"build_command,omitempty"`
	StartCommand   string   `json:"start_command,omitempty"`
	StartArgs      []string `json:"start_args,omitempty"`
}

// CleanArchivePath validates a single archive member path and returns its
// normalized slash-separated relative path (empty for "."). Refuses absolute
// paths, Windows drive prefixes, backslashes, NUL bytes, and any ".." segment.
func CleanArchivePath(raw string) (string, error) {
	if raw == "" {
		return "", ErrBadArchivePath
	}
	if strings.ContainsRune(raw, '\x00') || strings.ContainsRune(raw, '\\') {
		return "", ErrBadArchivePath
	}
	if strings.HasPrefix(raw, "/") {
		return "", ErrBadArchivePath
	}
	// Reject Windows drive letters like "C:foo" or "C:/foo".
	if len(raw) >= 2 && ((raw[0] >= 'A' && raw[0] <= 'Z') || (raw[0] >= 'a' && raw[0] <= 'z')) && raw[1] == ':' {
		return "", ErrBadArchivePath
	}
	trimmed := strings.TrimPrefix(raw, "./")
	if trimmed == "" || trimmed == "." {
		return "", nil
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "", ErrBadArchivePath
		}
	}
	clean := path.Clean(trimmed)
	if clean == "." || clean == "" {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", ErrBadArchivePath
	}
	return clean, nil
}

// InspectArchive validates an uploaded .zip or .tar.gz archive in memory
// (enforcing compressed size, decompressed size, file count, path traversal,
// and symlink/hardlink rules) and infers runtime/commands from project files.
func InspectArchive(_ string, raw []byte) (ArchiveInspection, error) {
	if len(raw) == 0 {
		return ArchiveInspection{}, ErrBadArchive
	}
	if int64(len(raw)) > MaxArchiveBytes {
		return ArchiveInspection{}, ErrArchiveTooLarge
	}
	format := detectArchiveFormat(raw)
	if format == "" {
		return ArchiveInspection{}, ErrBadArchiveFormat
	}

	var entries []inspectedEntry
	var totalUnpacked int64
	var fileCount int
	var err error
	switch format {
	case ArchiveFormatZip:
		entries, totalUnpacked, fileCount, err = scanZip(raw)
	case ArchiveFormatTarGz:
		entries, totalUnpacked, fileCount, err = scanTarGz(raw)
	}
	if err != nil {
		return ArchiveInspection{}, err
	}
	if fileCount == 0 {
		return ArchiveInspection{}, ErrBadArchive
	}

	sum := sha256.Sum256(raw)
	ins := ArchiveInspection{
		SHA256:        hex.EncodeToString(sum[:]),
		Format:        format,
		ArchiveBytes:  int64(len(raw)),
		UnpackedBytes: totalUnpacked,
		FileCount:     fileCount,
	}
	detectProjectDefaults(entries, &ins)
	return ins, nil
}

func detectArchiveFormat(raw []byte) string {
	if len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && (raw[2] == 0x03 || raw[2] == 0x05) {
		return ArchiveFormatZip
	}
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		return ArchiveFormatTarGz
	}
	return ""
}

type inspectedEntry struct {
	path string
	data []byte // populated only for small metadata files
}

func wantsMetaRead(rel string) bool {
	base := path.Base(rel)
	return base == "package.json" || base == "pyproject.toml" || base == "requirements.txt"
}

func scanZip(raw []byte) ([]inspectedEntry, int64, int, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("%w: %w", ErrBadArchive, err)
	}
	var entries []inspectedEntry
	var totalUnpacked int64
	var fileCount int
	for _, f := range zr.File {
		fileCount++
		if fileCount > MaxArchiveFiles {
			return nil, 0, 0, ErrArchiveTooManyFiles
		}
		clean, err := CleanArchivePath(f.Name)
		if err != nil {
			return nil, 0, 0, err
		}
		mode := f.Mode()
		if mode&0o170000 == 0o120000 || mode&^0o777777 != 0 {
			// Refuse symlinks and non-regular special file modes.
			if mode&0o120000 == 0o120000 {
				return nil, 0, 0, ErrArchiveLinkNotAllowed
			}
		}
		if f.FileInfo().Mode()&0o120000 != 0 && f.FileInfo().Mode()&0o170000 == 0o120000 {
			return nil, 0, 0, ErrArchiveLinkNotAllowed
		}
		if f.FileInfo().Mode().Type() != 0 && !f.FileInfo().IsDir() {
			return nil, 0, 0, ErrArchiveLinkNotAllowed
		}
		if f.FileInfo().IsDir() || clean == "" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, 0, 0, fmt.Errorf("%w: %w", ErrBadArchive, err)
		}
		remaining := MaxUnpackedBytes - totalUnpacked
		limited := io.LimitReader(rc, remaining+1)
		var buf bytes.Buffer
		var n int64
		if wantsMetaRead(clean) {
			n, err = io.Copy(&buf, io.LimitReader(limited, maxMetaFileBytes+1))
			if err == nil && n > maxMetaFileBytes {
				var more int64
				more, err = io.Copy(io.Discard, limited)
				n += more
				buf.Reset()
			}
		} else {
			n, err = io.Copy(io.Discard, limited)
		}
		_ = rc.Close()
		if err != nil {
			return nil, 0, 0, fmt.Errorf("%w: %w", ErrBadArchive, err)
		}
		totalUnpacked += n
		if totalUnpacked > MaxUnpackedBytes {
			return nil, 0, 0, ErrArchiveTooLarge
		}
		entries = append(entries, inspectedEntry{path: clean, data: buf.Bytes()})
	}
	return entries, totalUnpacked, fileCount, nil
}

func scanTarGz(raw []byte) ([]inspectedEntry, int64, int, error) {
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("%w: %w", ErrBadArchive, err)
	}
	defer func() { _ = gr.Close() }()
	// Bound total decompressed tar stream to prevent gzip-bomb OOM in tar headers too.
	tr := tar.NewReader(io.LimitReader(gr, MaxUnpackedBytes+(64<<20)))
	var entries []inspectedEntry
	var totalUnpacked int64
	var fileCount int
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, 0, 0, fmt.Errorf("%w: %w", ErrBadArchive, err)
		}
		fileCount++
		if fileCount > MaxArchiveFiles {
			return nil, 0, 0, ErrArchiveTooManyFiles
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			return nil, 0, 0, ErrArchiveLinkNotAllowed
		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue
		case tar.TypeDir:
			if _, err := CleanArchivePath(hdr.Name); err != nil {
				return nil, 0, 0, err
			}
			continue
		case tar.TypeReg:
		default:
			return nil, 0, 0, ErrArchiveLinkNotAllowed
		}
		clean, err := CleanArchivePath(hdr.Name)
		if err != nil {
			return nil, 0, 0, err
		}
		if clean == "" {
			continue
		}
		remaining := MaxUnpackedBytes - totalUnpacked
		limited := io.LimitReader(tr, remaining+1)
		var buf bytes.Buffer
		var n int64
		if wantsMetaRead(clean) {
			n, err = io.Copy(&buf, io.LimitReader(limited, maxMetaFileBytes+1))
			if err == nil && n > maxMetaFileBytes {
				var more int64
				more, err = io.Copy(io.Discard, limited)
				n += more
				buf.Reset()
			}
		} else {
			n, err = io.Copy(io.Discard, limited)
		}
		if err != nil {
			return nil, 0, 0, fmt.Errorf("%w: %w", ErrBadArchive, err)
		}
		totalUnpacked += n
		if totalUnpacked > MaxUnpackedBytes {
			return nil, 0, 0, ErrArchiveTooLarge
		}
		entries = append(entries, inspectedEntry{path: clean, data: buf.Bytes()})
	}
	return entries, totalUnpacked, fileCount, nil
}

// stripCommonRoot removes a single shared top-level directory prefix when every
// file sits underneath it (typical GitHub / npm tarball layout).
func stripCommonRoot(entries []inspectedEntry) map[string][]byte {
	prefix := ""
	for i, e := range entries {
		seg, _, ok := strings.Cut(e.path, "/")
		if !ok || seg == "" {
			prefix = ""
			break
		}
		if i == 0 {
			prefix = seg + "/"
		} else if !strings.HasPrefix(e.path, prefix) {
			prefix = ""
			break
		}
	}
	files := make(map[string][]byte, len(entries))
	for _, e := range entries {
		p := strings.TrimPrefix(e.path, prefix)
		files[p] = e.data
	}
	return files
}

func detectProjectDefaults(entries []inspectedEntry, ins *ArchiveInspection) {
	files := stripCommonRoot(entries)

	if pkgRaw, ok := files["package.json"]; ok && len(pkgRaw) > 0 {
		ins.Runtime = RuntimeNode
		if _, hasLock := files["package-lock.json"]; hasLock {
			ins.InstallCommand = "npm ci"
		} else {
			ins.InstallCommand = "npm install"
		}
		var pkg struct {
			Main    string            `json:"main"`
			Bin     json.RawMessage   `json:"bin"`
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal(pkgRaw, &pkg) == nil {
			if strings.TrimSpace(pkg.Scripts["build"]) != "" {
				ins.BuildCommand = "npm run build"
			}
			entry := firstNodeEntry(pkg.Bin, pkg.Main, files)
			if entry != "" {
				ins.StartCommand = "node"
				ins.StartArgs = []string{entry}
			} else if strings.TrimSpace(pkg.Scripts["start"]) != "" {
				ins.StartCommand = "npm"
				ins.StartArgs = []string{"start"}
			}
		}
		if ins.StartCommand == "" {
			ins.StartCommand = "node"
			ins.StartArgs = []string{"index.js"}
		}
		return
	}

	_, hasPyproject := files["pyproject.toml"]
	_, hasReqs := files["requirements.txt"]
	pyEntry := firstMatchingFile(files, "server.py", "main.py", "app.py", "src/server.py", "src/main.py")
	if hasPyproject || hasReqs || pyEntry != "" {
		ins.Runtime = RuntimePython
		if hasReqs {
			ins.InstallCommand = "pip install -r requirements.txt"
		} else if hasPyproject {
			ins.InstallCommand = "pip install ."
		}
		if pyEntry != "" {
			ins.StartCommand = "python3"
			ins.StartArgs = []string{pyEntry}
		} else if pyRaw := files["pyproject.toml"]; len(pyRaw) > 0 {
			if mod := detectPyprojectScript(string(pyRaw)); mod != "" {
				ins.StartCommand = mod
				ins.StartArgs = []string{}
			} else {
				ins.StartCommand = "python3"
				ins.StartArgs = []string{"server.py"}
			}
		} else {
			ins.StartCommand = "python3"
			ins.StartArgs = []string{"server.py"}
		}
		return
	}

	if jsEntry := firstMatchingFile(files, "dist/index.js", "index.js", "server.js", "src/index.js"); jsEntry != "" {
		ins.Runtime = RuntimeNode
		ins.StartCommand = "node"
		ins.StartArgs = []string{jsEntry}
	}
}

func firstNodeEntry(binRaw json.RawMessage, mainField string, files map[string][]byte) string {
	if len(binRaw) > 0 {
		var s string
		if json.Unmarshal(binRaw, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimPrefix(strings.TrimSpace(s), "./")
		}
		var m map[string]string
		if json.Unmarshal(binRaw, &m) == nil {
			for _, v := range m {
				if strings.TrimSpace(v) != "" {
					return strings.TrimPrefix(strings.TrimSpace(v), "./")
				}
			}
		}
	}
	if strings.TrimSpace(mainField) != "" {
		return strings.TrimPrefix(strings.TrimSpace(mainField), "./")
	}
	return firstMatchingFile(files, "dist/index.js", "build/index.js", "index.js", "server.js")
}

func firstMatchingFile(files map[string][]byte, candidates ...string) string {
	for _, c := range candidates {
		if _, ok := files[c]; ok {
			return c
		}
	}
	return ""
}

var pyprojectScriptRe = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9_.-]+)\s*=\s*"[^":]+:[^"]+"`)

func detectPyprojectScript(toml string) string {
	idx := strings.Index(toml, "[project.scripts]")
	if idx < 0 {
		return ""
	}
	section := toml[idx:]
	if next := strings.Index(section[1:], "\n["); next >= 0 {
		section = section[:next+1]
	}
	m := pyprojectScriptRe.FindStringSubmatch(section)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

var scpGitRe = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[A-Za-z0-9._/@-]+$`)

// ValidateGitURL checks that a Git repository address is safe to pass to git
// clone on the guard (no option injection, no file:// or ext:: local paths).
func ValidateGitURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 500 || strings.HasPrefix(s, "-") || strings.ContainsAny(s, " \t\r\n\x00") {
		return "", ErrBadGitURL
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "ext::") {
		return "", ErrBadGitURL
	}
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "ssh://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return "", ErrBadGitURL
		}
		return s, nil
	}
	if scpGitRe.MatchString(s) && !strings.Contains(s, "..") {
		return s, nil
	}
	return "", ErrBadGitURL
}

// ValidateGitRef checks an optional Git branch, tag, or commit reference.
func ValidateGitRef(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if len(s) > 200 || strings.HasPrefix(s, "-") || strings.ContainsAny(s, " \t\r\n\x00~^:?*[\\") ||
		strings.Contains(s, "..") || strings.Contains(s, "@{") {
		return "", ErrBadGitRef
	}
	return s, nil
}

// ValidateProjectCommands validates runtime and install/build/start commands.
func ValidateProjectCommands(runtimeName, installCmd, buildCmd, startCmd string, startArgs []string) error {
	if runtimeName != RuntimeNode && runtimeName != RuntimePython {
		return ErrBadRuntime
	}
	if len(installCmd) > 1000 || strings.ContainsAny(installCmd, "\x00\r\n") {
		return ErrBadCommand
	}
	if len(buildCmd) > 1000 || strings.ContainsAny(buildCmd, "\x00\r\n") {
		return ErrBadCommand
	}
	startCmd = strings.TrimSpace(startCmd)
	if startCmd == "" || len(startCmd) > 500 || strings.ContainsAny(startCmd, "\x00\r\n") {
		return ErrBadCommand
	}
	for _, a := range startArgs {
		if len(a) > 2000 || strings.ContainsRune(a, '\x00') {
			return ErrBadCommand
		}
	}
	return nil
}
