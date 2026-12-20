// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGenerateUnit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("systemd unit paths are Unix-only")
	}
	t.Run("standard paths without spaces", func(t *testing.T) {
		unit, err := GenerateUnit("/usr/local/bin/colony", "/home/me/colonyhall/guard.yaml")
		if err != nil {
			t.Fatalf("GenerateUnit failed: %v", err)
		}
		if !strings.Contains(unit, "WorkingDirectory=/home/me/colonyhall\n") {
			t.Errorf("expected unquoted WorkingDirectory=/home/me/colonyhall, got:\n%s", unit)
		}
		if !strings.Contains(unit, "ExecStart=/usr/local/bin/colony guard -config /home/me/colonyhall/guard.yaml\n") {
			t.Errorf("expected unquoted ExecStart, got:\n%s", unit)
		}
		if !strings.Contains(unit, "Restart=on-failure\nRestartSec=10\n") {
			t.Errorf("expected Restart settings, got:\n%s", unit)
		}
		if !strings.Contains(unit, "WantedBy=default.target\n") {
			t.Errorf("expected WantedBy=default.target, got:\n%s", unit)
		}
	})

	t.Run("paths with spaces quoted correctly", func(t *testing.T) {
		unit, err := GenerateUnit("/opt/my tools/colony", "/srv/My Projects/colony/guard.yaml")
		if err != nil {
			t.Fatalf("GenerateUnit failed: %v", err)
		}
		if !strings.Contains(unit, `WorkingDirectory="/srv/My Projects/colony"`+"\n") {
			t.Errorf("expected quoted WorkingDirectory, got:\n%s", unit)
		}
		if !strings.Contains(unit, `ExecStart="/opt/my tools/colony" guard -config "/srv/My Projects/colony/guard.yaml"`+"\n") {
			t.Errorf("expected quoted ExecStart, got:\n%s", unit)
		}
	})

	t.Run("paths with inner quotes escaped", func(t *testing.T) {
		unit, err := GenerateUnit(`/opt/my"tools/colony`, `/home/me/my"dir/guard.yaml`)
		if err != nil {
			t.Fatalf("GenerateUnit failed: %v", err)
		}
		if !strings.Contains(unit, `WorkingDirectory="/home/me/my\"dir"`+"\n") {
			t.Errorf("expected escaped quotes in WorkingDirectory, got:\n%s", unit)
		}
		if !strings.Contains(unit, `ExecStart="/opt/my\"tools/colony" guard -config "/home/me/my\"dir/guard.yaml"`+"\n") {
			t.Errorf("expected escaped quotes in ExecStart, got:\n%s", unit)
		}
	})

	t.Run("empty paths error", func(t *testing.T) {
		if _, err := GenerateUnit("", "/path/guard.yaml"); err == nil {
			t.Error("expected error for empty binPath")
		}
		if _, err := GenerateUnit("/bin/colony", ""); err == nil {
			t.Error("expected error for empty configPath")
		}
	})
}

func TestInstallPrint(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "guard.yaml")
	cfgContent := `server: http://localhost:8080
host_token_file: ~/.config/colonyhall/host.token
roots:
  - /tmp
`
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	err := Install(cfgPath, true, false, &buf)
	if err != nil {
		t.Fatalf("Install with printOnly failed: %v", err)
	}
	out := buf.String()
	if runtime.GOOS == "windows" {
		if !strings.Contains(out, "<Task") || !strings.Contains(out, "<Description>Colonyhall Guard</Description>") {
			t.Errorf("unexpected Windows task XML output:\n%s", out)
		}
	} else {
		if !strings.Contains(out, "[Unit]") || !strings.Contains(out, "Description=Colonyhall Guard") {
			t.Errorf("unexpected output:\n%s", out)
		}
	}
	if !strings.Contains(out, cfgPath) {
		t.Errorf("expected config path %s in output:\n%s", cfgPath, out)
	}
}

func TestInstallInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "invalid.yaml")
	if err := os.WriteFile(cfgPath, []byte("server: \"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	err := Install(cfgPath, true, false, &buf)
	if err == nil {
		t.Fatal("expected error for invalid config")
	}
}

func TestInstallFileAndForce(t *testing.T) {
	dir := t.TempDir()
	// Override HOME and USERPROFILE so DefaultUnitPath / DefaultWindowsTaskXMLPath uses our temp dir
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	cfgPath := filepath.Join(dir, "guard.yaml")
	cfgContent := `server: http://localhost:8080
host_token_file: ~/.config/colonyhall/host.token
roots:
  - /tmp
`
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}

	var unitPath string
	var err error
	if runtime.GOOS == "windows" {
		unitPath, err = DefaultWindowsTaskXMLPath(cfgPath)
	} else {
		unitPath, err = DefaultUnitPath()
	}
	if err != nil {
		t.Fatal(err)
	}

	// 1. First install: writes unit/task file.
	var buf bytes.Buffer
	if err := Install(cfgPath, false, false, &buf); err != nil {
		t.Fatalf("initial Install failed: %v", err)
	}
	content, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("service file was not created: %v", err)
	}
	if runtime.GOOS == "windows" {
		if !strings.Contains(string(content), "<Description>Colonyhall Guard</Description>") {
			t.Errorf("unexpected Windows task XML:\n%s", string(content))
		}
		if !strings.Contains(buf.String(), "schtasks /Create") {
			t.Errorf("missing schtasks instructions in output:\n%s", buf.String())
		}
	} else {
		if !strings.Contains(string(content), "Description=Colonyhall Guard") {
			t.Errorf("unexpected unit file content:\n%s", string(content))
		}
		if !strings.Contains(buf.String(), "systemctl --user daemon-reload && systemctl --user enable --now colony-guard") {
			t.Errorf("missing instructions in output:\n%s", buf.String())
		}
		if !strings.Contains(buf.String(), "loginctl enable-linger $USER") {
			t.Errorf("missing linger instruction in output:\n%s", buf.String())
		}
	}

	// 2. Second install without force: must error out.
	buf.Reset()
	if err := Install(cfgPath, false, false, &buf); err == nil {
		t.Fatal("expected error when unit file already exists without -force")
	}

	// 3. Third install with force: must succeed and overwrite.
	buf.Reset()
	if err := Install(cfgPath, false, true, &buf); err != nil {
		t.Fatalf("Install with force failed: %v", err)
	}
}

// TestUnitEscapesSystemdSpecifiers: % and $ in a path would otherwise be
// expanded by systemd and point the service somewhere else.
func TestUnitEscapesSystemdSpecifiers(t *testing.T) {
	unit, err := GenerateUnit("/opt/my%happ/colony", "/home/u/$HOME/guard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unit, "my%%happ") || !strings.Contains(unit, "$$HOME") {
		t.Fatalf("not escaped:\n%s", unit)
	}
}

// TestUnitCarriesPath: a systemd user service starts with a minimal PATH
// without ~/.local/bin, where claude and agy live; the unit must carry the
// installing shell's PATH or the guard cannot start the CLIs.
func TestUnitCarriesPath(t *testing.T) {
	unit, err := GenerateUnit("/usr/local/bin/colony", "/home/u/guard.yaml", "/home/u/.local/bin:/usr/bin")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unit, "Environment=PATH=/home/u/.local/bin:/usr/bin\n") {
		t.Fatalf("no PATH in the unit:\n%s", unit)
	}
	unit, _ = GenerateUnit("/usr/local/bin/colony", "/home/u/guard.yaml", "/opt/my dir/bin:/usr/$X/bin")
	if !strings.Contains(unit, `Environment="PATH=/opt/my dir/bin:/usr/$$X/bin"`+"\n") {
		t.Fatalf("PATH not quoted/escaped:\n%s", unit)
	}
	if unit, _ = GenerateUnit("/usr/local/bin/colony", "/home/u/guard.yaml"); strings.Contains(unit, "Environment=") {
		t.Fatalf("Environment without a PATH:\n%s", unit)
	}
}
