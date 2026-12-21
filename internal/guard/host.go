// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/platform/textutil"
)

// Version is reported to the server; a release sets it with
// -ldflags "-X colonyhall/internal/guard.Version=<tag>".
var Version = "0.2.0"

// configMaxAge is how long work may run on the last known grants when the
// server cannot be reached; after that work is refused (fail closed).
const configMaxAge = 3 * time.Minute

// Enroll pairs this machine with a code from the admin and stores the host
// token in tokenFile (mode 0600).
func Enroll(ctx context.Context, server, code, name, tokenFile string) error {
	c := &Client{BaseURL: server, HTTP: &http.Client{Timeout: 30 * time.Second}}
	token, err := c.Enroll(ctx, code, name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(tokenFile), 0o700); err != nil {
		return err
	}
	return writePrivate(tokenFile, []byte(token+"\n"))
}

// writePrivate writes a secret atomically with mode 0600. os.WriteFile
// would keep the mode of an existing file (an old 0644 token stayed
// readable) and follow a symlink at the path (round 40); a new temporary
// file in the same folder is created 0600 and renamed over the path.
func writePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Supervisor runs a machine in host mode: it reports the machine, follows
// the server's config and runs one Agent loop per assigned agent.
type Supervisor struct {
	Cfg Config
	Run Runner
	// StreamRun overrides the stream runner for adapters (tests).
	StreamRun StreamRunner
	Log       *slog.Logger
	// NewAdapter overrides the adapter registry (tests).
	NewAdapter func(ac AgentConfig) Adapter
	// DockerRunner overrides the docker compose runner (tests).
	DockerRunner DockerRunner
	// Now overrides time.Now (tests).
	Now func() time.Time
	// RejectedRetryInterval overrides how often rejected agents are retried
	// even when the server config version has not changed (tests).
	RejectedRetryInterval time.Duration

	host          *Client
	claudeLimiter *ClaudeLimiter
	login         *ClaudeLogin
	doctor        []apispec.DoctorCheck
	doctorAt      time.Time
	agyLimiter    *AgyLimiter
	// storage pauses every agent while the workspace storage is full
	// (round 54); syncCh asks RunHost to fetch the config now.
	storage *StorageGate
	// lang is the workspace's language for the guard's chat texts.
	lang      *Language
	syncCh    chan struct{}
	syncMu    sync.Mutex
	roots     []string
	home      string
	sandbox   *Sandbox
	codegraph *CodeGraph
	previews  *PreviewSupervisor
	terminals *TerminalManager
	mcpMgr    *MCPManager
	runSlots  *RunSlots // max_concurrent_runs, shared by all agents
	// testRunWake is poked by the host WebSocket when a person queued a
	// test run on this machine.
	testRunWake chan struct{}
	deployWake  chan struct{}

	mu                   sync.Mutex
	lastOK               time.Time
	version              string
	lastCfg              HostConfig
	hasCfg               bool
	lastReconcile        time.Time
	agents               map[string]*managed
	rejected             []Rejected
	reported             time.Time
	exchangeOK           bool
	worktrees            []Worktree
	projectLocs          []ProjectLocation // the last matched checkouts
	projectsScanned      bool              // projectLocs is set
	fileFetchLimiter     chan struct{}
	agyUsage             []apispec.AgyUsageGroup
	usageCheckedAt       time.Time
	terminalFinishWarned map[string]terminalFinishWarn
}

type terminalFinishWarn struct {
	startedAt time.Time
	reason    string
}

// stateDir is the guard's own state folder.
func (s *Supervisor) stateDir() string { return filepath.Dir(s.Cfg.SandboxDir) }

const defaultRejectedRetryInterval = time.Minute

func (s *Supervisor) rejectedRetryInterval() time.Duration {
	if s.RejectedRetryInterval > 0 {
		return s.RejectedRetryInterval
	}
	return defaultRejectedRetryInterval
}

func (s *Supervisor) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

type managed struct {
	agent       *Agent
	cancel      context.CancelFunc
	done        chan struct{}
	key         string
	grants      []Grant // checked against this machine
	conf        HostAgent
	worktree    *Worktree
	activeProxy *SandboxProxy
	proxyMu     sync.Mutex
}

