// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// ReaskSessionPrompt is the one-shot fixed prompt sent if a run completes without calling session_state_set (§19.7).
const ReaskSessionPrompt = "Update the session state with session_state_set before you finish."

// SupportsMCP reports whether the configured client has MCP tools available to call session_state_set.
func SupportsMCP(client string) bool {
	switch client {
	case "claude-code", "antigravity":
		return true
	default:
		return false
	}
}

// WriteReadOnlySessionMirror writes .colony/session.md as a read-only mirror for non-MCP clients (§19.7),
// excluding .colony/ in .git/info/exclude when inside a git repository. It is never read back.
func WriteReadOnlySessionMirror(rootDir, content string) error {
	if rootDir == "" || content == "" {
		return nil
	}
	dir := filepath.Join(rootDir, ".colony")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	path := filepath.Join(dir, "session.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return err
	}
	gitInfoDir := filepath.Join(rootDir, ".git", "info")
	if st, err := os.Stat(gitInfoDir); err == nil && st.IsDir() {
		excludePath := filepath.Join(gitInfoDir, "exclude")
		existing, _ := os.ReadFile(excludePath)
		if !strings.Contains(string(existing), ".colony/") {
			prefix := ""
			if len(existing) > 0 && !strings.HasSuffix(string(existing), "\n") {
				prefix = "\n"
			}
			f, err := os.OpenFile(excludePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if err == nil {
				_, _ = f.WriteString(prefix + ".colony/\n")
				_ = f.Close()
			}
		}
	}
	return nil
}

func (a *Agent) focusEnabled(ctx context.Context) bool {
	if a.Client == nil {
		return false
	}
	return a.Client.FocusEnabled(ctx)
}

func (a *Agent) ensureSessionStale(ctx context.Context, threadRoot string) {
	if a.Client == nil || threadRoot == "" {
		return
	}
	sess, err := a.Client.EnsureSession(ctx, threadRoot, "")
	if err != nil || sess.ID == "" {
		return
	}
	_ = a.Client.MarkSessionStale(ctx, sess.ID)
}

func (a *Agent) recordSessionFailed(ctx context.Context, threadRoot, sessionID, errorID string) {
	if a.Client == nil || threadRoot == "" {
		return
	}
	if sessionID == "" {
		sess, err := a.Client.EnsureSession(ctx, threadRoot, "")
		if err != nil || sess.ID == "" {
			return
		}
		sessionID = sess.ID
	}
	_ = a.Client.RecordSessionRunFailed(ctx, sessionID, errorID)
}

func (a *Agent) sessionUpdatedInRun(ctx context.Context, threadRoot, preSessionID string, preVersion int) bool {
	if a.Client == nil || threadRoot == "" {
		return false
	}
	postCtx, err := a.Client.SessionContext(ctx, threadRoot, "")
	if err != nil || postCtx.Session.ID == "" {
		return false
	}
	if preSessionID == "" {
		// If the agent created a session during its first run, naming alone is v1;
		// session_state_set advances to >= v2.
		return postCtx.Session.CurrentVersion >= 2
	}
	return postCtx.Session.CurrentVersion > preVersion
}
