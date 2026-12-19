// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package guard is the "őr": a small client process next to the AI clients.
// It watches each agent's inbox over the REST API and, when something
// arrives, runs the agent's client once to decide, then posts the replies,
// reactions and acks itself. It stops a running client at once when the
// agent is paused or an emergency stop is on.
package guard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Agent runs the guard loop for one agent.
type Agent struct {
	Cfg     AgentConfig
	Client  *Client
	Adapter Adapter
	Log     *slog.Logger
	// Policy, when set (host mode), decides whether and where work runs:
	// the server's grants checked against this machine's roots. Without
	// it, Cfg.AllowWork and Cfg.Dir apply (single-machine config).
	Policy func() WorkPolicy
	// DecideWrap, when set (host mode), runs decision runs in the sandbox
	// too: Antigravity cannot switch its tools off.
	DecideWrap Wrapper

	// sessionLimit overrides Cfg.MaxSessionTokens once an admin changed
	// it (stored +1; 0 = not set).
	sessionLimit atomic.Int64

	// Mode is "direct" or "compact" (empty defaults to compact).
	Mode           string
	RootDir        string
	StateDir       string
	WorktreeRepo   string
	WorktreeBranch string
	WorktreePath   string

	ExchangeDir string
	ExchangeOK  bool

	// WebSocket options and test hooks
	DisableWS          bool
	WSTokenHook        func(ctx context.Context) (string, error)
	WSBackoff          func(attempt int) time.Duration
	TokenCheckInterval time.Duration
	WSDialHook         func(ctx context.Context, u string, opts *websocket.DialOptions) (*websocket.Conn, *http.Response, error)

	// Now returns the current time. If nil, time.Now is used.
	Now func() time.Time

	budgetExhaustedUntil time.Time
	budgetNoticeDay      string

	workMu     sync.Mutex
	workCancel context.CancelFunc

	currentRunItems       []Item
	currentRunChannelID   string
	currentRunThreadID    string
	currentRunRetracted   bool
	currentRetractedMsgID string
	// currentRunLeft: the run was stopped because the agent was removed
	// from its channel or the channel was archived (round 34).
	currentRunLeft bool
	// leftChannels collects such channels while a decide batch runs, so
	// its items there are not acted on.
	leftChannels map[string]bool

	// HostConfigVersion, when set (host mode), returns the host config version.
	HostConfigVersion func() string
	// ProjectCheckout, when set (host mode), resolves a project's local checkout path.
	ProjectCheckout func(projectID string) string

	// File fetch options and scope
	Sandbox          bool
	AllowWebRead     bool
	WebReadAllow     []string
	WebReadDeny      []string
	Roots            []string
	GrantsFunc       func() []Grant
	DenyFiles        []string
	FileFetchLimiter chan struct{}

	Terminals *TerminalManager
	// CodeGraph is the machine's CodeGraph (round 39); nil when it is not
	// installed or switched off.
	CodeGraph *CodeGraph
	// CodeGraphIndexWrap is the indexer's sandbox for this agent's
	// repositories when the agent is sandboxed.
	CodeGraphIndexWrap IndexWrap

	ClaudeLimiter         *ClaudeLimiter
	notedRateLimitThreads map[string]bool
	// BudgetAccountKey & AgyWeeklySnapshot track Focus (7.7) per-run weekly delta.
	BudgetAccountKey  string
	AgyWeeklySnapshot func(model string) (pct float64, resetsAt time.Time, ok bool)
	runWeeklyBefore   struct {
		ok     bool
		pct    float64
		resets time.Time
	}
	runStartHasSession    bool
	runStartContextTokens int64
	// RunSlots is the machine-wide limit of concurrent runs
	// (max_concurrent_runs); nil means no limit.
	RunSlots         *RunSlots
	notedBusyThreads map[string]bool
	// AgyLimiter pauses this machine's Antigravity models after a quota
	// error; AgyConfigDir is this agent's agy config folder (~/.gemini),
	// whose log is the fallback for an error agy did not put in its result.
	AgyLimiter      *AgyLimiter
	AgyConfigDir    string
	ClaudeConfigDir string
	// AgyScope limits the agent's pauses to itself. Set for sandboxed
	// agents: their config folder (and log) is writable from the sandbox, so
	// what it says must not stop other agents on the machine.
	AgyScope string
	// Storage stops runs while the workspace storage is full (round 54);
	// nil never stops them.
	Storage *StorageGate
	// Lang is the workspace's language for the guard's chat texts; nil is
	// the default (Hungarian).
	Lang *Language
	// OnStorageEvent is called when the server announces a storage state
	// change, so the machine refetches its config at once.
	OnStorageEvent func()

	fileFetchMu       sync.Mutex
	fileFetchInFlight map[string]bool

	activityMu     sync.Mutex
	activeActivity map[string]*activityEntry

	rulesMu             sync.Mutex
	cachedRulesVer      int
	cachedRulesText     string
	cachedRulesAt       time.Time
	cachedHostConfigVer string

	halted   atomic.Bool
	meMu     sync.RWMutex
	me       Me
	handles  map[string]string
	failures int
	attempts map[string]int // item id → failed decision runs

	wakeMu sync.Mutex
	wakeCh chan struct{}
}