// Start prepares the machine: token, roots, sandbox.
func (s *Supervisor) start(ctx context.Context) error {
	s.fileFetchLimiter = make(chan struct{}, 2)
	s.runSlots = NewRunSlots(s.Cfg.MaxConcurrentRuns)
	raw, err := os.ReadFile(s.Cfg.HostTokenFile)
	if err != nil {
		return fmt.Errorf("guard: host token: %w (run `colony guard enroll` first)", err)
	}
	s.host = &Client{BaseURL: s.Cfg.Server, Token: strings.TrimSpace(string(raw)), HTTP: &http.Client{Timeout: 30 * time.Second}}
	if s.roots, err = ResolveRoots(s.Cfg.Roots); err != nil {
		return err
	}
	s.home, _ = os.UserHomeDir()
	if err := os.MkdirAll(s.Cfg.SandboxDir, 0o700); err != nil {
		return err
	}
	s.sandbox = DetectSandbox(ctx, s.home, s.Cfg.SandboxDir)
	if s.sandbox != nil {
		s.sandbox.NetworkMode = s.Cfg.SandboxNetwork
		s.sandbox.Hide = []string{s.Cfg.HostTokenFile, s.Cfg.ClaudeTokenFile}
	}
	if s.login, err = LoadClaudeLogin(s.Cfg.ClaudeTokenFile); err != nil {
		return err
	}
	if s.sandbox != nil {
		s.sandbox.TokenSource = s.login.Token
	}
	if s.sandbox == nil && s.Cfg.requireSandbox() {
		if runtime.GOOS == "windows" {
			s.Log.Warn("guard: bubblewrap sandbox is Linux-only; on Windows use allow_unsandboxed: true and require_sandbox: false for unsandboxed agents")
		} else {
			s.Log.Warn("guard: no working bwrap; work runs are disabled (install bubblewrap or set require_sandbox: false)")
		}
	}
	if runtime.GOOS == "windows" && !s.Cfg.AllowUnsandboxed {
		s.Log.Warn("guard: allow_unsandboxed is false on Windows; no agents can run without a Linux sandbox (set allow_unsandboxed: true in guard.yaml)")
	}
	run := s.Run
	if run == nil {
		run = ExecRunner
	}
	if s.codegraph = DetectCodeGraph(ctx, s.Cfg.CodeGraph, s.home, run, s.Log); s.codegraph != nil {
		s.codegraph.MaxFiles = s.Cfg.CodeGraph.MaxFiles
		s.codegraph.Now = s.Now
		s.codegraph.OnIndexed = func() { s.report(context.Background()) }
		s.codegraph.Start(ctx)
		s.Log.Info("guard: codegraph on", "version", s.codegraph.Version, "bin", s.codegraph.Bin)
	}
	if s.Cfg.ExchangeDir != "" {
		if err := CheckExchangeDir(s.Cfg.ExchangeDir); err != nil {
			s.exchangeOK = false
			s.Log.Warn("guard: secrets exchange folder not usable (e.g. Z: drive is not mounted: mount -t drvfs Z: /mnt/z)", "dir", s.Cfg.ExchangeDir, "err", err)
		} else {
			s.exchangeOK = true
		}
	}
	s.agents = map[string]*managed{}
	runner := s.DockerRunner
	if runner == nil {
		runner = &ExecDockerRunner{}
	}
	ps, err := NewPreviewSupervisor(s.host, runner, s.roots, s.Cfg.PreviewHost, s.Cfg.PreviewPorts, s.Log)
	if err != nil {
		return fmt.Errorf("guard: preview supervisor: %w", err)
	}
	stateDir := filepath.Dir(s.Cfg.SandboxDir)
	ps.Dir = filepath.Join(stateDir, "previews")
	ps.Ports.Bindable = bindable(ps.PreviewHost)
	s.previews = ps

	s.terminals = NewTerminalManager(stateDir, s.roots, s.home)
	if s.Cfg.TmuxSocket != "" {
		s.terminals.SetSocketName(s.Cfg.TmuxSocket)
	}
	s.terminals.SetOnStart(s.handleTerminalStart)
	s.terminals.SetOnFinishErr(s.handleTerminalFinish)
	_ = s.terminals.AdoptExisting()
	s.terminals.StartWatcher(ctx, 5*time.Second)

	usageFile := filepath.Join(stateDir, "claude_usage.json")
	nowFn := time.Now
	if s.Now != nil {
		nowFn = s.Now
	}
	if s.agyLimiter == nil {
		s.agyLimiter = NewAgyLimiter(filepath.Join(stateDir, "agy_quota.json"), s.Log, nowFn)
		s.agyLimiter.SetOnResume(func() {
			s.report(context.Background())
			s.WakeAll()
		})
	}
	if s.lang == nil {
		s.lang = &Language{}
	}
	if s.storage == nil {
		s.storage = NewStorageGate(s.Log, func(full bool) {
			s.report(context.Background())
			if !full {
				s.WakeAll()
			}
		})
	}
	if s.claudeLimiter == nil {
		s.claudeLimiter = NewClaudeLimiter(usageFile, s.Cfg.RateLimitReserve, s.Cfg.RateLimitWarn, s.Log, nowFn)
		s.claudeLimiter.SetOnPauseChange(func(paused bool) {
			s.report(context.Background())
			if !paused {
				s.WakeAll()
			}
		})
	}
	s.mcpMgr = NewMCPManager(MCPManagerConfig{
		Enabled:            s.Cfg.LocalMCP.Enabled,
		AllowCustomUploads: s.Cfg.LocalMCP.AllowCustomUploads,
		SharedHosted:       s.Cfg.LocalMCP.SharedHosted,
		AllowUnsandboxed:   s.Cfg.AllowUnsandboxed,
		Sandbox:            s.sandbox,
		StateDir:           filepath.Join(stateDir, "mcp"),
		BuildTimeout:       s.Cfg.LocalMCP.BuildTimeout,
		MemoryLimitMB:      s.Cfg.LocalMCP.MemoryLimitMB,
		FetchSecrets: func(ctx context.Context, connectorID string) (map[string]string, error) {
			return s.host.HostMCPServerSecrets(ctx, connectorID)
		},
		FetchArchive: func(ctx context.Context, connectorID string, version int) ([]byte, error) {
			return s.host.HostMCPServerArchive(ctx, connectorID, version)
		},
		OnChange: func() { s.report(context.Background()) },
		Log:      s.Log,
		Now:      nowFn,
	})
	return nil
}

// RunHost runs the supervisor until ctx ends.
func (s *Supervisor) RunHost(ctx context.Context) error {
	if err := s.start(ctx); err != nil {
		return err
	}
	sandbox := "none"
	if s.sandbox != nil {
		sandbox = s.sandbox.Version
	}
	s.Log.Info("guard: host mode", "server", s.Cfg.Server, "roots", strings.Join(s.roots, ","), "sandbox", sandbox, "sandbox_network", s.Cfg.SandboxNetwork)
	s.report(ctx)
	if s.Cfg.Projects.RunTests {
		s.testRunWake = make(chan struct{}, 1) // before the host socket can poke it
	}
	if s.Cfg.Projects.RunDeploys {
		s.deployWake = make(chan struct{}, 1)
	}
	go s.hostWS().Run(ctx)
	go s.pollUsage(ctx)
	go s.locateProjects(ctx)
	if s.testRunWake != nil {
		go s.runQueuedTests(ctx)
	}
	if s.deployWake != nil {
		go s.runQueuedDeploys(ctx)
	}
	t := time.NewTicker(s.Cfg.ConfigPoll)
	defer t.Stop()
	for {
		s.sync(ctx)
		select {
		case <-ctx.Done():
			s.stopAll()
			return nil
		case <-t.C:
		case <-s.syncSignal():
			// A storage state change (round 54): fetch the config now.
		}
	}
}

// SyncNow asks the host loop to fetch the config at once (a storage state
// change announced on an agent's WebSocket); it never blocks.
func (s *Supervisor) SyncNow() {
	select {
	case s.syncSignal() <- struct{}{}:
	default:
	}
}

func (s *Supervisor) syncSignal() chan struct{} {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if s.syncCh == nil {
		s.syncCh = make(chan struct{}, 1)
	}
	return s.syncCh
}

