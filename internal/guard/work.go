// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// fetchRules fetches the agent's instructions (rendered rules) from the server,
// caching it and refetching when the host config version changes or every 10 minutes.
// On error, the last good text is kept; if none, it runs without rules and logs a warning.
// runInstructionsVersion is the instructions version work and direct runs
// got (fetchRules ran just before them); decision runs get none.
func (a *Agent) runInstructionsVersion(phase string) int {
	if phase == "decide" {
		return 0
	}
	a.rulesMu.Lock()
	defer a.rulesMu.Unlock()
	return a.cachedRulesVer
}

func (a *Agent) fetchRules(ctx context.Context) (int, string) {
	a.rulesMu.Lock()
	defer a.rulesMu.Unlock()

	var curHostVer string
	if a.HostConfigVersion != nil {
		curHostVer = a.HostConfigVersion()
	}

	needsFetch := a.cachedRulesAt.IsZero() ||
		a.now().Sub(a.cachedRulesAt) >= 10*time.Minute ||
		(curHostVer != "" && curHostVer != a.cachedHostConfigVer)

	if !needsFetch {
		return a.cachedRulesVer, a.cachedRulesText
	}

	if a.Client == nil {
		return a.cachedRulesVer, a.cachedRulesText
	}

	inst, err := a.Client.Instructions(ctx)
	if err != nil {
		if a.cachedRulesText != "" || a.cachedRulesVer > 0 {
			if a.Log != nil {
				a.Log.Warn("guard: cannot fetch agent instructions, using cached rules", "agent", a.logName(), "err", err)
			}
			return a.cachedRulesVer, a.cachedRulesText
		}
		if a.Log != nil {
			a.Log.Warn("guard: cannot fetch agent instructions, running without rules", "agent", a.logName(), "err", err)
		}
		return 0, ""
	}

	a.cachedRulesVer = inst.Version
	a.cachedRulesText = inst.Text
	a.cachedRulesAt = a.now()
	a.cachedHostConfigVer = curHostVer
	return a.cachedRulesVer, a.cachedRulesText
}