// Wake wakes the agent's main loop immediately.
func (a *Agent) Wake() {
	a.wakeMu.Lock()
	defer a.wakeMu.Unlock()
	if a.wakeCh != nil {
		select {
		case a.wakeCh <- struct{}{}:
		default:
		}
	}
}

// IsHalted reports whether the agent is known to be paused/halted.
func (a *Agent) IsHalted() bool {
	return a.halted.Load()
}

func (a *Agent) getMe() Me {
	a.meMu.RLock()
	m := a.me
	a.meMu.RUnlock()
	return m
}

func (a *Agent) setMe(m Me) {
	a.meMu.Lock()
	a.me = m
	a.meMu.Unlock()
}

// maxAttempts bounds retries of the same items, so a broken client does not
// burn tokens forever. After that the items are acknowledged and logged.
const maxAttempts = 3

var (
	// errHalted means the agent must stop writing (paused, stopped, emergency).
	errHalted = errors.New("agent is halted")
	// errBudgetExceeded means the agent reached its daily token budget limit.
	errBudgetExceeded = errors.New("daily token budget exceeded")
)

// Run loops until ctx ends.
func (a *Agent) Run(ctx context.Context) error {
	if a.attempts == nil {
		a.attempts = map[string]int{}
	}
	me, err := a.Client.Me(ctx)
	if err != nil {
		return fmt.Errorf("guard %s: cannot reach the server: %w", a.Cfg.Name, err)
	}
	a.setMe(me)
	a.halted.Store(me.Halted)
	a.Log.Info("guard: watching", "agent", "@"+me.Handle, "client", a.Cfg.Client, "model", a.Cfg.Model)

	wakeCh := make(chan struct{}, 1)
	a.wakeMu.Lock()
	a.wakeCh = wakeCh
	a.wakeMu.Unlock()
	defer func() {
		a.wakeMu.Lock()
		a.wakeCh = nil
		a.wakeMu.Unlock()
	}()
	fileFetchWakeCh := make(chan struct{}, 1)
	fileFetchWakeCh <- struct{}{} // initial check on startup
	go a.runFileFetchLoop(ctx, fileFetchWakeCh)

	if !a.DisableWS && !a.Cfg.DisableWS {
		wakeCh <- struct{}{} // initial inbox check on startup
		go a.watchWS(ctx, wakeCh, fileFetchWakeCh)
	}

	timer := time.NewTimer(a.waitInterval())
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
			select {
			case fileFetchWakeCh <- struct{}{}:
			default:
			}
		}
		if err := a.Tick(ctx); err != nil && ctx.Err() == nil {
			a.failures++
			a.Log.Warn("guard: tick failed", "agent", a.logName(), "err", err, "failures", a.failures)
		}
		timer.Reset(a.waitInterval())
	}
}

func (a *Agent) waitInterval() time.Duration {
	if a.isClaudeClient() && a.ClaudeLimiter != nil && a.ClaudeLimiter.IsPaused(a.now()) {
		until := a.ClaudeLimiter.PauseUntil()
		if !until.IsZero() && a.now().Before(until) {
			d := a.until(until)
			if d > 0 {
				return d
			}
		}
	}
	if until := a.agyPausedUntil(); !until.IsZero() {
		if d := a.until(until); d > 0 {
			return d
		}
	}
	if !a.budgetExhaustedUntil.IsZero() && a.now().Before(a.budgetExhaustedUntil) {
		d := a.until(a.budgetExhaustedUntil)
		if d > 0 {
			return d
		}
	}
	if a.DisableWS || a.Cfg.DisableWS {
		return a.pause()
	}
	return a.fallbackPause()
}

func (a *Agent) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Agent) until(t time.Time) time.Duration {
	return t.Sub(a.now())
}

func (a *Agent) checkBudget(ctx context.Context, sample Item) (bool, error) {
	b, err := a.Client.Budget(ctx)
	if err != nil {
		return false, err
	}
	if b.Limit > 0 && b.Remaining <= 0 {
		a.budgetExhaustedUntil = b.ResetsAt
		dayKey := b.ResetsAt.Format(time.RFC3339)
		if a.budgetNoticeDay != dayKey {
			resetTime := "tomorrow"
			if !b.ResetsAt.IsZero() {
				resetTime = b.ResetsAt.Local().Format("15:04")
			}
			msg := fmt.Sprintf("⏳ My daily token budget is used up; I continue after %s.", resetTime)
			_ = a.reply(ctx, sample, msg, "budget-"+sample.ID)
			a.budgetNoticeDay = dayKey
		}
		return false, nil
	}
	a.budgetExhaustedUntil = time.Time{}
	return true, nil
}

// pause is the poll interval, backing off after failures (max 5 minutes).
func (a *Agent) pause() time.Duration {
	d := a.Cfg.Poll
	for i := 0; i < a.failures && d < 5*time.Minute; i++ {
		d *= 2
	}
	return min(d, 5*time.Minute)
}

