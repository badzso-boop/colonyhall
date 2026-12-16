// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (a *Agent) logRun(phase, model string, items int, res RunResult, err error) {
	if a.Log == nil {
		return
	}
	attrs := []any{"agent", a.logName(), "phase", phase, "client", a.Cfg.Client, "model", model, "items", items,
		"tokens", res.Usage.Total(), "in", res.Usage.Input, "out", res.Usage.Output,
		"cache_read", res.Usage.CacheRead, "cache_write", res.Usage.CacheWrite, "ms", res.Duration.Milliseconds()}
	if phase == "decide" && err == nil {
		attrs = append(attrs, "actions", summarize(res.Decision))
	}
	if err != nil {
		a.Log.Warn("guard: run failed", append(attrs, "err", err)...)
		return
	}
	if res.ClientWarning != "" {
		a.Log.Warn("guard: run answered with a client warning", append(attrs, "warning", res.ClientWarning)...)
		return
	}
	a.Log.Info("guard: run", attrs...)
}

func (a *Agent) reportRun(ctx context.Context, phase, model, sessionID, channelID, threadRootID string, items int, res RunResult, status, errorID string, steps []Step, replyMessageID string, webReads ...[]string) string {
	rctx := ctx
	if rctx.Err() != nil {
		rctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(rctx, 5*time.Second)
	defer cancel()

	dur := int(res.Duration.Milliseconds())
	if dur < 0 {
		dur = 0
	}
	var urls []string
	if len(webReads) > 0 {
		urls = webReads[0]
	}
	if res.RateLimit != nil && a.isClaudeClient() && a.ClaudeLimiter != nil {
		a.ClaudeLimiter.Update(*res.RateLimit)
	}
	deltaPtr := a.finishWeeklyRun(model, res.RateLimit)
	hasSess, startCtxTok := a.finishSessionTelemetry()
	id, err := a.Client.ReportRun(rctx, ReportRunInput{
		Phase:               phase,
		Client:              a.Cfg.Client,
		Model:               model,
		SessionID:           sessionID,
		ChannelID:           channelID,
		ThreadRootID:        threadRootID,
		Items:               items,
		InputTokens:         int64(res.Usage.Input),
		OutputTokens:        int64(res.Usage.Output),
		CacheReadTokens:     int64(res.Usage.CacheRead),
		CacheWriteTokens:    int64(res.Usage.CacheWrite),
		ContextTokens:       int64(a.contextTokens(res)),
		InstructionsVersion: a.runInstructionsVersion(phase),
		DurationMS:          dur,
		Status:              status,
		ErrorID:             errorID,
		WebReads:            urls,
		Steps:               steps,
		ReplyMessageID:      replyMessageID,
		AccountKey:          a.BudgetAccountKey,
		WeeklyDeltaPct:      deltaPtr,
		HasSessionBlock:     hasSess,
		StartContextTokens:  startCtxTok,
		TerminalsRunning:    a.terminalRunningIn(channelID, threadRootID),
	})
	if err != nil && a.Log != nil {
		a.Log.Warn("guard: could not report run", "phase", phase, "err", err)
	}
	return id
}

func (a *Agent) weeklySnapshot(model string) (float64, time.Time, bool) {
	if a.isClaudeClient() && a.ClaudeLimiter != nil {
		return a.ClaudeLimiter.WeeklySnapshot()
	}
	if a.Cfg.Client == "antigravity" && a.AgyWeeklySnapshot != nil {
		return a.AgyWeeklySnapshot(model)
	}
	return 0, time.Time{}, false
}

func (a *Agent) beginWeeklyRun(model string) {
	pct, resets, ok := a.weeklySnapshot(model)
	a.workMu.Lock()
	a.runWeeklyBefore.pct = pct
	a.runWeeklyBefore.resets = resets
	a.runWeeklyBefore.ok = ok
	a.workMu.Unlock()
}

func (a *Agent) beginSessionTelemetry(hasSession bool, startContextTokens int64) {
	a.workMu.Lock()
	a.runStartHasSession = hasSession
	a.runStartContextTokens = max(startContextTokens, 0)
	a.workMu.Unlock()
}

func (a *Agent) finishSessionTelemetry() (bool, int64) {
	a.workMu.Lock()
	hasSess := a.runStartHasSession
	startTok := a.runStartContextTokens
	a.runStartHasSession = false
	a.runStartContextTokens = 0
	a.workMu.Unlock()
	return hasSess, startTok
}

func (a *Agent) finishWeeklyRun(model string, rl *RateLimit) *float64 {
	a.workMu.Lock()
	before := a.runWeeklyBefore
	a.runWeeklyBefore.ok = false
	a.workMu.Unlock()
	if !before.ok {
		return nil
	}
	afterPct, afterResets, ok := a.weeklySnapshot(model)
	if !ok && rl != nil && rl.SevenDay != nil {
		afterPct = min(max(rl.SevenDay.Utilization*100, 0), 100)
		afterResets = rl.SevenDay.ResetsAt
		ok = true
	}
	if !ok {
		return nil
	}
	// If the 7-day window rolled over during this run, avoid false negative/huge jumps.
	if !before.resets.IsZero() && !afterResets.IsZero() && afterResets.Sub(before.resets) > time.Hour {
		d := afterPct
		return &d
	}
	d := max(0.0, afterPct-before.pct)
	return &d
}

// contextTokens is the session's context size after a run: what the client
// measured, or for clients that report per-call usage, the input side of
// that usage. Antigravity without a measurement reports 0 (unknown), since
// its usage sums every call of the run.
func (a *Agent) contextTokens(res RunResult) int {
	if res.ContextTokens > 0 {
		return res.ContextTokens
	}
	if a.Cfg.Client == "antigravity" {
		return 0
	}
	return res.Usage.Input + res.Usage.CacheRead + res.Usage.CacheWrite
}

func summarize(d Decision) string {
	counts := map[string]int{}
	for _, a := range d.Actions {
		counts[a.Kind]++
	}
	var parts []string
	for _, k := range []string{ActReply, ActReact, ActWork, ActNone} {
		if counts[k] > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", k, counts[k]))
		}
	}
	return strings.Join(parts, " ")
}

// terminalRunningIn reports whether the agent has a colony-terminal
// terminal still running in the conversation (the thread, or the channel
// itself outside a thread): its end wakes the agent there.
func (a *Agent) terminalRunningIn(channelID, threadRootID string) bool {
	if a.Terminals == nil {
		return false
	}
	list, err := a.Terminals.List(a.Cfg.Name)
	if err != nil {
		return false
	}
	for _, m := range list {
		if m.IsRunning() && m.ThreadRootID == threadRootID && (threadRootID != "" || m.ChannelID == channelID) {
			return true
		}
	}
	return false
}
