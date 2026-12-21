// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

func makeZip(t *testing.T, entries []struct {
	name string
	body string
	mode fs.FileMode
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		} else {
			hdr.SetMode(0o644)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTarGz(t *testing.T, entries []struct {
	name     string
	body     string
	typeflag byte
	linkname string
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     0o644,
			Size:     int64(len(e.body)),
			Typeflag: tf,
			Linkname: e.linkname,
		}
		if tf == tar.TypeSymlink || tf == tar.TypeLink || tf == tar.TypeDir {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if tf == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInspectArchiveDetectsNodeAndPython(t *testing.T) {
	nodeZip := makeZip(t, []struct {
		name string
		body string
		mode fs.FileMode
	}{
		{name: "my-mcp-1.0/package.json", body: `{"name":"my-mcp","main":"dist/index.js","scripts":{"build":"tsc"}}`},
		{name: "my-mcp-1.0/package-lock.json", body: `{}`},
		{name: "my-mcp-1.0/dist/index.js", body: `console.log("hi");`},
	})
	ins, err := InspectArchive("my-mcp.zip", nodeZip)
	if err != nil {
		t.Fatalf("InspectArchive node: %v", err)
	}
	if ins.Format != ArchiveFormatZip || ins.Runtime != RuntimeNode ||
		ins.InstallCommand != "npm ci" || ins.BuildCommand != "npm run build" ||
		ins.StartCommand != "node" || len(ins.StartArgs) != 1 || ins.StartArgs[0] != "dist/index.js" {
		t.Fatalf("unexpected node detection: %+v", ins)
	}

	pyTar := makeTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{
		{name: "py-mcp/requirements.txt", body: "mcp>=1.0\n"},
		{name: "py-mcp/server.py", body: "print('ok')\n"},
	})
	insPy, err := InspectArchive("py-mcp.tar.gz", pyTar)
	if err != nil {
		t.Fatalf("InspectArchive python: %v", err)
	}
	if insPy.Format != ArchiveFormatTarGz || insPy.Runtime != RuntimePython ||
		insPy.InstallCommand != "pip install -r requirements.txt" ||
		insPy.StartCommand != "python3" || len(insPy.StartArgs) != 1 || insPy.StartArgs[0] != "server.py" {
		t.Fatalf("unexpected python detection: %+v", insPy)
	}
}

func TestInspectArchiveRefusesMaliciousArchives(t *testing.T) {
	// 1. Path traversal in zip and tar.gz.
	for _, badPath := range []string{"../evil.js", "a/../../evil.js", "/etc/passwd", `a\b.js`, "C:evil.js"} {
		z := makeZip(t, []struct {
			name string
			body string
			mode fs.FileMode
		}{{name: badPath, body: "x"}})
		if _, err := InspectArchive("bad.zip", z); !errors.Is(err, ErrBadArchivePath) {
			t.Errorf("zip path %q: expected ErrBadArchivePath, got %v", badPath, err)
		}
	}

	// 2. Symlink in zip.
	symZip := makeZip(t, []struct {
		name string
		body string
		mode fs.FileMode
	}{{name: "link", body: "/etc/passwd", mode: fs.ModeSymlink | 0o777}})
	if _, err := InspectArchive("sym.zip", symZip); !errors.Is(err, ErrArchiveLinkNotAllowed) {
		t.Fatalf("zip symlink: expected ErrArchiveLinkNotAllowed, got %v", err)
	}

	// 3. Symlink and hardlink in tar.gz.
	symTar := makeTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{{name: "link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}})
	if _, err := InspectArchive("sym.tar.gz", symTar); !errors.Is(err, ErrArchiveLinkNotAllowed) {
		t.Fatalf("tar symlink: expected ErrArchiveLinkNotAllowed, got %v", err)
	}
	hardTar := makeTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{{name: "hard", typeflag: tar.TypeLink, linkname: "/etc/passwd"}})
	if _, err := InspectArchive("hard.tar.gz", hardTar); !errors.Is(err, ErrArchiveLinkNotAllowed) {
		t.Fatalf("tar hardlink: expected ErrArchiveLinkNotAllowed, got %v", err)
	}

	// 4. Zip bomb (>200 MiB unpacked from <250 KiB compressed zeros).
	var bombBuf bytes.Buffer
	zw := zip.NewWriter(&bombBuf)
	w, err := zw.Create("zeros.bin")
	if err != nil {
		t.Fatal(err)
	}
	chunk := make([]byte, 1<<20) // 1 MiB of zeros compresses to ~1 KiB
	for range 205 {
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectArchive("bomb.zip", bombBuf.Bytes()); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("zip bomb: expected ErrArchiveTooLarge, got %v", err)
	}

	// 5. Too many files (>5000).
	var manyBuf bytes.Buffer
	zwMany := zip.NewWriter(&manyBuf)
	for i := range MaxArchiveFiles + 1 {
		f, err := zwMany.Create(fmt.Sprintf("f%d.txt", i))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte("x"))
	}
	if err := zwMany.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectArchive("many.zip", manyBuf.Bytes()); !errors.Is(err, ErrArchiveTooManyFiles) {
		t.Fatalf("too many files: expected ErrArchiveTooManyFiles, got %v", err)
	}
}

func TestValidateGitURLAndRef(t *testing.T) {
	for _, ok := range []string{
		"https://github.com/org/repo.git",
		"http://gitea.lan:3000/org/mcp",
		"ssh://git@github.com/org/repo.git",
		"git@github.com:org/repo.git",
	} {
		if _, err := ValidateGitURL(ok); err != nil {
			t.Errorf("expected valid git URL %q, got %v", ok, err)
		}
	}
	for _, bad := range []string{
		"",
		"file:///etc/passwd",
		"ext::sh -c id",
		"--upload-pack=evil",
		"/local/path/repo",
		"https://github.com/org/repo with spaces",
	} {
		if _, err := ValidateGitURL(bad); !errors.Is(err, ErrBadGitURL) {
			t.Errorf("expected ErrBadGitURL for %q, got %v", bad, err)
		}
	}
	if _, err := ValidateGitRef("main"); err != nil {
		t.Fatalf("valid ref main: %v", err)
	}
	if _, err := ValidateGitRef("--evil"); !errors.Is(err, ErrBadGitRef) {
		t.Fatalf("expected ErrBadGitRef for --evil, got %v", err)
	}
}
