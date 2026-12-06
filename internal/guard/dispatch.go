// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a *Agent) handleCompact(ctx context.Context, it Item) error {
	task, err := a.Client.CompactionTask(ctx, it.ItemID)
	if err != nil {
		_ = a.Client.Ack(ctx, []string{it.ID})
		return fmt.Errorf("fetch compaction task %s: %w", it.ItemID, err)
	}

	prompt := ScribePrompt(task)
	req := SummarizeRequest{
		Prompt: prompt,
		Model:  a.Cfg.Model,
		Dir:    a.Cfg.Dir,
		Wrap:   a.DecideWrap,
	}

	res, err := a.Adapter.Summarize(ctx, req)
	if err != nil {
		_ = a.Client.ReportCompactionResult(ctx, task.ID, "", "adapter_error")
		_ = a.Client.Ack(ctx, []string{it.ID})
		return fmt.Errorf("summarize %s: %w", task.ID, err)
	}

	trimmed := strings.TrimSpace(res.Text)
	if trimmed == "" {
		_ = a.Client.ReportCompactionResult(ctx, task.ID, "", "empty_summary")
		_ = a.Client.Ack(ctx, []string{it.ID})
		return nil
	}

	if err := a.Client.ReportCompactionResult(ctx, task.ID, trimmed, ""); err != nil {
		_ = a.Client.Ack(ctx, []string{it.ID})
		return fmt.Errorf("report compaction result %s: %w", task.ID, err)
	}

	_ = a.Client.Ack(ctx, []string{it.ID})
	return nil
}

func (a *Agent) handle(ctx context.Context, items []Item) error {
	runCtx, stop := a.watchHalt(ctx)
	defer stop()

	if a.isClaudeClient() && a.ClaudeLimiter != nil && a.ClaudeLimiter.IsPaused(a.now()) {
		a.postRateLimitNotes(ctx, items)
		return nil
	}
	if a.agyPaused(ctx, items) {
		return nil
	}

	if len(items) > 0 {
		ok, err := a.checkBudget(runCtx, items[0])
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
	}

	decideStops := make(map[string]func())
	for _, it := range items {
		ch, th := a.activityTarget(it)
		k := ch + ":" + th
		if _, ok := decideStops[k]; !ok {
			decideStops[k] = a.startActivity(ch, th)
		}
	}
	defer func() {
		for _, s := range decideStops {
			s()
		}
	}()

	pitems := make([]PromptItem, 0, len(items))
	for _, it := range items {
		pitems = append(pitems, PromptItem{Item: it, Context: a.threadContext(runCtx, it)})
	}
	a.workMu.Lock()
	a.leftChannels = map[string]bool{}
	a.workMu.Unlock()
	defer func() {
		a.workMu.Lock()
		a.leftChannels = nil
		a.workMu.Unlock()
	}()
	dctx, cancel := context.WithTimeout(runCtx, a.Cfg.DecideTimeout)
	started := time.Now()
	res, err := a.Adapter.Decide(dctx, DecideRequest{Handle: a.getMe().Handle, Items: pitems, Model: a.Cfg.Model, Dir: a.Cfg.Dir, Wrap: a.DecideWrap})
	cancel()
	err = a.agyReason(err, started)
	a.logRun("decide", a.Cfg.Model, len(items), res, err)
	decideStatus := "ok"
	if err != nil {
		if runCtx.Err() != nil && ctx.Err() == nil {
			decideStatus = "halted"
		} else {
			decideStatus = "error"
		}
	}
	a.reportRun(ctx, "decide", a.Cfg.Model, "", "", "", len(items), res, decideStatus, "", nil, "")
	if a.isClaudeClient() && a.ClaudeLimiter != nil && res.RateLimit != nil {
		a.ClaudeLimiter.Update(*res.RateLimit)
	}
	if err != nil {
		if a.isClaudeClient() && a.ClaudeLimiter != nil && isClaudeLimitMessage(err.Error()) {
			a.ClaudeLimiter.RecordLimitFailure(err.Error(), a.now())
			a.postRateLimitNotes(ctx, items)
			return nil
		}
		if a.agyQuotaHit(ctx, err, a.Cfg.Model, items) {
			return nil
		}
		if runCtx.Err() != nil && ctx.Err() == nil {
			a.Log.Warn("guard: run stopped, agent halted", "agent", a.logName())
			return nil
		}
		return a.giveUpAfterRetries(ctx, items, err)
	}
	for _, it := range items {
		delete(a.attempts, it.ID)
	}

	byRef := map[string]Action{}
	for _, act := range res.Decision.Actions {
		byRef[act.Ref] = act
	}
	var acked []string
	for i := range items {
		ref := strconv.Itoa(i + 1) // refs follow item order (BuildPrompt)
		it, ok := res.Refs[ref]
		if !ok {
			it = pitems[i]
		}
		act, ok := byRef[ref]
		if !ok {
			act = Action{Kind: ActNone}
		}
		a.workMu.Lock()
		left := a.leftChannels[it.ChannelID]
		a.workMu.Unlock()
		if left {
			a.Log.Info("guard: skipping item, the channel is no longer the agent's", "agent", a.logName(), "channel_id", it.ChannelID)
			act = Action{Kind: ActNone}
		}
		if err := a.apply(runCtx, it, act); err != nil {
			_ = a.Client.Ack(ctx, acked)
			if errors.Is(err, errHalted) || runCtx.Err() != nil {
				a.Log.Warn("guard: stopped mid-run, agent halted", "agent", a.logName())
				return nil
			}
			if errors.Is(err, errBudgetExceeded) {
				return nil
			}
			return err
		}
		acked = append(acked, it.ID)
	}

	for k, s := range decideStops {
		delete(decideStops, k)
		s()
	}

	return a.Client.Ack(ctx, acked)
}

