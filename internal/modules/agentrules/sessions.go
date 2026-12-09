// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package agentrules

import (
	"context"
	"regexp"
	"strings"

	"colonyhall/internal/platform/ids"
)

// FocusOutputFormatRules is appended to rendered agent instructions when
// COLONY_FEATURE_FOCUS is enabled (docs/27 §19.8, §19.10).
const FocusOutputFormatRules = `## Sessions & Unified Output Format

- Name your session early with ` + "`session_name`" + ` (<verb>-<object>[-<context>], 3–8 lowercase words).
- Keep your structured state current with ` + "`session_state_set`" + ` (goal, status, progress, blocker, next); record non-routine choices and rationale with ` + "`session_log_add`" + `.
- When finishing a run (unless acknowledging with "Rendben, köszi" / "OK, thanks" or asking open design questions as architect), format your final chat reply as:

**Result:** One sentence: what is true now.
**Changes:**
1. ... (at most 5; link files and PRs, do not paste them)
**Open:** what is not done or uncertain (omit if nothing)
**Next:** what happens next and who does it (omit if nothing)
`

var verbTokenRe = regexp.MustCompile(`^[a-z0-9]+$`)

// ParseSessionVerbs extracts extra session verbs configured in shared agent rules
// via a line starting with "Session verbs:" (comma- or space-separated).
func ParseSessionVerbs(rulesText string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(rulesText, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if !strings.HasPrefix(lower, "session verbs:") {
			continue
		}
		rest := strings.TrimSpace(trimmed[len("session verbs:"):])
		for _, tok := range strings.FieldsFunc(rest, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == ';'
		}) {
			v := strings.ToLower(strings.Trim(tok, "`\"'"))
			if verbTokenRe.MatchString(v) && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}

// SessionVerbs returns extra session verbs defined in the workspace's latest agent rules.
func (s *Service) SessionVerbs(ctx context.Context, workspaceID ids.ID) ([]string, error) {
	r, err := s.GetLatest(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return ParseSessionVerbs(r.Text), nil
}