func (a *Agent) work(ctx context.Context, it PromptItem, task string) error {
	chID, thID := a.activityTarget(it.Item)
	return a.withActivity(ctx, chID, thID, func() error {
		p := a.policy()
		if !p.Allowed {
			return a.reply(ctx, it.Item, p.Reason, "g-"+it.ID)
		}
		ok, err := a.checkBudget(ctx, it.Item)
		if err != nil {
			return err
		}
		if !ok {
			return errBudgetExceeded
		}
		if strings.TrimSpace(task) == "" {
			task = it.Body
		}
		if err := halted(a.Client.React(ctx, it.ItemID, "👀")); err != nil {
			return err
		}
		rulesVer, rulesText := a.fetchRules(ctx)
		rtc := newRunTimeoutContext(ctx, a.Cfg.IdleTimeout, a.Cfg.MaxRun)
		a.workMu.Lock()
		a.workCancel = rtc.Cancel
		a.currentRunItems = []Item{it.Item}
		a.currentRunChannelID = it.ChannelID
		a.currentRunThreadID = it.ThreadRootID
		a.currentRunRetracted = false
		a.currentRetractedMsgID = ""
		a.currentRunLeft = false
		a.workMu.Unlock()
		promptBranch := ""
		if a.Sandbox && a.WorktreeBranch != "" {
			promptBranch = a.WorktreeBranch
		}
		var tracker *RunWebReadTracker
		var mcpSrv *WebReadServer
		var plannerSrv *PlannerServer
		var mcpConfigPath string
		if p.AllowWebRead && p.AgentDir != "" {
			tracker = &RunWebReadTracker{}
			sockPath := filepath.Join(p.AgentDir, "webread.sock")
			srv, err := StartWebReadMCPServer(sockPath, FetchOptions{
				Allow:   a.WebReadAllow,
				Deny:    a.WebReadDeny,
				Tracker: tracker,
			}, a.logName(), a.Log)
			if err != nil {
				if a.Log != nil {
					a.Log.Error("guard: start web_read mcp server", "err", err)
				}
			} else {
				mcpSrv = srv
				defer func() { _ = mcpSrv.Close() }()
			}
		}
		allowPlanner := p.AllowPlanner && p.AgentDir != ""
		if allowPlanner {
			sockPath := filepath.Join(p.AgentDir, "planner.sock")
			ps, err := StartPlannerMCPServer(sockPath, a.Client, "", a.logName(), a.Log)
			if err != nil {
				if a.Log != nil {
					a.Log.Error("guard: start planner mcp server", "err", err)
				}
			} else {
				plannerSrv = ps
				plannerSrv.DefaultChannel, plannerSrv.Thread = bridgeConversation(it.Item)
				defer func() { _ = plannerSrv.Close() }()
			}
		}
		codeGraph := p.CodeGraph && a.CodeGraph != nil
		if codeGraph && p.Wrap == nil && a.Cfg.Client != "claude-code" {
			codeGraph = false // agy has no MCP config flag; an unsandboxed run uses the user's own
		}
		if codeGraph {
			for _, r := range p.IndexRepos {
				a.CodeGraph.Ensure(r, p.IndexWrap)
			}
		}
		if (p.AllowWebRead || allowPlanner || (codeGraph && p.Wrap != nil)) && p.AgentDir != "" {
			mcpConfigPath = filepath.Join(p.AgentDir+".config", "claude", "mcp.json")
		}
		if codeGraph && p.Wrap == nil {
			// An unsandboxed work run: a config of its own with CodeGraph only.
			path, cleanup, err := writeServersConfig(a.StateDir, map[string]mcpServerDoc{"codegraph": a.CodeGraph.ClaudeServer()})
			if err != nil {
				a.Log.Warn("guard: codegraph mcp config", "agent", a.logName(), "err", err)
				codeGraph = false
			} else {
				mcpConfigPath = path
				defer cleanup()
			}
		}
		rulesText = WithCodeGraphHint(rulesText, codeGraph)
		runKey := uuid.New().String()
		pr := newProgressReporter(a.Client, it.ChannelID, it.ThreadRootID, runKey, a.Log)
		origOnStep := pr.OnStep
		lang := a.Lang.Get()
		onStep := func(s Step) {
			rtc.Touch()
			if origOnStep != nil {
				origOnStep(localizeStep(lang, s))
			}
		}
		workPrompt := WorkPromptWithTools(a.getMe().Handle, promptBranch, p.AllowWebRead, allowPlanner, it, task, p.Grants...)
		started := time.Now()
		a.beginWeeklyRun(a.Cfg.WorkModel)
		a.beginSessionTelemetry(false, int64(len(workPrompt)/4))
		res, err := a.Adapter.Work(rtc, WorkRequest{
			Prompt:         workPrompt,
			Model:          a.Cfg.WorkModel,
			Dir:            p.Dir,
			PermissionMode: a.Cfg.PermissionMode,
			AddDirs:        p.AddDirs,
			Wrap:           p.Wrap,
			NoExec:         p.NoExec,
			AllowWebRead:   p.AllowWebRead,
			AllowPlanner:   allowPlanner,
			CodeGraph:      codeGraph,
			MCPConfigPath:  mcpConfigPath,
			Rules:          rulesText,
			RulesVersion:   rulesVer,
			OnStep:         onStep,
			OnActivity:     rtc.Touch,
			OnRateLimit: func(rl RateLimit) {
				if a.ClaudeLimiter != nil {
					a.ClaudeLimiter.Update(rl)
				}
			},
		})
		steps := pr.Finish()
		wasCanceled := errors.Is(rtc.Err(), context.Canceled)
		timedOut := rtc.Finish()
		stopped := wasCanceled && timedOut == timeoutNone
		a.workMu.Lock()
		wasRetracted := a.currentRunRetracted
		retractedMsgID := a.currentRetractedMsgID
		wasLeft := a.currentRunLeft
		a.workCancel = nil
		a.currentRunItems = nil
		a.currentRunRetracted = false
		a.currentRunLeft = false
		a.workMu.Unlock()
		var visitedURLs []string
		if tracker != nil {
			visitedURLs = tracker.VisitedURLs()
		}
		err = a.agyReason(err, started)
		a.logRun("work", a.Cfg.WorkModel, 1, res, err)
		if wasLeft {
			a.Log.Info("guard: work run stopped, the channel is no longer the agent's", "agent", a.logName(), "channel_id", it.ChannelID)
			a.reportRun(context.Background(), "work", a.Cfg.WorkModel, res.SessionID, it.ChannelID, it.ThreadRootID, 1, res, "stopped", "", steps, "", visitedURLs)
			return nil
		}
		if wasRetracted {
			a.Log.Info("guard: work run stopped because message was retracted", "agent", a.logName(), "message_id", retractedMsgID)
			_ = a.Client.CreateRetractNote(context.Background(), it.ChannelID, it.ThreadRootID)
			a.reportRun(context.Background(), "work", a.Cfg.WorkModel, res.SessionID, it.ChannelID, it.ThreadRootID, 1, res, "stopped", "", steps, "", visitedURLs)
			return nil
		}
		if ctx.Err() != nil {
			a.reportRun(context.Background(), "work", a.Cfg.WorkModel, res.SessionID, it.ChannelID, it.ThreadRootID, 1, res, "halted", "", steps, "", visitedURLs)
			return errHalted
		}
		if timedOut != timeoutNone {
			timeoutMsg := timeoutMessage(a.Lang.Get(), timedOut, a.Cfg.IdleTimeout, a.Cfg.MaxRun)
			a.Log.Warn("guard: work run killed due to timeout", "agent", a.logName(), "reason", timedOut.String(), "session", res.SessionID)
			replyMsgID, replyErr := a.replyLongWithID(ctx, it.Item, timeoutMsg, "gw-"+it.ID)
			a.reportRun(ctx, "work", a.Cfg.WorkModel, res.SessionID, it.ChannelID, it.ThreadRootID, 1, res, "error", "", steps, replyMsgID, visitedURLs)
			return replyErr
		}
		text := res.Text
		if a.isClaudeClient() && a.ClaudeLimiter != nil {
			if res.RateLimit != nil {
				a.ClaudeLimiter.Update(*res.RateLimit)
			}
			if err != nil && isClaudeLimitMessage(err.Error()) {
				a.ClaudeLimiter.RecordLimitFailure(err.Error(), a.now())
				a.postRateLimitNotes(ctx, []Item{it.Item})
				return nil
			}
		}
		if a.agyQuotaHit(ctx, err, a.Cfg.WorkModel, []Item{it.Item}) {
			return nil
		}
		if err != nil && !stopped {
			errID, rerr := a.reportError(ctx, it.Item, "work run failed", err.Error(), "gw-"+it.ID)
			a.reportRun(ctx, "work", a.Cfg.WorkModel, res.SessionID, it.ChannelID, it.ThreadRootID, 1, res, "error", errID, steps, "", visitedURLs)
			return rerr
		}
		var commitLine string
		if a.Sandbox && a.WorktreeRepo != "" {
			commitLine = a.checkAndCommitWorktree(ctx, it, task, p.Dir)
		}
		var webReadFooter string
		if len(visitedURLs) > 0 {
			webReadFooter = formatWebReadFooter(visitedURLs)
		}
		if stopped {
			text = "⚠️ Stopped: my folder access changed while I was working. Ask again if it is still needed."
			replyMsgID, replyErr := a.replyLongWithID(ctx, it.Item, text, "gw-"+it.ID)
			a.reportRun(ctx, "work", a.Cfg.WorkModel, res.SessionID, it.ChannelID, it.ThreadRootID, 1, res, "halted", "", steps, replyMsgID, visitedURLs)
			return replyErr
		}
		if strings.TrimSpace(text) == "" {
			text = "Done."
		}
		if commitLine != "" {
			text = strings.TrimSpace(text) + "\n\n" + commitLine
		}
		if webReadFooter != "" {
			text = strings.TrimSpace(text) + "\n\n" + webReadFooter
		}
		replyMsgID, replyErr := a.replyLongWithID(ctx, it.Item, text, "gw-"+it.ID)
		a.reportRun(ctx, "work", a.Cfg.WorkModel, res.SessionID, it.ChannelID, it.ThreadRootID, 1, res, "ok", "", steps, replyMsgID, visitedURLs)
		return replyErr
	})
}