// hostWS is the guard's own WebSocket (host token) for host-level folder
// listings; the deny rules are the same as for the agents of this machine.
func (s *Supervisor) hostWS() *HostWS {
	run := s.Run
	if run == nil {
		run = ExecRunner
	}
	return &HostWS{Client: s.host, Log: s.Log, Scope: HostFsScope{Roots: s.roots, Home: s.home,
		DenyFiles: []string{s.Cfg.HostTokenFile, s.Cfg.ClaudeTokenFile}, ExchangeDir: s.Cfg.ExchangeDir},
		Login:      s.login,
		CheckLogin: NewLoginChecker(run, s.clientBin("claude-code"), filepath.Join(s.stateDir(), "login-check")),
		OnLogin:    func() { s.report(context.Background()) },
		OnTestRun:  s.wakeTestRuns,
		OnDeploy:   s.wakeDeploys,
		MCP:        s.mcpMgr}
}

func (s *Supervisor) sync(ctx context.Context) {
	s.mu.Lock()
	version := s.version
	s.mu.Unlock()
	cfg, changed, err := s.host.HostConfig(ctx, version)
	var ae *APIError
	switch {
	case errors.As(err, &ae) && ae.Status == http.StatusUnauthorized:
		s.Log.Error("guard: the server rejected the host token (revoked?); stopping all agents")
		s.stopAll()
		return
	case err != nil:
		if ctx.Err() == nil {
			s.Log.Warn("guard: cannot fetch config", "err", err)
		}
		return
	}
	s.mu.Lock()
	now := s.now()
	s.lastOK = now
	retryRejected := !changed && s.hasCfg && len(s.rejected) > 0 && now.Sub(s.lastReconcile) >= s.rejectedRetryInterval()
	retryCfg := s.lastCfg
	s.mu.Unlock()
	if changed {
		s.reconcile(ctx, cfg)
	} else if retryRejected {
		s.reconcile(ctx, retryCfg)
	} else {
		if s.previews != nil {
			s.previews.CheckExpired(ctx)
		}
		halted := make(map[string]bool)
		s.mu.Lock()
		for id, m := range s.agents {
			if m.agent != nil && m.agent.IsHalted() {
				halted[id] = true
			}
		}
		s.mu.Unlock()
		if s.previews != nil {
			s.previews.CheckHalted(ctx, halted)
		}
		if s.terminals != nil {
			s.terminals.CheckHalted(halted)
		}
	}
	s.mu.Lock()
	stale := time.Since(s.reported) > 10*time.Minute
	s.mu.Unlock()
	if stale {
		s.report(ctx)
	}
}

// reconcile starts, updates and stops agent loops to match the config.
func (s *Supervisor) reconcile(ctx context.Context, cfg HostConfig) {
	s.storage.Set(cfg.Storage)
	s.lang.Set(cfg.Language)
	if s.mcpMgr != nil {
		s.mcpMgr.Reconcile(ctx, cfg.MCPServers)
	}
	s.mu.Lock()
	prevRejected := slices.Clone(s.rejected)
	s.mu.Unlock()
	logRejected := func(r Rejected, msg string, args ...any) {
		if slices.Contains(prevRejected, r) {
			s.Log.Debug(msg, args...)
			return
		}
		s.Log.Warn(msg, args...)
	}
	var rejected []Rejected
	want := map[string]bool{}
	for _, ha := range cfg.Agents {
		want[ha.AgentID] = true
		grants := s.checkGrants(ha, prevRejected, &rejected)
		s.mu.Lock()
		m := s.agents[ha.AgentID]
		s.mu.Unlock()
		// A direct-mode run is never wrapped in the sandbox, whatever the
		// sandbox flag says (round 40): it counts as unsandboxed here.
		if (!ha.Sandbox || ha.Mode == "direct") && !s.Cfg.AllowUnsandboxed {
			reason := "unsandboxed agents are not allowed on this machine (guard.yaml allow_unsandboxed)"
			if ha.Sandbox {
				reason = "direct mode runs without the sandbox; not allowed on this machine (guard.yaml allow_unsandboxed)"
			}
			r := Rejected{AgentID: ha.AgentID, Path: ha.RootDir, Reason: reason}
			rejected = append(rejected, r)
			logRejected(r, "guard: unsandboxed agent refused", "agent", "@"+ha.Handle, "reason", reason)
			if m != nil {
				s.stop(ha.AgentID, "halt")
			}
			continue
		}
		if runtime.GOOS == "windows" && ha.Sandbox && ha.Mode != "direct" && s.Cfg.requireSandbox() {
			reason := "sandboxed agents require Linux (bubblewrap); on Windows configure sandbox: false with allow_unsandboxed: true"
			r := Rejected{AgentID: ha.AgentID, Path: ha.RootDir, Reason: reason}
			rejected = append(rejected, r)
			logRejected(r, "guard: sandboxed agent refused on Windows", "agent", "@"+ha.Handle, "reason", reason)
			if m != nil {
				s.stop(ha.AgentID, "halt")
			}
			continue
		}
		var wt *Worktree
		if ha.WorktreeRepo != "" {
			realRepo, reason := CheckGrant(ha.WorktreeRepo, s.roots, s.home)
			if reason != "" {
				r := Rejected{AgentID: ha.AgentID, Path: ha.WorktreeRepo, Reason: reason}
				rejected = append(rejected, r)
				logRejected(r, "guard: worktree_repo refused", "agent", "@"+ha.Handle, "path", ha.WorktreeRepo, "reason", reason)
				if m != nil {
					s.stop(ha.AgentID, "halt")
				}
				continue
			}
			ha.WorktreeRepo = realRepo
			wtPath, branch, err := ensureWorktree(ctx, ha.WorktreeRepo, ha.Handle, s.Log)
			if err != nil {
				r := Rejected{AgentID: ha.AgentID, Path: ha.WorktreeRepo, Reason: err.Error()}
				rejected = append(rejected, r)
				logRejected(r, "guard: worktree setup failed", "agent", "@"+ha.Handle, "path", ha.WorktreeRepo, "err", err)
				if m != nil {
					s.stop(ha.AgentID, "halt")
				}
				continue
			}
			wt = &Worktree{AgentID: ha.AgentID, Path: wtPath, Branch: branch}
			ha.RootDir = wtPath
		} else if !ha.Sandbox || ha.Mode == "direct" || ha.RootDir != "" {
			realRoot, reason := CheckGrant(ha.RootDir, s.roots, s.home)
			if reason != "" {
				r := Rejected{AgentID: ha.AgentID, Path: ha.RootDir, Reason: reason}
				rejected = append(rejected, r)
				logRejected(r, "guard: root_dir refused", "agent", "@"+ha.Handle, "path", ha.RootDir, "reason", reason)
				if m != nil {
					s.stop(ha.AgentID, "halt")
				}
				continue
			}
			ha.RootDir = realRoot
		}
		// The limits are not in the key: an admin may change them (round
		// 33), and the agent takes them over without a restart.
		key := strings.Join([]string{ha.Client, ha.Model, ha.WorkModel, fmt.Sprint(ha.AllowWork), ha.PermissionMode, ha.Handle, ha.Mode, ha.RootDir, ha.WorktreeRepo, fmt.Sprint(ha.Sandbox), ha.Approvals, ha.WriteScope, ha.AgentRole}, "|")
		switch {
		case m != nil && m.key == key:
			s.mu.Lock()
			changedGrants := !slices.Equal(m.grants, grants)
			if m.conf.MaxSessionTokens != ha.MaxSessionTokens && m.agent != nil {
				m.agent.SetSessionLimit(ha.MaxSessionTokens)
			}
			m.grants, m.conf = grants, ha
			m.worktree = wt
			s.mu.Unlock()
			if changedGrants {
				s.Log.Info("guard: folder access changed", "agent", "@"+ha.Handle, "grants", len(grants))
				m.agent.StopWork()
			}
		default:
			if m != nil {
				// Restarting with a new configuration: its terminals keep running.
				s.stop(ha.AgentID, "")
			}
			s.startAgent(ctx, ha, key, grants, wt)
		}
	}
	s.mu.Lock()
	var gone []string
	for id := range s.agents {
		if !want[id] {
			gone = append(gone, id)
		}
	}
	s.version = cfg.Version
	s.lastCfg = cfg
	s.hasCfg = true
	s.lastReconcile = s.now()
	var curWT []Worktree
	for _, m := range s.agents {
		if m.worktree != nil {
			curWT = append(curWT, *m.worktree)
		}
	}
	sort.Slice(curWT, func(i, j int) bool { return curWT[i].AgentID < curWT[j].AgentID })
	changed := !slices.Equal(s.rejected, rejected) || !slices.Equal(s.worktrees, curWT)
	s.rejected = rejected
	s.worktrees = curWT
	s.mu.Unlock()
	// Gone from the config: the agent was deleted (archived, round 33).
	for _, id := range gone {
		s.stop(id, KilledArchived)
	}
	if changed || len(gone) > 0 {
		s.report(ctx)
	}
	halted := make(map[string]bool)
	// Previews only for the agents this machine accepted (round 40): the
	// server's list also holds agents refused above (an unsandboxed agent
	// with allow_unsandboxed off, a root on the deny list).
	var accepted []HostAgent
	s.mu.Lock()
	for id, m := range s.agents {
		if m.agent != nil && m.agent.IsHalted() {
			halted[id] = true
		}
	}
	for _, ha := range cfg.Agents {
		if _, ok := s.agents[ha.AgentID]; ok {
			accepted = append(accepted, ha)
		}
	}
	s.mu.Unlock()
	if s.previews != nil {
		s.previews.Reconcile(ctx, cfg.Previews, accepted, halted)
	}
	if s.terminals != nil {
		s.terminals.CheckHalted(halted)
		if len(accepted) > 0 {
			go s.terminals.DeliverPending()
		}
	}
}

