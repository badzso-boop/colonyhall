// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// GenerateUnit returns the systemd user service unit definition for colony guard.
// path, when given, becomes the service's PATH: systemd user services start
// with a minimal one (no ~/.local/bin), where the claude and agy CLIs are
// usually installed, so the guard would not find them.
func GenerateUnit(binPath, configPath string, path ...string) (string, error) {
	if binPath == "" {
		return "", fmt.Errorf("colony binary path is required")
	}
	if configPath == "" {
		return "", fmt.Errorf("guard config path is required")
	}
	absBin, err := filepath.Abs(binPath)
	if err != nil {
		return "", fmt.Errorf("resolving colony binary path: %w", err)
	}
	absConfig, err := filepath.Abs(configPath)
	if err != nil {
		return "", fmt.Errorf("resolving config path: %w", err)
	}
	workDir := filepath.Dir(absConfig)
	env := ""
	if len(path) > 0 && strings.TrimSpace(path[0]) != "" {
		env = "Environment=" + systemdQuote("PATH="+path[0]) + "\n"
	}

	unit := fmt.Sprintf(`[Unit]
Description=Colonyhall Guard
After=network.target

[Service]
Type=simple
WorkingDirectory=%s
%sExecStart=%s guard -config %s
Restart=on-failure
RestartSec=10

[Install]
WantedBy=default.target
`, systemdQuote(workDir), env, systemdQuote(absBin), systemdQuote(absConfig))

	return unit, nil
}

// systemdQuote quotes a path with double quotes if it contains spaces, tabs,
// newlines, or quotes, escaping inner backslashes and double quotes.
func systemdQuote(s string) string {
	// systemd expands %-specifiers and $VARIABLES in these lines; a path
	// containing them must be escaped or it changes meaning.
	s = strings.ReplaceAll(s, "%", "%%")
	s = strings.ReplaceAll(s, "$", "$$")
	if strings.ContainsAny(s, " \t\r\n\"") {
		escaped := strings.ReplaceAll(s, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		return `"` + escaped + `"`
	}
	return s
}

// DefaultUnitPath returns ~/.config/systemd/user/colony-guard.service.
func DefaultUnitPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "systemd", "user", "colony-guard.service"), nil
}

// WindowsTaskName returns the Windows Task Scheduler task name for configPath:
// "Colonyhall Guard" for guard.yaml, or "Colonyhall Guard (<stem>)" for a named
// config (e.g. guard-work.yaml -> "Colonyhall Guard (guard-work)"), allowing
// multiple guards on one Windows machine without colliding.
func WindowsTaskName(configPath string) string {
	base := filepath.Base(configPath)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" || strings.EqualFold(stem, "guard") {
		return "Colonyhall Guard"
	}
	return "Colonyhall Guard (" + stem + ")"
}

// DefaultWindowsTaskXMLPath returns ~/.config/colonyhall/<stem>-task.xml.
func DefaultWindowsTaskXMLPath(configPath string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	base := filepath.Base(configPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		stem = "guard"
	}
	return filepath.Join(home, ".config", "colonyhall", stem+"-task.xml"), nil
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// GenerateWindowsTaskXML returns a Windows Task Scheduler XML definition that
// launches `colony guard -config <configPath>` at user logon and restarts it on
// failure without an execution time limit.
func GenerateWindowsTaskXML(binPath, configPath string) (string, error) {
	if binPath == "" {
		return "", fmt.Errorf("colony binary path is required")
	}
	if configPath == "" {
		return "", fmt.Errorf("guard config path is required")
	}
	absBin, err := filepath.Abs(binPath)
	if err != nil {
		return "", fmt.Errorf("resolving colony binary path: %w", err)
	}
	absConfig, err := filepath.Abs(configPath)
	if err != nil {
		return "", fmt.Errorf("resolving config path: %w", err)
	}
	workDir := filepath.Dir(absConfig)
	args := fmt.Sprintf(`guard -config "%s"`, strings.ReplaceAll(absConfig, `"`, `\"`))

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Colonyhall Guard</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
    <Enabled>true</Enabled>
    <Hidden>true</Hidden>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <Arguments>%s</Arguments>
      <WorkingDirectory>%s</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`, xmlEscape(absBin), xmlEscape(args), xmlEscape(workDir)), nil
}

// Install validates the config, generates a service definition (systemd user
// unit on Linux/Unix, Task Scheduler XML on Windows), and either prints it to
// out or writes it to the default location.
func Install(configPath string, printOnly, force bool, out io.Writer) error {
	if _, err := LoadConfig(configPath); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	binPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolving colony binary: %w", err)
	}
	if runtime.GOOS == "windows" {
		return installWindows(binPath, configPath, printOnly, force, out)
	}
	// The installing shell's PATH, so the service finds the same CLIs.
	unit, err := GenerateUnit(binPath, configPath, os.Getenv("PATH"))
	if err != nil {
		return err
	}
	if printOnly {
		if out == nil {
			out = os.Stdout
		}
		_, err := fmt.Fprint(out, unit)
		return err
	}

	unitPath, err := DefaultUnitPath()
	if err != nil {
		return fmt.Errorf("resolving unit path: %w", err)
	}
	if _, err := os.Stat(unitPath); err == nil && !force {
		return fmt.Errorf("unit file already exists at %s (use -force to overwrite)", unitPath)
	}
	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		return fmt.Errorf("creating systemd user directory: %w", err)
	}
	if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
		return fmt.Errorf("writing unit file: %w", err)
	}

	if out == nil {
		out = os.Stdout
	}
	msg := fmt.Sprintf("Systemd user unit written to %s\n\nEnable and start it with:\n  systemctl --user daemon-reload && systemctl --user enable --now colony-guard\n\nTo keep it running without a login:\n  loginctl enable-linger $USER\n", unitPath)
	_, _ = io.WriteString(out, msg)
	return nil
}

func installWindows(binPath, configPath string, printOnly, force bool, out io.Writer) error {
	taskXML, err := GenerateWindowsTaskXML(binPath, configPath)
	if err != nil {
		return err
	}
	if out == nil {
		out = os.Stdout
	}
	if printOnly {
		_, err := fmt.Fprint(out, taskXML)
		return err
	}
	xmlPath, err := DefaultWindowsTaskXMLPath(configPath)
	if err != nil {
		return fmt.Errorf("resolving task XML path: %w", err)
	}
	if _, err := os.Stat(xmlPath); err == nil && !force {
		return fmt.Errorf("task definition already exists at %s (use -force to overwrite)", xmlPath)
	}
	if err := os.MkdirAll(filepath.Dir(xmlPath), 0o700); err != nil {
		return fmt.Errorf("creating task directory: %w", err)
	}
	if err := os.WriteFile(xmlPath, []byte(taskXML), 0o600); err != nil {
		return fmt.Errorf("writing task XML: %w", err)
	}
	taskName := WindowsTaskName(configPath)
	msg := fmt.Sprintf("Windows Task Scheduler definition written to %s\n\nRegister and start it with:\n  schtasks /Create /TN %q /XML %q /F\n  schtasks /Run /TN %q\n", xmlPath, taskName, xmlPath, taskName)
	_, _ = io.WriteString(out, msg)
	return nil
}