// threadContext returns up to maxContextMsgs earlier messages of the item's
// thread, so the model can answer a reply without a read tool call.
func (a *Agent) threadContext(ctx context.Context, it Item) []ContextMsg {
	if it.ThreadRootID == "" {
		return nil
	}
	root, replies, err := a.Client.Thread(ctx, it.ThreadRootID)
	if err != nil {
		return nil
	}
	msgs := append([]Message{root}, replies...)
	var earlier []Message
	for _, m := range msgs {
		if m.ID == it.ItemID {
			break
		}
		if m.DeletedAt != nil {
			continue
		}
		earlier = append(earlier, m)
	}
	if len(earlier) > maxContextMsgs {
		earlier = append(earlier[:1], earlier[len(earlier)-maxContextMsgs+1:]...) // keep the root
	}
	out := make([]ContextMsg, 0, len(earlier))
	for _, m := range earlier {
		out = append(out, ContextMsg{Author: a.handleOf(ctx, m.AuthorID), Body: m.Body})
	}
	return out
}

func (a *Agent) handleOf(ctx context.Context, id string) string {
	if h, ok := a.handles[id]; ok {
		return h
	}
	if hs, err := a.Client.Handles(ctx); err == nil {
		a.handles = hs
	}
	if h, ok := a.handles[id]; ok {
		return h
	}
	return "unknown"
}

// watchHalt cancels the returned context as soon as the agent may no longer
// write: the client process is killed, nothing more is posted.
func (a *Agent) watchHalt(ctx context.Context) (context.Context, func()) {
	runCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	interval := a.Cfg.HaltCheck
	if interval <= 0 {
		interval = 2 * time.Second
	}
	go func() {
		defer wg.Done()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-t.C:
				me, err := a.Client.Me(runCtx)
				var ae *APIError
				if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
					me.Halted, me.State = true, "stopped" // a stopped agent's token stops working
				}
				if me.Halted {
					a.halted.Store(true)
					a.Log.Warn("guard: halt detected, stopping the client", "agent", a.logName(), "state", me.State)
					if a.Terminals != nil {
						a.Terminals.KillAllForHandle(a.Cfg.Name, "halt")
					}
					cancel()
					return
				}
			}
		}
	}()
	return runCtx, func() { cancel(); wg.Wait() }
}

func formatWebReadFooter(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	var hosts []string
	seen := make(map[string]bool)
	for _, raw := range urls {
		u, err := url.Parse(raw)
		host := raw
		if err == nil && u.Hostname() != "" {
			host = u.Hostname()
		}
		if !seen[host] {
			seen[host] = true
			hosts = append(hosts, host)
		}
	}
	pageWord := "pages"
	if len(urls) == 1 {
		pageWord = "page"
	}
	return fmt.Sprintf("🌐 web_read: %s (%d %s)", strings.Join(hosts, ", "), len(urls), pageWord)
}