// fallbackPause is the fallback poll interval when WebSocket is active, backing off after failures.
func (a *Agent) fallbackPause() time.Duration {
	d := a.Cfg.FallbackPoll
	for i := 0; i < a.failures && d < 5*time.Minute; i++ {
		d *= 2
	}
	return min(d, 5*time.Minute)
}

// Tick checks the inbox once and handles what is there.
func (a *Agent) Tick(ctx context.Context) error {
	me, err := a.Client.Me(ctx)
	if err != nil {
		return err
	}
	a.setMe(me)
	a.halted.Store(me.Halted)
	if me.Halted {
		return nil
	}
	// The workspace storage is full: no run of any kind (direct, work,
	// scheduled, summaries) until there is room; the items stay in the
	// inbox, and the machine wakes every agent when the state changes.
	if a.Storage.Full() {
		return nil
	}
	_, total, err := a.Client.Inbox(ctx, 1)
	if err != nil || total == 0 {
		return err
	}
	// Let a burst of messages arrive, so one run answers all of them.
	if err := sleep(ctx, a.Cfg.Debounce); err != nil {
		return nil
	}
	items, _, err := a.Client.Inbox(ctx, a.Cfg.Batch)
	if err != nil || len(items) == 0 {
		return err
	}
	var chatItems []Item
	for _, it := range items {
		if it.Kind == "compact" {
			// A summary run is a run too; without a slot the item stays
			// pending (it is not the user's thread, so no note).
			if !a.RunSlots.TryAcquire(a.Wake) {
				continue
			}
			err := a.handleCompact(ctx, it)
			a.RunSlots.Release()
			if err != nil {
				a.Log.Error("guard: handle compact failed", "item", it.ID, "err", err)
			}
		} else {
			chatItems = append(chatItems, it)
		}
	}
	if len(chatItems) == 0 {
		a.failures = 0
		return nil
	}
	items = chatItems

	if a.isClaudeClient() && a.ClaudeLimiter != nil {
		if a.ClaudeLimiter.IsPaused(a.now()) {
			a.postRateLimitNotes(ctx, items)
			return nil
		}
		a.notedRateLimitThreads = nil
	}
	if a.isAgyClient() && a.AgyLimiter != nil {
		if a.agyPaused(ctx, items) {
			return nil
		}
		a.notedRateLimitThreads = nil
	}

	// The machine runs max_concurrent_runs already: the items stay pending
	// (no run, no ack, no attempt) until a slot frees and wakes this agent.
	if !a.RunSlots.TryAcquire(a.Wake) {
		a.postBusyNotes(ctx, items)
		return nil
	}
	defer a.RunSlots.Release()
	a.notedBusyThreads = nil

	if a.Mode == "direct" || (a.Mode == "" && a.Cfg.Mode == "direct") {
		if err := a.handleDirect(ctx, items); err != nil {
			return err
		}
	} else {
		if err := a.handle(ctx, items); err != nil {
			return err
		}
	}
	a.failures = 0
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// RunAll starts one loop per configured agent and blocks until ctx ends.
func RunAll(ctx context.Context, cfg Config, run Runner, log *slog.Logger) error {
	var exchangeOK bool
	if cfg.ExchangeDir != "" {
		if err := CheckExchangeDir(cfg.ExchangeDir); err != nil {
			log.Warn("guard: secrets exchange folder not usable", "dir", cfg.ExchangeDir, "err", err)
		} else {
			exchangeOK = true
		}
	}
	var claudeLimiter *ClaudeLimiter
	for _, ac := range cfg.Agents {
		if ac.Client == "claude-code" {
			stateDir := cfg.SandboxDir
			if stateDir == "" {
				home, _ := os.UserHomeDir()
				stateDir = filepath.Join(home, ".local", "share", "colonyhall", "sandbox")
			}
			claudeLimiter = NewClaudeLimiter(filepath.Join(filepath.Dir(stateDir), "claude_usage.json"), cfg.RateLimitReserve, cfg.RateLimitWarn, log, nil)
			break
		}
	}
	slots := NewRunSlots(cfg.MaxConcurrentRuns)
	var wg sync.WaitGroup
	errs := make(chan error, len(cfg.Agents))
	for _, ac := range cfg.Agents {
		token, err := ac.Token()
		if err != nil {
			return err
		}
		agent := &Agent{
			RunSlots:      slots,
			Cfg:           ac,
			Client:        &Client{BaseURL: cfg.Server, Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}},
			Adapter:       Adapters[ac.Client](ac, run),
			Log:           log,
			ExchangeDir:   cfg.ExchangeDir,
			ExchangeOK:    exchangeOK,
			ClaudeLimiter: claudeLimiter,
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := agent.Run(ctx); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	return <-errs
}

// SetSessionLimit changes the session limit of a running agent (an admin
// changed the agent's limits; round 33).
func (a *Agent) SetSessionLimit(n int) { a.sessionLimit.Store(int64(n) + 1) }

func (a *Agent) maxSessionTokens() int {
	if v := a.sessionLimit.Load(); v > 0 {
		return int(v - 1)
	}
	return a.Cfg.MaxSessionTokens
}