// checkGrants keeps the grants that are valid on this machine.
func (s *Supervisor) checkGrants(ha HostAgent, prevRejected []Rejected, rejected *[]Rejected) []Grant {
	var out []Grant
	for _, g := range ha.Grants {
		real, reason := CheckGrant(g.Path, s.roots, s.home)
		if reason != "" {
			r := Rejected{AgentID: ha.AgentID, Path: g.Path, Reason: reason}
			*rejected = append(*rejected, r)
			if slices.Contains(prevRejected, r) {
				s.Log.Debug("guard: grant refused", "agent", "@"+ha.Handle, "path", g.Path, "reason", reason)
			} else {
				s.Log.Warn("guard: grant refused", "agent", "@"+ha.Handle, "path", g.Path, "reason", reason)
			}
			continue
		}
		out = append(out, Grant{Path: real, Mode: g.Mode, Write: g.Mode == "write"})
	}
	return out
}

// The server is not trusted with this machine's file system: a handle
// becomes a folder name and an agent id goes into a URL, so both must have
// exactly the server's documented shape.
var (
	handleRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,31}$`)
	agentIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// agentDir returns the agent's folder inside the sandbox root, or an error
// if the handle could escape it.
func (s *Supervisor) agentDir(ha HostAgent) (string, error) {
	if !handleRe.MatchString(ha.Handle) || !agentIDRe.MatchString(ha.AgentID) {
		return "", fmt.Errorf("guard: refusing agent with handle %q / id %q from the server", ha.Handle, ha.AgentID)
	}
	root := filepath.Clean(s.Cfg.SandboxDir)
	dir := filepath.Join(root, ha.Handle)
	if filepath.Dir(dir) != root {
		return "", fmt.Errorf("guard: agent folder %q escapes the sandbox", dir)
	}
	return dir, nil
}

func cleanStaleMCPConfigs(dir string) {
	matches, err := filepath.Glob(filepath.Join(dir, "mcp-*.json"))
	if err != nil {
		return
	}
	for _, f := range matches {
		_ = os.Remove(f)
	}
}

func (s *Supervisor) startProxyForRun(m *managed, agentDir string) error {
	if s.Cfg.SandboxNetwork == "open" {
		return nil
	}
	m.proxyMu.Lock()
	defer m.proxyMu.Unlock()
	if m.activeProxy != nil {
		_ = m.activeProxy.Close()
		m.activeProxy = nil
	}
	allow := append([]string{}, ClientDefaultAllow[m.conf.Client]...)
	allow = append(allow, s.Cfg.SandboxAllow...)
	sockPath := filepath.Join(agentDir, "proxy.sock")
	pr, err := StartSandboxProxy(ProxyConfig{
		Mode:      s.Cfg.SandboxNetwork,
		Allow:     allow,
		Server:    s.Cfg.Server,
		Client:    m.conf.Client,
		AgentName: m.conf.Handle,
		SockPath:  sockPath,
		Log:       s.Log,
	})
	if err != nil {
		return fmt.Errorf("guard: start sandbox proxy: %w", err)
	}
	m.activeProxy = pr
	return nil
}

func (s *Supervisor) startAgent(ctx context.Context, ha HostAgent, key string, grants []Grant, wt *Worktree) {
	if !ha.Sandbox && !s.Cfg.AllowUnsandboxed {
		s.Log.Error("guard: agent not started: unsandboxed agents are not allowed on this machine (guard.yaml allow_unsandboxed)", "agent", "@"+ha.Handle)
		return
	}
	m := &managed{key: key, grants: grants, conf: ha, worktree: wt, done: make(chan struct{})}
	runner := s.Run
	agentRunner := func(ctx context.Context, dir, name string, args []string, env []string) ([]byte, []byte, error) {
		m.proxyMu.Lock()
		pr := m.activeProxy
		m.proxyMu.Unlock()
		if pr != nil {
			defer func() {
				_ = pr.Close()
				m.proxyMu.Lock()
				m.activeProxy = nil
				m.proxyMu.Unlock()
			}()
		}
		return runner(ctx, dir, name, args, env)
	}
	newAdapter := s.NewAdapter
	if newAdapter == nil {
		factory, ok := Adapters[ha.Client]
		if !ok {
			s.Log.Error("guard: unknown client", "agent", "@"+ha.Handle, "client", ha.Client)
			return
		}
		newAdapter = func(ac AgentConfig) Adapter {
			ad := factory(ac, agentRunner)
			if cc, ok := ad.(*ClaudeCode); ok {
				cc.Token = s.login.Token // the PWA-set login, read at each run
			}
			if s.StreamRun != nil {
				switch a := ad.(type) {
				case *ClaudeCode:
					a.StreamRun = s.StreamRun
				case *Antigravity:
					a.StreamRun = s.StreamRun
				}
			}
			return ad
		}
	}
	if ha.Sandbox && s.sandbox == nil && s.Cfg.requireSandbox() && ha.Client != "claude-code" {
		// Only Claude Code can run a decision without any tools; other
		// clients would read untrusted messages with tools, unsandboxed.
		s.Log.Error("guard: agent not started: its client needs the sandbox even to decide", "agent", "@"+ha.Handle, "client", ha.Client)
		return
	}
	if ha.Sandbox && s.sandbox != nil && !s.sandbox.HasUnshareNet && s.Cfg.SandboxNetwork != "open" && ha.Client != "claude-code" {
		s.Log.Error("guard: agent not started: sandbox network isolation (--unshare-net) is not available", "agent", "@"+ha.Handle, "client", ha.Client)
		return
	}
	dir, err := s.agentDir(ha)
	if err != nil {
		s.Log.Error("guard: agent refused", "err", err)
		return
	}
	for _, d := range []string{dir, filepath.Join(dir, "work"), filepath.Join(dir, "decide")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			s.Log.Error("guard: sandbox folder", "err", err)
			return
		}
	}
	cleanStaleMCPConfigs(dir)
	_ = os.Remove(filepath.Join(dir, "agy-workspace", agyMCPFile)) // left by a crash
	ac := s.Cfg.Defaults
	ac.Name, ac.Client, ac.Model, ac.WorkModel = ha.Handle, ha.Client, ha.Model, ha.WorkModel
	ac.AllowWork, ac.PermissionMode, ac.Command = ha.AllowWork, ha.PermissionMode, s.Cfg.Commands[ha.Client]
	ac.Mode, ac.RootDir = ha.Mode, ha.RootDir
	ac.Approvals = ha.Approvals
	ac.WriteScope = ha.WriteScope
	ac.AgentRole = ha.AgentRole
	ac.MaxSessionTokens, ac.DailyTokenLimit = ha.MaxSessionTokens, ha.DailyTokenLimit
	ac.Dir = filepath.Join(dir, "decide") // decision runs: an empty folder, no tools
	if err := ac.defaults(); err != nil && ha.WriteScope != "" && ha.WriteScope != WriteScopeAll {
		// A write scope this guard cannot enforce: never run it unrestricted.
		s.Log.Error("guard: agent not started", "agent", "@"+ha.Handle, "err", err)
		return
	}

	var httpClient *http.Client
	if s.host != nil {
		httpClient = s.host.HTTP
	}
	agent := &Agent{
		Cfg:          ac,
		Client:       &Client{BaseURL: s.Cfg.Server, Tokens: &hostTokens{host: s.host, agentID: ha.AgentID}, HTTP: httpClient},
		Adapter:      newAdapter(ac),
		Log:          s.Log,
		Mode:         ha.Mode,
		RootDir:      ha.RootDir,
		StateDir:     dir,
		ExchangeDir:  s.Cfg.ExchangeDir,
		ExchangeOK:   s.exchangeOK,
		WorktreeRepo: ha.WorktreeRepo,
		HostConfigVersion: func() string {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.version
		},
		ProjectCheckout: func(projectID string) string {
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, l := range s.projectLocs {
				if l.ProjectID == projectID {
					return l.Path
				}
			}
			return ""
		},
		Sandbox:           ha.Sandbox,
		AllowWebRead:      ha.AllowWebRead,
		WebReadAllow:      s.Cfg.WebReadAllow,
		WebReadDeny:       s.Cfg.WebReadDeny,
		Roots:             s.roots,
		ClaudeLimiter:     s.claudeLimiter,
		AgyLimiter:        s.agyLimiter,
		BudgetAccountKey:  s.Cfg.BudgetAccounts[ha.Client],
		AgyWeeklySnapshot: s.agyWeeklySnapshot,
		Storage:           s.storage,
		Lang:              s.lang,
		OnStorageEvent:    s.SyncNow,
		Now:               s.Now,
		GrantsFunc: func() []Grant {
			s.mu.Lock()
			defer s.mu.Unlock()
			return slices.Clone(m.grants)
		},
		DenyFiles:        []string{s.Cfg.HostTokenFile, s.Cfg.ClaudeTokenFile},
		FileFetchLimiter: s.fileFetchLimiter,
		Terminals:        s.terminals,
		RunSlots:         s.runSlots,
		CodeGraph:        s.codegraph,
	}
	if ha.Sandbox && s.sandbox != nil && s.codegraph != nil {
		sb, cg := s.sandbox, s.codegraph
		agent.CodeGraphIndexWrap = func(repo, name string, args []string) (string, []string, []string, error) {
			return sb.IndexCommand(cg, repo, name, args)
		}
	}
	if wt != nil {
		agent.WorktreeBranch = wt.Branch
		agent.WorktreePath = wt.Path
	}
	agent.Policy = func() WorkPolicy { return s.policy(m, dir) }
	// agy logs to ~/.gemini/antigravity-cli/log; a sandboxed agent's ~/.gemini
	// is its own config copy (see clientMounts).
	if home, err := os.UserHomeDir(); err == nil {
		agent.AgyConfigDir = filepath.Join(home, ".gemini")
	}
	if ha.Sandbox && s.sandbox != nil {
		agent.AgyConfigDir = filepath.Join(dir+".config", "gemini")
		agent.AgyScope = "@" + ha.Handle
	}
	if ha.Sandbox && s.sandbox != nil {
		sb := s.sandbox
		decideDir, client := ac.Dir, ha.Client
		agent.DecideWrap = func(name string, args []string) (string, []string, []string, error) {
			if err := s.startProxyForRun(m, dir); err != nil {
				return "", nil, nil, err
			}
			a, env, err := sb.Command(client, dir, decideDir, nil, name, args)
			return sb.Bwrap, a, env, err
		}
	}
	m.agent = agent
	actx, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	s.mu.Lock()
	s.agents[ha.AgentID] = m
	s.mu.Unlock()
	go func() {
		defer close(m.done)
		for actx.Err() == nil {
			if err := agent.Run(actx); err != nil {
				s.Log.Warn("guard: agent loop", "agent", "@"+ha.Handle, "err", err)
			}
			_ = sleep(actx, 30*time.Second)
		}
	}()
}

// policy decides a work run's folders from the agent's checked grants.
func (s *Supervisor) policy(m *managed, agentDir string) WorkPolicy {
	s.mu.Lock()
	grants := slices.Clone(m.grants)
	conf := m.conf
	fresh := time.Since(s.lastOK) < configMaxAge
	s.mu.Unlock()
	switch {
	case !conf.AllowWork:
		return WorkPolicy{Reason: "I can only chat here; ask a human to run this task."}
	case !fresh:
		return WorkPolicy{Reason: "I cannot confirm my folder access with the server right now; try again later."}
	case conf.Sandbox && s.sandbox == nil && s.Cfg.requireSandbox():
		if runtime.GOOS == "windows" {
			return WorkPolicy{Reason: "Work is disabled on my machine: sandbox (bwrap) is Linux-only; use an unsandboxed agent on Windows."}
		}
		return WorkPolicy{Reason: "Work is disabled on my machine: no sandbox (bwrap) is available there."}
	case conf.Sandbox && s.sandbox != nil && !s.sandbox.HasUnshareNet && s.Cfg.SandboxNetwork != "open":
		return WorkPolicy{Reason: "Work is disabled on my machine: sandbox network isolation (--unshare-net) is not available (update bubblewrap or set sandbox_network: open)."}
	}
	// Re-check every grant now: a run with write access could have swapped a
	// granted subfolder for a symlink since the config arrived.
	var ok []Grant
	for _, g := range grants {
		if real, reason := CheckGrant(g.Path, s.roots, s.home); reason == "" && samePath(real, g.Path) {
			ok = append(ok, g)
		} else {
			s.Log.Warn("guard: grant dropped for this run", "agent", "@"+conf.Handle, "path", g.Path, "reason", reason)
		}
	}
	grants = ok
	work := filepath.Join(agentDir, "work")
	if m.worktree != nil {
		work = m.worktree.Path
		grants = append([]Grant{{Path: m.worktree.Path, Mode: "write", Write: true}}, grants...)
	} else {
		for _, g := range grants { // prefer a writable folder, then a readable one
			if g.Write {
				work = g.Path
				break
			}
		}
		if work == filepath.Join(agentDir, "work") && len(grants) > 0 {
			work = grants[0].Path
		}
	}
	var add []string
	for _, g := range grants {
		if g.Path != work {
			add = append(add, g.Path)
		}
	}
	p := WorkPolicy{
		Allowed:      true,
		Dir:          work,
		AddDirs:      add,
		Grants:       grants,
		AgentDir:     agentDir,
		AllowWebRead: conf.Sandbox && conf.AllowWebRead && s.Cfg.SandboxNetwork != "open",
		AllowPlanner: conf.Sandbox && s.Cfg.SandboxNetwork != "open",
	}
	// CodeGraph (round 39): in a writable working folder only. Its server
	// cannot open an index in a read-only folder (it writes a lock file
	// next to the database), so read-only grants are not indexed for it.
	if cg := s.codegraph; cg != nil && (!conf.Sandbox || s.sandbox != nil) {
		for _, g := range grants {
			if g.Write {
				p.IndexRepos = append(p.IndexRepos, g.Path)
				if g.Path == work {
					p.CodeGraph = true
				}
			}
		}
		if conf.Sandbox {
			sb := s.sandbox
			p.IndexWrap = func(repo, name string, args []string) (string, []string, []string, error) {
				return sb.IndexCommand(cg, repo, name, args)
			}
		}
	}
	// Sandboxed agents may read and write their folders but not run
	// commands (decision, 2026-10-15); full-access agents run as in a terminal.
	p.NoExec = conf.Sandbox
	if conf.Sandbox && s.sandbox != nil {
		sb, client := s.sandbox, conf.Client
		allowWebRead := conf.AllowWebRead
		var cg *CodeGraph
		if p.CodeGraph {
			cg = s.codegraph
		}
		p.Wrap = func(name string, args []string) (string, []string, []string, error) {
			if err := s.startProxyForRun(m, agentDir); err != nil {
				return "", nil, nil, err
			}
			a, env, err := sb.CommandWithOptions(client, agentDir, work, grants, name, args, SandboxOptions{
				AllowWebRead: allowWebRead,
				AllowPlanner: true,
				CodeGraph:    cg,
			})
			return sb.Bwrap, a, env, err
		}
	}
	return p
}

// KilledArchived marks terminals ended because their agent was deleted.
const KilledArchived = "archived"

// stop ends an agent's runs. killedBy, if set, also kills its terminals
// with that reason ("halt", "archived"); empty keeps them (a restart).
func (s *Supervisor) stop(agentID, killedBy string) {
	s.mu.Lock()
	m := s.agents[agentID]
	delete(s.agents, agentID)
	s.mu.Unlock()
	if m == nil {
		return
	}
	m.proxyMu.Lock()
	if m.activeProxy != nil {
		_ = m.activeProxy.Close()
		m.activeProxy = nil
	}
	m.proxyMu.Unlock()
	m.cancel()
	<-m.done
	if s.terminals != nil && killedBy != "" {
		s.terminals.KillAllForHandle(m.conf.Handle, killedBy)
	}
	s.Log.Info("guard: agent stopped", "agent", "@"+m.conf.Handle, "reason", killedBy)
}

func (s *Supervisor) stopAll() {
	s.mu.Lock()
	var ids []string
	for id := range s.agents {
		ids = append(ids, id)
	}
	s.version = ""
	s.mu.Unlock()
	for _, id := range ids {
		s.stop(id, "halt")
	}
	if s.previews != nil {
		s.previews.StopAll(context.Background())
	}
	if s.terminals != nil {
		s.terminals.KillAll("halt")
	}
	if s.mcpMgr != nil {
		s.mcpMgr.StopAll()
	}
}

// WakeAll wakes all managed agents immediately.
func (s *Supervisor) WakeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.agents {
		if m.agent != nil {
			m.agent.Wake()
		}
	}
}

func (s *Supervisor) handleTerminalStart(meta *TerminalMeta) {
	if meta == nil {
		return
	}
	s.Log.Info("guard: terminal started", "agent", "@"+meta.Handle, "name", meta.Name, "command", Redact(textutil.Fit(meta.Command, 120)), "cwd", meta.Cwd)

	s.mu.Lock()
	var client *Client
	for _, m := range s.agents {
		if m.conf.AgentID == meta.AgentID || cleanHandle(m.conf.Handle) == meta.Handle {
			if m.agent != nil {
				client = m.agent.Client
			}
			break
		}
	}
	s.mu.Unlock()

	if client == nil {
		s.Log.Warn("guard: terminal started but agent client not found", "agent_id", meta.AgentID, "name", meta.Name)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := HandleTerminalStart(ctx, client, meta); err != nil {
		s.Log.Warn("guard: handle terminal start failed", "agent_id", meta.AgentID, "name", meta.Name, "err", err)
	}
}

func (s *Supervisor) logTerminalFinishFailure(meta *TerminalMeta, reason, msg string, args ...any) {
	key := meta.Handle + "/" + meta.Name
	warn := terminalFinishWarn{startedAt: meta.StartedAt, reason: reason}
	s.mu.Lock()
	if s.terminalFinishWarned == nil {
		s.terminalFinishWarned = make(map[string]terminalFinishWarn)
	}
	prev, seen := s.terminalFinishWarned[key]
	repeat := seen && prev.startedAt.Equal(warn.startedAt) && prev.reason == warn.reason
	if !repeat {
		s.terminalFinishWarned[key] = warn
	}
	s.mu.Unlock()
	if s.Log == nil {
		return
	}
	if repeat {
		s.Log.Debug(msg, args...)
	} else {
		s.Log.Warn(msg, args...)
	}
}

func (s *Supervisor) clearTerminalFinishWarning(meta *TerminalMeta) {
	key := meta.Handle + "/" + meta.Name
	s.mu.Lock()
	delete(s.terminalFinishWarned, key)
	s.mu.Unlock()
}

func (s *Supervisor) handleTerminalFinish(meta *TerminalMeta) error {
	if meta == nil {
		return nil
	}

	s.mu.Lock()
	var client *Client
	for _, m := range s.agents {
		if (meta.AgentID != "" && m.conf.AgentID == meta.AgentID) || cleanHandle(m.conf.Handle) == meta.Handle {
			if m.agent != nil {
				client = m.agent.Client
			}
			break
		}
	}
	s.mu.Unlock()

	if client == nil {
		s.logTerminalFinishFailure(meta, "no_client", "guard: terminal finished but agent client not found; will retry", "agent", "@"+meta.Handle, "agent_id", meta.AgentID, "name", meta.Name)
		return errors.New("agent client not found")
	}

	dur := meta.Duration(s.now())
	if meta.KilledBy != "" {
		s.Log.Info("guard: terminal killed", "agent", "@"+meta.Handle, "name", meta.Name, "killed_by", meta.KilledBy, "duration", dur)
	} else {
		exitCode := -1
		if meta.ExitCode != nil {
			exitCode = *meta.ExitCode
		}
		s.Log.Info("guard: terminal finished", "agent", "@"+meta.Handle, "name", meta.Name, "exit_code", exitCode, "duration", dur)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := HandleTerminalFinish(ctx, s.lang.Get(), client, s.terminals, meta); err != nil {
		s.logTerminalFinishFailure(meta, err.Error(), "guard: handle terminal finish failed; will retry", "agent", "@"+meta.Handle, "agent_id", meta.AgentID, "name", meta.Name, "err", err)
		return err
	}
	s.clearTerminalFinishWarning(meta)
	return nil
}

// report tells the server what this machine has.
func (s *Supervisor) report(ctx context.Context) {
	r := HostReport{GuardVersion: Version, OS: runtime.GOOS + "/" + runtime.GOARCH, Roots: s.roots, Clients: []ReportClient{}}
	for _, name := range AdapterNames() {
		bin := s.Cfg.Commands[name]
		if bin == "" {
			bin = defaultCommands[name]
		}
		if v, ok := clientVersion(ctx, bin); ok {
			r.Clients = append(r.Clients, ReportClient{Name: name, Version: v})
		}
	}
	if s.sandbox != nil {
		r.Sandbox = s.sandbox.Version
	}
	if s.claudeLimiter != nil {
		r.ClaudeLimits = s.claudeLimiter.ReportLimits()
	}
	if s.agyLimiter != nil {
		r.AgyLimits = s.agyLimiter.Report()
	}
	if s.storage.Full() {
		r.StoragePaused = true
	}
	s.mu.Lock()
	r.AgyUsage = s.agyUsage
	if !s.doctorAt.IsZero() {
		at := s.doctorAt
		r.Doctor, r.DoctorCheckedAt = s.doctor, &at
	}
	if !s.usageCheckedAt.IsZero() {
		at := s.usageCheckedAt
		r.UsageCheckedAt = &at
	}
	r.BudgetAccounts = s.buildBudgetAccountsLocked(r.ClaudeLimits)
	s.mu.Unlock()
	r.Codegraph = s.codegraph.Report()
	if s.Cfg.LocalMCP.Enabled {
		r.LocalMCP = "enabled"
	} else {
		r.LocalMCP = "disabled"
	}
	if s.Cfg.LocalMCP.AllowCustomUploads && !s.Cfg.LocalMCP.SharedHosted {
		r.CustomMCP = "enabled"
	} else {
		r.CustomMCP = "disabled"
	}
	r.SharedHosted = s.Cfg.LocalMCP.SharedHosted
	if s.mcpMgr != nil {
		r.MCPServers = s.mcpMgr.Report()
	}
	r.AllowUnsandboxed = s.Cfg.AllowUnsandboxed
	r.ExchangeDir = s.Cfg.ExchangeDir
	r.ExchangeOK = s.exchangeOK
	if s.login != nil {
		r.ClaudeLoginConfigured = s.login.Path != ""
		r.ClaudeLoginSetAt = s.login.SetAt()
	}
	s.mu.Lock()
	r.Rejected = append([]Rejected{}, s.rejected...)
	r.Worktrees = append([]Worktree{}, s.worktrees...)
	s.mu.Unlock()
	if s.host == nil {
		return
	}
	if err := s.host.Report(ctx, r); err != nil {
		if ctx.Err() == nil {
			s.Log.Warn("guard: report failed", "err", err)
		}
		return
	}
	s.mu.Lock()
	s.reported = time.Now()
	s.mu.Unlock()
}

func (s *Supervisor) agyWeeklySnapshot(model string) (float64, time.Time, bool) {
	s.mu.Lock()
	groups := slices.Clone(s.agyUsage)
	s.mu.Unlock()
	if len(groups) == 0 {
		return 0, time.Time{}, false
	}
	m := strings.ToLower(strings.TrimSpace(model))
	var bestPct float64
	var bestReset time.Time
	matched := false
	for _, g := range groups {
		if g.Weekly == nil {
			continue
		}
		if m != "" && g.Models != nil && strings.Contains(strings.ToLower(*g.Models), m) {
			matched = true
			pct := min(max((1-float64(g.Weekly.Remaining))*100, 0), 100)
			if pct >= bestPct {
				bestPct = pct
				if g.Weekly.ResetsAt != nil {
					bestReset = *g.Weekly.ResetsAt
				}
			}
		}
	}
	if !matched {
		for _, g := range groups {
			if g.Weekly == nil {
				continue
			}
			matched = true
			pct := min(max((1-float64(g.Weekly.Remaining))*100, 0), 100)
			if pct >= bestPct {
				bestPct = pct
				if g.Weekly.ResetsAt != nil {
					bestReset = *g.Weekly.ResetsAt
				}
			}
		}
	}
	return bestPct, bestReset, matched
}

func (s *Supervisor) buildBudgetAccountsLocked(cl *apispec.ClaudeLimits) []apispec.HostBudgetAccount {
	var out []apispec.HostBudgetAccount
	if k := strings.TrimSpace(s.Cfg.BudgetAccounts["claude-code"]); k != "" && cl != nil {
		label := k
		ba := apispec.HostBudgetAccount{
			AccountKey: k,
			Client:     "claude-code",
			Label:      &label,
			WarnPct:    cl.RateLimitWarn,
			ReservePct: cl.RateLimitReserve,
			Paused:     cl.Paused,
		}
		if cl.FiveHour != nil {
			u := float64(cl.FiveHour.Utilization)
			ba.FiveHourUtilization = &u
			ba.FiveHourResetsAt = cl.FiveHour.ResetsAt
		}
		if cl.SevenDay != nil {
			u := float64(cl.SevenDay.Utilization)
			ba.SevenDayUtilization = &u
			ba.SevenDayResetsAt = cl.SevenDay.ResetsAt
		}
		out = append(out, ba)
	}
	if k := strings.TrimSpace(s.Cfg.BudgetAccounts["antigravity"]); k != "" && len(s.agyUsage) > 0 {
		label := k
		ba := apispec.HostBudgetAccount{
			AccountKey: k,
			Client:     "antigravity",
			Label:      &label,
		}
		var fhMax, sdMax float64
		var fhSet, sdSet bool
		for _, g := range s.agyUsage {
			if g.FiveHour != nil {
				fhSet = true
				u := min(max(1-float64(g.FiveHour.Remaining), 0), 1)
				if u >= fhMax {
					fhMax = u
					ba.FiveHourResetsAt = g.FiveHour.ResetsAt
				}
			}
			if g.Weekly != nil {
				sdSet = true
				u := min(max(1-float64(g.Weekly.Remaining), 0), 1)
				if u >= sdMax {
					sdMax = u
					ba.SevenDayResetsAt = g.Weekly.ResetsAt
				}
			}
		}
		if fhSet {
			ba.FiveHourUtilization = &fhMax
		}
		if sdSet {
			ba.SevenDayUtilization = &sdMax
		}
		out = append(out, ba)
	}
	return out
}

var defaultCommands = map[string]string{"claude-code": "claude", "antigravity": "agy"}

func clientVersion(ctx context.Context, bin string) (string, bool) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return "", true
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return textutil.Fit(line, 60), true
}

// hostTokens supplies an assigned agent's short-lived token, renewing it
// well before it expires.
type hostTokens struct {
	host    *Client
	agentID string

	mu    sync.Mutex
	token string
	exp   time.Time
}

func (t *hostTokens) Token(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.token != "" && time.Until(t.exp) > 10*time.Minute {
		return t.token, nil
	}
	tok, exp, err := t.host.AgentToken(ctx, t.agentID)
	if err != nil {
		return "", err
	}
	t.token, t.exp = tok, exp
	return tok, nil
}

func (t *hostTokens) Invalidate() {
	t.mu.Lock()
	t.token = ""
	t.mu.Unlock()
}

// bindable tries a preview port on host (nil: free): a port another program
// holds (another guard on this machine, a developer's server) is skipped
// instead of failing in docker compose; a host that is not this machine's
// fails the allocation with its own error (PortPool.Allocate).
func bindable(host string) func(port int) error {
	return func(port int) error {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return err
		}
		return l.Close()
	}
}
