// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/xml"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestWindowsTaskXMLAndName(t *testing.T) {
	if got := WindowsTaskName("guard.yaml"); got != "Colonyhall Guard" {
		t.Errorf("default task name = %q, want Colonyhall Guard", got)
	}
	if got := WindowsTaskName(filepath.Join("cfg", "guard-work.yaml")); got != "Colonyhall Guard (guard-work)" {
		t.Errorf("named task name = %q, want Colonyhall Guard (guard-work)", got)
	}

	xmlOut, err := GenerateWindowsTaskXML(filepath.Join(t.TempDir(), "colony.exe"), filepath.Join(t.TempDir(), "guard & work.yaml"))
	if err != nil {
		t.Fatalf("GenerateWindowsTaskXML: %v", err)
	}
	// Must be well-formed XML with proper escaping of "&".
	var parsed any
	if err := xml.Unmarshal([]byte(xmlOut), &parsed); err != nil {
		t.Fatalf("invalid XML: %v\n%s", err, xmlOut)
	}
	for _, want := range []string{"<LogonTrigger>", "<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>", "<RestartOnFailure>", "guard &amp; work.yaml"} {
		if !strings.Contains(xmlOut, want) {
			t.Errorf("missing %q in XML:\n%s", want, xmlOut)
		}
	}
}

func TestExpandHomeBothSeparators(t *testing.T) {
	home := filepath.Join(t.TempDir(), "alice")
	if got := expandHome("~", home); got != home {
		t.Errorf("~: got %q, want %q", got, home)
	}
	want := filepath.Join(home, ".config", "colonyhall", "host.token")
	if got := expandHome("~/.config/colonyhall/host.token", home); got != want {
		t.Errorf("~/: got %q, want %q", got, want)
	}
	if got := expandHome(`~\.config\colonyhall\host.token`, home); got != want {
		t.Errorf(`~\: got %q, want %q`, got, want)
	}
}

func TestClaudeConfigDirPropagationAndDeny(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "projects")
	cfg := Config{
		Server:          "http://127.0.0.1:8080",
		HostTokenFile:   "~/.config/colonyhall/host.token",
		ClaudeConfigDir: `~\.claude-work`,
		Roots:           []string{root},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	wantDir := filepath.Join(home, ".claude-work")
	if cfg.ClaudeConfigDir != wantDir {
		t.Fatalf("ClaudeConfigDir = %q, want %q", cfg.ClaudeConfigDir, wantDir)
	}

	s := &Supervisor{Cfg: cfg}
	if !slices.Contains(s.denyFiles(), wantDir) {
		t.Fatalf("ClaudeConfigDir must be in denyFiles: %v", s.denyFiles())
	}

	var f fakeRunner
	f.stdout = `{"result":"ok","session_id":"s1"}`
	cc := &ClaudeCode{Run: f.run, ConfigDir: wantDir}
	if _, err := cc.Direct(context.Background(), DirectRequest{Prompt: "hi", Dir: root, SessionID: "s1"}); err != nil {
		t.Fatalf("Direct: %v", err)
	}
	if !slices.Contains(f.env, "CLAUDE_CONFIG_DIR="+wantDir) {
		t.Fatalf("CLAUDE_CONFIG_DIR not passed to ClaudeCode run: %v", f.env)
	}
}

func TestParseComposeVolumeSourceWindowsDrives(t *testing.T) {
	cases := []struct {
		in      string
		wantSrc string
		wantOK  bool
	}{
		{`C:\outside:/app`, `C:\outside`, true},
		{`G:/Projects/app:/work:ro`, `G:/Projects/app`, true},
		{`/etc/passwd:/app`, `/etc/passwd`, true},
		{`./data:/data`, `./data`, true},
		{`/app/node_modules`, ``, false},
		{`named_vol:/data`, `named_vol`, true},
	}
	for _, c := range cases {
		src, ok := parseComposeVolumeSource(c.in)
		if ok != c.wantOK || src != c.wantSrc {
			t.Errorf("parseComposeVolumeSource(%q) = (%q, %v), want (%q, %v)", c.in, src, ok, c.wantSrc, c.wantOK)
		}
	}
}

func TestWindowsCaseInsensitiveDenyAndWithin(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows case-insensitivity check")
	}
	if !within(`G:\Projects\app`, `g:\projects`) {
		t.Fatal("within must be case-insensitive on Windows")
	}
	if !within(`G:\Projects`, `G:\`) {
		t.Fatal("within must match children of a Windows drive root")
	}
	if within(`G:\Projects2`, `G:\Projects`) {
		t.Fatal("within must not match sibling folder prefix")
	}

	home := t.TempDir()
	sc := HostFsScope{Roots: []string{home}, Home: home}
	for _, secret := range []string{
		filepath.Join(home, ".SSH"),
		filepath.Join(home, ".SSH", "id_ed25519"),
		filepath.Join(home, ".Config", "Colonyhall"),
		filepath.Join(home, ".CONFIG", "COLONYHALL", "host.token"),
	} {
		if !sc.secretDir(secret) {
			t.Errorf("secretDir(%q) = false on Windows, want true", secret)
		}
	}
}