// giveUpAfterRetries keeps failed items for a retry, but acknowledges them
// after maxAttempts so a broken client cannot loop on them.
func (a *Agent) giveUpAfterRetries(ctx context.Context, items []Item, cause error) error {
	if a.isClaudeClient() && a.ClaudeLimiter != nil && isClaudeLimitMessage(cause.Error()) {
		a.ClaudeLimiter.RecordLimitFailure(cause.Error(), a.now())
		a.postRateLimitNotes(ctx, items)
		return nil
	}
	if a.attempts == nil {
		a.attempts = map[string]int{}
	}
	var drop []string
	for _, it := range items {
		a.attempts[it.ID]++
		if a.attempts[it.ID] >= maxAttempts {
			drop = append(drop, it.ID)
			delete(a.attempts, it.ID)
		}
	}
	if len(drop) > 0 {
		a.Log.Error("guard: giving up on items after repeated failures", "agent", a.logName(), "items", len(drop), "err", cause)
		// Say so in the thread: a silent drop looks like the agent never
		// got the message.
		dropped := map[string]bool{}
		for _, id := range drop {
			dropped[id] = true
		}
		for _, it := range items {
			if dropped[it.ID] {
				summary := fmt.Sprintf("gave up after %d attempts", maxAttempts)
				if _, err := a.reportError(ctx, it, summary, cause.Error(), "gx-"+it.ID); err != nil {
					a.Log.Warn("guard: could not report the failure", "err", err)
				}
			}
		}
		if err := a.Client.Ack(ctx, drop); err != nil {
			return err
		}
	}
	return cause
}

func (a *Agent) apply(ctx context.Context, it PromptItem, act Action) error {
	if ctx.Err() != nil {
		return errHalted
	}
	switch act.Kind {
	case ActReply:
		if strings.TrimSpace(act.Text) == "" {
			return nil
		}
		return a.reply(ctx, it.Item, act.Text, "g-"+it.ID)
	case ActReact:
		emoji := act.Emoji
		if emoji != "👎" {
			emoji = "👍"
		}
		return halted(a.Client.React(ctx, it.ItemID, emoji))
	case ActWork:
		return a.work(ctx, it, act.Task)
	}
	return nil
}

// WorkPolicy says whether and where a work run may happen.
type WorkPolicy struct {
	Allowed      bool
	Reason       string // why not, shown in the chat
	Dir          string
	AddDirs      []string
	Grants       []Grant
	Wrap         Wrapper
	NoExec       bool
	AgentDir     string
	AllowWebRead bool
	AllowPlanner bool
	// CodeGraph: the run gets the CodeGraph MCP server (round 39; a
	// sandboxed run through Wrap's own client config). IndexRepos are the
	// folders to index or sync (only git repository roots are), with
	// IndexWrap as the indexer's sandbox for a sandboxed agent.
	CodeGraph  bool
	IndexRepos []string
	IndexWrap  IndexWrap
}

func (a *Agent) policy() WorkPolicy {
	if a.Policy != nil {
		return a.Policy()
	}
	if !a.Cfg.AllowWork {
		return WorkPolicy{Reason: "I can only chat here; ask a human to run this task."}
	}
	return WorkPolicy{Allowed: true, Dir: a.Cfg.Dir}
}

// StopWork cancels a running work run, e.g. because its grants changed.
func (a *Agent) StopWork() {
	a.workMu.Lock()
	defer a.workMu.Unlock()
	if a.workCancel != nil {
		a.workCancel()
	}
}

// OnMessageRetracted cancels a running run if it includes the retracted message.
func (a *Agent) OnMessageRetracted(messageID string) {
	a.workMu.Lock()
	defer a.workMu.Unlock()
	contains := false
	for _, it := range a.currentRunItems {
		if it.ItemID == messageID {
			contains = true
			break
		}
	}
	if !contains {
		return
	}
	a.currentRunRetracted = true
	a.currentRetractedMsgID = messageID
	a.Log.Info("guard: stopping run because message was retracted", "agent", a.logName(), "message_id", messageID)
	if a.workCancel != nil {
		a.workCancel()
	}
}

// OnChannelLeft stops the running work or direct run whose items or target
// belong to the channel: the agent was removed from it or it was archived.
// No note is posted (the agent may no longer write there; the server wrote
// the silent system message). Runs for other channels continue.
func (a *Agent) OnChannelLeft(channelID, reason string) {
	if channelID == "" {
		return
	}
	a.workMu.Lock()
	defer a.workMu.Unlock()
	if a.leftChannels != nil {
		a.leftChannels[channelID] = true
	}
	if a.workCancel == nil {
		return
	}
	match := a.currentRunChannelID == channelID
	for _, it := range a.currentRunItems {
		if it.ChannelID == channelID {
			match = true
		}
	}
	if !match {
		return
	}
	a.currentRunLeft = true
	a.Log.Info("guard: stopping run, the channel is no longer the agent's", "agent", a.logName(), "channel_id", channelID, "reason", reason)
	a.workCancel()
}

func halted(err error) error {
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusForbidden {
		return fmt.Errorf("%w: %s", errHalted, ae.Detail)
	}
	return err
}
