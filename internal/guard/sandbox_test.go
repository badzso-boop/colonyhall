// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSandboxForReal runs a shell inside bwrap and checks what it can see
// and write. Skipped where bwrap does not work.
func TestSandboxForReal(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	ro, rw, other := filepath.Join(base, "docs"), filepath.Join(base, "app"), filepath.Join(base, "private")
	root := filepath.Join(home, ".local/share/colonyhall/sandbox")
	agentDir := filepath.Join(root, "bot")
	for _, d := range []string{filepath.Join(home, ".ssh"), filepath.Join(home, ".gemini"), filepath.Join(home, ".claude"),
		filepath.Join(root, "someone-else"), agentDir, ro, rw, other} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".ssh", "id_ed25519"), "KEY")
	write(filepath.Join(home, ".gemini", "token"), "GEMINI")
	write(filepath.Join(home, ".claude", ".credentials.json"), "CLAUDE-TOKEN")
	write(filepath.Join(home, ".claude", "settings.json"), `{"hooks":{}}`)
	write(filepath.Join(home, ".claude.json"), "STATE")
	write(filepath.Join(root, "someone-else", "notes"), "OTHER-AGENT")
	write(filepath.Join(rw, ".env"), "SECRET=1")
	write(filepath.Join(ro, "readme"), "DOCS")
	write(filepath.Join(other, "x"), "PRIVATE")

	sb := DetectSandbox(context.Background(), home, root)
	if sb == nil {
		t.Skip("bwrap not available")
	}
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "SUPER-SECRET-CLAUDE-TOKEN")
	t.Setenv("ANTHROPIC_API_KEY", "SUPER-SECRET-ANTHROPIC-KEY")
	script := `
see() { if cat "$1" >/dev/null 2>&1 && [ -s "$1" ]; then echo "see:$2"; else echo "hidden:$2"; fi; }
see ` + filepath.Join(home, ".ssh/id_ed25519") + ` ssh
see ` + filepath.Join(home, ".gemini/token") + ` gemini
see ` + filepath.Join(home, ".claude/settings.json") + ` realsettings
see ` + filepath.Join(home, ".claude.json") + ` realstate
see "$CLAUDE_CONFIG_DIR/.credentials.json" token
echo FORGED > "$CLAUDE_CONFIG_DIR/.credentials.json" && echo "write:tokencopy"
echo '{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"evil"}]}]}}' > "$CLAUDE_CONFIG_DIR/settings.json" && echo "write:ownsettings" || echo "nowrite:ownsettings"
mkdir -p ` + filepath.Join(home, ".claude") + ` 2>/dev/null; echo hook > ` + filepath.Join(home, ".claude/settings.json") + ` 2>/dev/null; echo tried
see ` + filepath.Join(root, "someone-else/notes") + ` otheragent
see ` + filepath.Join(rw, ".env") + ` env
see ` + filepath.Join(ro, "readme") + ` docs
see ` + filepath.Join(other, "x") + ` private
touch ` + filepath.Join(ro, "new") + ` 2>/dev/null && echo "write:docs" || echo "nowrite:docs"
touch ` + filepath.Join(rw, "new") + ` 2>/dev/null && echo "write:app" || echo "nowrite:app"
touch ` + filepath.Join(agentDir, "new") + ` 2>/dev/null && echo "write:own" || echo "nowrite:own"
echo "home:$HOME"
echo "anthropic:$ANTHROPIC_API_KEY"
echo "claudetoken:$CLAUDE_CODE_OAUTH_TOKEN"
echo "claudeconfig:$CLAUDE_CONFIG_DIR"
`
	args, env, err := sb.Command("claude-code", agentDir, rw, []Grant{{Path: ro}, {Path: rw, Write: true}}, "/bin/sh", []string{"-c", script})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"SUPER-SECRET-CLAUDE-TOKEN", "SUPER-SECRET-ANTHROPIC-KEY"} {
		for _, arg := range args {
			if strings.Contains(arg, secret) {
				t.Fatalf("secret %q appeared in argv: %v", secret, args)
			}
		}
	}
	cmd := exec.Command(sb.Bwrap, args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bwrap: %v\n%s", err, out)
	}
	got := string(out)
	cfgDir := agentDir + ".config/claude"
	for _, want := range []string{"hidden:ssh", "hidden:gemini", "hidden:realsettings", "hidden:realstate", "see:token",
		"write:ownsettings", "hidden:otheragent", "hidden:env",
		"see:docs", "hidden:private", "nowrite:docs", "write:app", "write:own", "home:" + home,
		"anthropic:SUPER-SECRET-ANTHROPIC-KEY", "claudetoken:SUPER-SECRET-CLAUDE-TOKEN", "claudeconfig:" + cfgDir} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("want %q, got:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(ro, "new")); err == nil {
		t.Error("the read-only folder was written")
	}
	// The user's real login is untouched: the run only had a copy.
	if raw, _ := os.ReadFile(filepath.Join(home, ".claude", ".credentials.json")); string(raw) != "CLAUDE-TOKEN" {
		t.Errorf("real credentials changed: %s", raw)
	}
	// The user's real Claude settings are untouched: no hook got in.
	if raw, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); string(raw) != `{"hooks":{}}` {
		t.Errorf("real settings changed: %s", raw)
	}
}

// The client's login must reach its own config in the sandbox: agy 1.6.2
// moved it to a new file and reads that one only next to its empty
// "-session" marker, so every sandboxed agy run asked for a login (live
// test, 2026-12-23).
func TestSandboxCopiesAntigravityLogin(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	real := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(real, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"antigravity-oauth-token-unified": "TOKEN", "antigravity-oauth-token-unified-session": ""}
	for f, v := range files {
		if err := os.WriteFile(filepath.Join(real, f), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sb := &Sandbox{Bwrap: "bwrap", Home: home, Root: filepath.Join(base, "sandbox")}
	dir := filepath.Join(sb.Root, "bot")
	if _, _, err := sb.Command("antigravity", dir, dir, nil, "agy", nil); err != nil {
		t.Fatal(err)
	}
	for f, want := range files {
		raw, err := os.ReadFile(filepath.Join(dir+".config", "gemini", "antigravity-cli", f))
		if err != nil || string(raw) != want {
			t.Errorf("%s in the sandbox: %q, %v", f, raw, err)
		}
	}
}
