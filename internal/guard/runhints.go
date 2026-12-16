// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// BackgroundWorkHint is added to the agent rules of a run that has the
// colony-terminal server. Live test (2026-12-16): an agent started its
// tests with its client's own background execution, said it was waiting
// for the result and ended its run; the guard never knew about that
// command, so nothing woke the agent and its work item hung. Only a
// colony-terminal terminal wakes the agent when it finishes.
const BackgroundWorkHint = `## Long commands and waiting

Run checks (tests, vet, lint, build) in the foreground, in this run, and read their result before you report. A command that takes longer than a few minutes goes only through term_start of the colony-terminal server: it outlives your run and wakes you when it finishes. Never use your client's own background execution for anything whose result you wait for: nobody wakes you when it ends. Never end a run saying you are waiting for a result; either wait in the foreground or start a terminal and stop.`

// WithBackgroundWorkHint appends the hint to the rules when the run has
// the colony-terminal server.
func WithBackgroundWorkHint(rules string, on bool) string {
	if !on {
		return rules
	}
	if strings.TrimSpace(rules) == "" {
		return BackgroundWorkHint
	}
	return strings.TrimRight(rules, "\n") + "\n\n" + BackgroundWorkHint
}

// rulesHash identifies the rules text sent to an agy conversation, so a
// changed built-in hint is sent again even when the server's rules
// version stayed the same.
func rulesHash(rules string) string {
	sum := sha256.Sum256([]byte(rules))
	return hex.EncodeToString(sum[:8])
}
