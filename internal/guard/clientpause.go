// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"errors"
	"time"
)

func (a *Agent) isClaudeClient() bool {
	return a.Cfg.Client == "claude-code"
}

func (a *Agent) isAgyClient() bool {
	return a.Cfg.Client == "antigravity"
}

// agyModels are the models this agent's runs use: the work model in direct
// mode, the decision and the work model otherwise.
func (a *Agent) agyModels() []string {
	if a.Mode == "direct" || (a.Mode == "" && a.Cfg.Mode == "direct") {
		return []string{a.Cfg.WorkModel}
	}
	return []string{a.Cfg.Model, a.Cfg.WorkModel}
}

// agyKey is the limiter key of model for this agent: the model, and the
// agent too when its pauses are its own.
func (a *Agent) agyKey(model string) string {
	if a.AgyScope == "" {
		return AgyModelKey(model)
	}
	return AgyModelKey(model) + " " + a.AgyScope
}

// agyPausedUntil is the earliest end of a pause on one of the agent's
// models, or zero.
func (a *Agent) agyPausedUntil() time.Time {
	if !a.isAgyClient() || a.AgyLimiter == nil {
		return time.Time{}
	}
	var until time.Time
	for _, m := range a.agyModels() {
		if p, ok := a.AgyLimiter.Paused(a.agyKey(m)); ok && (until.IsZero() || p.Until.Before(until)) {
			until = p.Until
		}
	}
	return until
}

// agyPaused keeps the items pending (no run, no ack, no attempt) while a
// model the agent needs is paused, with one silent note per thread.
func (a *Agent) agyPaused(ctx context.Context, items []Item) bool {
	if !a.isAgyClient() || a.AgyLimiter == nil {
		return false
	}
	for _, m := range a.agyModels() {
		if p, ok := a.AgyLimiter.Paused(a.agyKey(m)); ok {
			a.postAgyNotes(ctx, items, a.agyKey(m), p)
			return true
		}
	}
	return false
}

// agyReason fills an empty agy error reason from agy's own log.
func (a *Agent) agyReason(err error, started time.Time) error {
	var re *AgyRunError
	if a.isAgyClient() && errors.As(err, &re) && re.Reason == "" {
		re.Reason = agyLogReason(a.AgyConfigDir, started)
	}
	return err
}

// agyQuotaHit pauses model when a failed run's error is a quota error. The
// items stay pending and their attempts do not count.
func (a *Agent) agyQuotaHit(ctx context.Context, err error, model string, items []Item) bool {
	if !a.isAgyClient() || a.AgyLimiter == nil || err == nil {
		return false
	}
	q, ok := asAgyQuota(err, a.now())
	if !ok {
		return false
	}
	p := a.AgyLimiter.Pause(a.agyKey(model), q)
	a.postAgyNotes(ctx, items, a.agyKey(model), p)
	return true
}

func (a *Agent) postAgyNotes(ctx context.Context, items []Item, model string, p AgyPause) {
	if a.Client == nil {
		return
	}
	window := "agy_quota"
	if !p.ResetKnown {
		window = "agy_quota_retry"
	}
	a.postNotes(ctx, items, func(ch, th string) error {
		return a.Client.PostAgyQuotaNote(ctx, ch, th, window, AgyModelKey(model), p.Until)
	})
}

func (a *Agent) postRateLimitNotes(ctx context.Context, items []Item) {
	if a.ClaudeLimiter == nil || a.Client == nil {
		return
	}
	info := a.ClaudeLimiter.PauseInfo()
	a.postNotes(ctx, items, func(ch, th string) error {
		return a.Client.PostRateLimitNote(ctx, ch, th, info.Window, info.Utilization, info.ResetsAt)
	})
}

// postBusyNotes tells each waiting thread once that the machine is busy.
func (a *Agent) postBusyNotes(ctx context.Context, items []Item) {
	if a.Client == nil {
		return
	}
	if a.notedBusyThreads == nil {
		a.notedBusyThreads = make(map[string]bool)
	}
	a.postNotesOnce(ctx, items, a.notedBusyThreads, func(ch, th string) error {
		return a.Client.PostBusyNote(ctx, ch, th, a.now())
	})
}

// postNotes posts one silent pause note per thread of the items.
func (a *Agent) postNotes(ctx context.Context, items []Item, post func(channelID, threadRootID string) error) {
	if a.notedRateLimitThreads == nil {
		a.notedRateLimitThreads = make(map[string]bool)
	}
	a.postNotesOnce(ctx, items, a.notedRateLimitThreads, post)
}

// postNotesOnce posts a silent note into each thread of the items that is
// not in noted yet, and records it there.
func (a *Agent) postNotesOnce(ctx context.Context, items []Item, noted map[string]bool, post func(channelID, threadRootID string) error) {

	for _, it := range items {
		targetChannelID := it.ChannelID
		targetThreadID := it.ThreadRootID
		if r := it.Route(); r != nil {
			targetChannelID = r.ChannelID
			targetThreadID = r.ThreadRootID
		} else if targetThreadID == "" && !it.DM {
			targetThreadID = it.ItemID
			if targetThreadID == "" {
				targetThreadID = it.ID
			}
		}
		key := targetChannelID + "/" + targetThreadID
		if noted[key] {
			continue
		}
		if err := post(targetChannelID, targetThreadID); err != nil {
			a.Log.Warn("guard: post silent note failed", "channel_id", targetChannelID, "thread_root_id", targetThreadID, "err", err)
		} else {
			noted[key] = true
		}
	}
}
