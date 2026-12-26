// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
)

// Local stdio MCP server manager on the guard (#106): one long-lived process
// per configured connector, reconciled against HostConfig.MCPServers.

const (
	mcpStateBuilding    = "building"
	mcpStateStarting    = "starting"
	mcpStateRunning     = "running"
	mcpStateBuildFailed = "build_failed"
	mcpStateCrashed     = "crashed"
	mcpStateRefused     = "refused"

	mcpMaxStderrLines      = 50
	mcpMaxRestarts         = 5
	mcpRestartWindow       = 10 * time.Minute
	defaultMCPBuildTimeout = 5 * time.Minute
	// Node 24 reserves about 570 MB of address space at start (V8's code
	// range), and prlimit --data counts it: at 512 no Node project started.
	defaultMCPMemoryLimitMB = 1024
)

// MCPManagerConfig wires MCPManager into Supervisor (or unit tests).
type MCPManagerConfig struct {
	Enabled            bool
	AllowCustomUploads bool
	SharedHosted       bool
	AllowUnsandboxed   bool
	Sandbox            *Sandbox
	StateDir           string
	BuildTimeout       time.Duration
	MemoryLimitMB      int
	FetchSecrets       func(ctx context.Context, connectorID string) (map[string]string, error)
	FetchArchive       func(ctx context.Context, connectorID string, version int) ([]byte, error)
	OnChange           func()
	Log                *slog.Logger
	Now                func() time.Time
	Backoff            func(attempt int) time.Duration
}

// MCPManager reconciles and supervises local stdio MCP server processes.
type MCPManager struct {
	cfg       MCPManagerConfig
	mu        sync.Mutex
	servers   map[string]*managedMCP
	limitWarn sync.Once
}

type managedMCP struct {
	spec          HostMCPServer
	cancel        context.CancelFunc
	done          chan struct{}
	mu            sync.Mutex
	state         string
	lastErr       string
	sess          *mcp.ClientSession
	stderr        []string
	buildOutput   []string
	activeVersion int
	secrets       []string
	restarts      []time.Time
}

// NewMCPManager creates a manager for local stdio MCP servers.
func NewMCPManager(cfg MCPManagerConfig) *MCPManager {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.BuildTimeout <= 0 {
		cfg.BuildTimeout = defaultMCPBuildTimeout
	}
	if cfg.MemoryLimitMB <= 0 {
		cfg.MemoryLimitMB = defaultMCPMemoryLimitMB
	}
	if cfg.Backoff == nil {
		cfg.Backoff = func(attempt int) time.Duration {
			d := time.Second << min(attempt, 5)
			if d > 30*time.Second {
				return 30 * time.Second
			}
			return d
		}
	}
	return &MCPManager{
		cfg:     cfg,
		servers: map[string]*managedMCP{},
	}
}

// Reconcile brings running stdio MCP processes in line with specs: starts new
// ones, stops removed ones, and restarts any whose revision changed.
func (m *MCPManager) Reconcile(ctx context.Context, specs []HostMCPServer) {
	want := make(map[string]HostMCPServer, len(specs))
	for _, s := range specs {
		want[s.ConnectorID] = s
	}

	var toStop []*managedMCP
	var toDeleteDirs []string
	var toStart []*managedMCP
	changed := false

	m.mu.Lock()
	for id, cur := range m.servers {
		next, ok := want[id]
		if !ok || cur.spec.Revision != next.Revision {
			delete(m.servers, id)
			toStop = append(toStop, cur)
			if !ok {
				toDeleteDirs = append(toDeleteDirs, id)
			}
			changed = true
		}
	}
	for id, spec := range want {
		if _, ok := m.servers[id]; ok {
			continue
		}
		changed = true
		initVer := 0
		if spec.Project != nil {
			initVer = spec.Project.Version
		}
		if reason := m.refusalReason(spec); reason != "" {
			m.servers[id] = &managedMCP{spec: spec, state: mcpStateRefused, lastErr: reason, activeVersion: initVer}
			continue
		}
		sctx, cancel := context.WithCancel(ctx)
		inst := &managedMCP{
			spec:          spec,
			cancel:        cancel,
			done:          make(chan struct{}),
			state:         mcpStateStarting,
			activeVersion: initVer,
		}
		m.servers[id] = inst
		toStart = append(toStart, inst)
		go m.supervise(sctx, inst)
	}
	m.mu.Unlock()

	for _, cur := range toStop {
		stopManagedMCP(cur)
	}
	for _, id := range toDeleteDirs {
		if dir := m.projectBaseDir(id); dir != "" {
			_ = os.RemoveAll(dir)
		}
	}
	if changed && len(toStart) == 0 {
		m.notifyChange()
	}
}

// StopAll terminates every running stdio MCP server and waits for exit.
func (m *MCPManager) StopAll() {
	m.mu.Lock()
	list := make([]*managedMCP, 0, len(m.servers))
	for id, cur := range m.servers {
		list = append(list, cur)
		delete(m.servers, id)
	}
	m.mu.Unlock()
	for _, cur := range list {
		stopManagedMCP(cur)
	}
}

func stopManagedMCP(inst *managedMCP) {
	if inst.cancel != nil {
		inst.cancel()
	}
	inst.mu.Lock()
	sess := inst.sess
	inst.sess = nil
	inst.mu.Unlock()
	if sess != nil {
		_ = sess.Close()
	}
	if inst.done != nil {
		<-inst.done
	}
}

func (m *MCPManager) refusalReason(spec HostMCPServer) string {
	if !m.cfg.Enabled {
		return "local_mcp is disabled in guard.yaml"
	}
	if spec.Project != nil {
		if m.cfg.SharedHosted {
			return "custom MCP server uploads are not available on a shared hosted machine"
		}
		if !m.cfg.AllowCustomUploads {
			return "custom MCP uploads require local_mcp.allow_custom_uploads: true in guard.yaml"
		}
	}
	if spec.Sandbox {
		if m.cfg.Sandbox == nil || runtime.GOOS == "windows" {
			return "sandbox requested but bubblewrap is not available on this machine"
		}
		return ""
	}
	if !m.cfg.AllowUnsandboxed {
		return "unsandboxed local MCP servers require allow_unsandboxed: true in guard.yaml"
	}
	return ""
}

func (m *MCPManager) projectBaseDir(connectorID string) string {
	if m.cfg.StateDir == "" || connectorID == "" || strings.ContainsAny(connectorID, `/\`) || strings.Contains(connectorID, "..") {
		return ""
	}
	return filepath.Join(m.cfg.StateDir, "projects", connectorID)
}

func (m *MCPManager) projectVersionDir(connectorID string, version int) string {
	base := m.projectBaseDir(connectorID)
	if base == "" || version <= 0 {
		return ""
	}
	return filepath.Join(base, fmt.Sprintf("v%d", version))
}

// Report returns the status and redacted stderr/build tail of every
// configured stdio MCP server.
func (m *MCPManager) Report() []MCPServerReport {
	m.mu.Lock()
	list := make([]*managedMCP, 0, len(m.servers))
	for _, inst := range m.servers {
		list = append(list, inst)
	}
	m.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].spec.ConnectorID < list[j].spec.ConnectorID })
	out := make([]MCPServerReport, 0, len(list))
	for _, inst := range list {
		inst.mu.Lock()
		rep := MCPServerReport{
			ConnectorID:   inst.spec.ConnectorID,
			State:         inst.state,
			Error:         inst.lastErr,
			Stderr:        append([]string{}, inst.stderr...),
			ActiveVersion: inst.activeVersion,
			BuildOutput:   append([]string{}, inst.buildOutput...),
		}
		inst.mu.Unlock()
		out = append(out, rep)
	}
	return out
}

func (inst *managedMCP) appendBuildLine(line string) {
	inst.mu.Lock()
	redacted := redactSecrets(line, inst.secrets)
	inst.buildOutput = append(inst.buildOutput, redacted)
	if len(inst.buildOutput) > mcpMaxBuildLines {
		inst.buildOutput = inst.buildOutput[len(inst.buildOutput)-mcpMaxBuildLines:]
	}
	inst.mu.Unlock()
}

func (m *MCPManager) prepareProject(ctx context.Context, inst *managedMCP) (string, error) {
	proj := inst.spec.Project
	verDir := m.projectVersionDir(inst.spec.ConnectorID, proj.Version)
	if verDir == "" {
		return "", errors.New("state_dir is not configured for custom MCP projects")
	}
	markerPath := filepath.Join(verDir, ".colonyhall-built")
	markerWant := fmt.Sprintf("%d|%s|%s|%s|%s|%s", proj.Version, proj.SourceKind, proj.ArchiveSHA256, proj.GitURL, proj.InstallCommand, proj.BuildCommand)
	if existing, err := os.ReadFile(markerPath); err == nil && string(existing) == markerWant {
		return verDir, nil
	}

	inst.mu.Lock()
	inst.state = mcpStateBuilding
	inst.lastErr = ""
	inst.buildOutput = nil
	inst.activeVersion = proj.Version
	inst.mu.Unlock()
	m.notifyChange()

	buildCtx, cancel := context.WithTimeout(ctx, m.cfg.BuildTimeout)
	defer cancel()

	tmpDir := verDir + ".tmp"
	_ = os.RemoveAll(tmpDir)
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return "", fmt.Errorf("create build dir: %w", err)
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	tmpHome := m.projectHome(inst.spec.ConnectorID)
	_ = os.MkdirAll(tmpHome, 0o700)
	// Build environment never includes guard tokens or runtime secret_env.
	buildEnv := cleanProjectEnv(inst.spec.Env, tmpHome)

	switch proj.SourceKind {
	case "archive":
		if m.cfg.FetchArchive == nil {
			return "", errors.New("archive download is not configured")
		}
		inst.appendBuildLine(fmt.Sprintf("Downloading archive for version %d...", proj.Version))
		raw, err := m.cfg.FetchArchive(buildCtx, inst.spec.ConnectorID, proj.Version)
		if err != nil {
			return "", fmt.Errorf("download archive: %w", err)
		}
		inst.appendBuildLine("Validating and extracting archive...")
		if err := extractArchiveSafely(raw, proj.ArchiveSHA256, proj.ArchiveFormat, tmpDir); err != nil {
			return "", fmt.Errorf("extract archive: %w", err)
		}
	case "git":
		inst.appendBuildLine(fmt.Sprintf("Cloning %s...", proj.GitURL))
		if err := cloneGitProject(buildCtx, proj.GitURL, proj.GitRef, tmpDir, buildEnv, inst.appendBuildLine); err != nil {
			return "", fmt.Errorf("git clone: %w", err)
		}
	default:
		return "", fmt.Errorf("unsupported source kind %q", proj.SourceKind)
	}

	if proj.InstallCommand != "" {
		inst.appendBuildLine("$ " + proj.InstallCommand)
		if err := m.runBuildStep(buildCtx, inst, tmpDir, tmpHome, proj.InstallCommand, buildEnv); err != nil {
			return "", fmt.Errorf("install command failed: %w", err)
		}
	}
	if proj.BuildCommand != "" {
		inst.appendBuildLine("$ " + proj.BuildCommand)
		if err := m.runBuildStep(buildCtx, inst, tmpDir, tmpHome, proj.BuildCommand, buildEnv); err != nil {
			return "", fmt.Errorf("build command failed: %w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(tmpDir, ".colonyhall-built"), []byte(markerWant), 0o600); err != nil {
		return "", err
	}
	_ = os.RemoveAll(verDir)
	if err := os.Rename(tmpDir, verDir); err != nil {
		return "", fmt.Errorf("finalize version dir: %w", err)
	}
	cleanupTmp = false
	inst.appendBuildLine(fmt.Sprintf("Version %d ready.", proj.Version))
	m.notifyChange()
	return verDir, nil
}

func (m *MCPManager) notifyChange() {
	if m.cfg.OnChange != nil {
		m.cfg.OnChange()
	}
}

func (m *MCPManager) supervise(ctx context.Context, inst *managedMCP) {
	defer close(inst.done)
	var projectDir string
	if inst.spec.Project != nil {
		var err error
		projectDir, err = m.prepareProject(ctx, inst)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			m.cfg.Log.Warn("guard: custom MCP project build failed", "slug", inst.spec.Slug, "version", inst.spec.Project.Version, "err", err)
			inst.setState(mcpStateBuildFailed, err.Error())
			m.notifyChange()
			return
		}
	}
	attempt := 0
	for ctx.Err() == nil {
		inst.setState(mcpStateStarting, "")
		m.notifyChange()

		sess, proxy, err := m.startProcess(ctx, inst, projectDir)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			m.cfg.Log.Warn("guard: local MCP server failed to start", "slug", inst.spec.Slug, "err", err)
			if !m.recordCrashAndWait(ctx, inst, err.Error(), attempt) {
				return
			}
			attempt++
			continue
		}

		inst.mu.Lock()
		inst.sess = sess
		inst.state = mcpStateRunning
		inst.lastErr = ""
		inst.mu.Unlock()
		attempt = 0
		m.notifyChange()

		waitErr := sess.Wait()
		inst.mu.Lock()
		if inst.sess == sess {
			inst.sess = nil
		}
		inst.mu.Unlock()
		_ = sess.Close()
		if proxy != nil {
			_ = proxy.Close()
		}
		if ctx.Err() != nil {
			return
		}
		reason := "process exited"
		if waitErr != nil {
			reason = waitErr.Error()
		}
		m.cfg.Log.Warn("guard: local MCP server crashed", "slug", inst.spec.Slug, "err", reason)
		if !m.recordCrashAndWait(ctx, inst, reason, attempt) {
			return
		}
		attempt++
	}
}

// recordCrashAndWait enforces at most mcpMaxRestarts restarts within
// mcpRestartWindow (5 in 10 minutes), transitioning to "crashed" once hit.
func (m *MCPManager) recordCrashAndWait(ctx context.Context, inst *managedMCP, errMsg string, attempt int) bool {
	now := m.cfg.Now()
	cutoff := now.Add(-mcpRestartWindow)
	inst.mu.Lock()
	kept := inst.restarts[:0]
	for _, ts := range inst.restarts {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	inst.restarts = kept
	if len(inst.restarts) >= mcpMaxRestarts {
		inst.state = mcpStateCrashed
		inst.lastErr = redactSecrets(errMsg, inst.secrets)
		inst.mu.Unlock()
		m.notifyChange()
		return false
	}
	inst.restarts = append(inst.restarts, now)
	inst.state = mcpStateStarting
	inst.lastErr = redactSecrets(errMsg, inst.secrets)
	inst.mu.Unlock()
	m.notifyChange()

	d := m.cfg.Backoff(attempt)
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (inst *managedMCP) setState(state, errMsg string) {
	inst.mu.Lock()
	inst.state = state
	inst.lastErr = redactSecrets(errMsg, inst.secrets)
	inst.mu.Unlock()
}

func (m *MCPManager) startProcess(ctx context.Context, inst *managedMCP, projectDir string) (*mcp.ClientSession, *SandboxProxy, error) {
	spec := inst.spec
	secretEnv := map[string]string{}
	if len(spec.SecretEnvKeys) > 0 && m.cfg.FetchSecrets != nil {
		s, err := m.cfg.FetchSecrets(ctx, spec.ConnectorID)
		if err != nil {
			return nil, nil, fmt.Errorf("fetch secrets: %w", err)
		}
		secretEnv = s
	}

	// Build clean environment: ONLY the server's own plain env + secret env
	// (plus minimal PATH/HOME for custom projects). Never inherit the guard's
	// environment (host token, agent tokens, Claude login, or other connectors' secrets).
	merged := make(map[string]string, len(spec.Env)+len(secretEnv)+4)
	if projectDir != "" {
		if p := os.Getenv("PATH"); p != "" {
			merged["PATH"] = p
		}
		if runtime.GOOS == "windows" {
			if sr := os.Getenv("SystemRoot"); sr != "" {
				merged["SystemRoot"] = sr
			}
			if cs := os.Getenv("COMSPEC"); cs != "" {
				merged["COMSPEC"] = cs
			}
		}
		tmpHome := m.projectHome(spec.ConnectorID)
		_ = os.MkdirAll(tmpHome, 0o700)
		merged["HOME"] = tmpHome
		merged["TMPDIR"] = tmpHome
	}
	for k, v := range spec.Env {
		merged[k] = v
	}
	secretVals := make([]string, 0, len(secretEnv))
	for k, v := range secretEnv {
		merged[k] = v
		if v != "" {
			secretVals = append(secretVals, v)
		}
	}
	sort.Slice(secretVals, func(i, j int) bool { return len(secretVals[i]) > len(secretVals[j]) })
	inst.mu.Lock()
	inst.secrets = secretVals
	inst.mu.Unlock()

	envSlice := make([]string, 0, len(merged))
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		envSlice = append(envSlice, k+"="+merged[k])
	}

	command := spec.Command
	args := spec.Args
	if spec.Project != nil && spec.Project.StartCommand != "" {
		command = spec.Project.StartCommand
		args = spec.Project.StartArgs
	}
	cmdPath := command
	if resolved, err := exec.LookPath(command); err == nil {
		cmdPath = resolved
	}

	var cmd *exec.Cmd
	var proxy *SandboxProxy
	if spec.Sandbox {
		var err error
		cmd, proxy, err = m.buildSandboxedCommand(ctx, spec, cmdPath, args, envSlice, projectDir)
		if err != nil {
			return nil, nil, err
		}
	} else {
		exe, exeArgs := cmdPath, args
		if projectDir != "" {
			exe, exeArgs = m.limited(exe, exeArgs, m.cfg.MemoryLimitMB, 0)
		}
		cmd = exec.CommandContext(ctx, exe, exeArgs...)
		if projectDir != "" {
			cmd.Dir = projectDir
		}
		// Explicitly non-nil slice so Go's exec never inherits os.Environ().
		cmd.Env = envSlice
	}

	pr, pw := io.Pipe()
	cmd.Stderr = pw
	go inst.collectStderr(pr)

	client := mcp.NewClient(&mcp.Implementation{Name: "colonyhall-guard", Version: Version}, nil)
	connCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	sess, err := client.Connect(connCtx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		_ = pw.Close()
		if proxy != nil {
			_ = proxy.Close()
		}
		if spec.Sandbox && isNotFoundErr(err) {
			return nil, nil, fmt.Errorf("%w (the sandbox only exposes /usr, /bin, /lib*, /opt, /etc with a temporary $HOME; install the command system-wide or turn off the sandbox)", err)
		}
		return nil, nil, err
	}
	go func() {
		<-ctx.Done()
		_ = pw.Close()
	}()
	return sess, proxy, nil
}

func isNotFoundErr(err error) bool {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such file") || strings.Contains(msg, "not found")
}

func (m *MCPManager) buildSandboxedCommand(ctx context.Context, spec HostMCPServer, cmdPath string, cmdArgs []string, envSlice []string, projectDir string) (*exec.Cmd, *SandboxProxy, error) {
	sb := m.cfg.Sandbox
	if sb == nil || runtime.GOOS == "windows" {
		return nil, nil, errors.New("bubblewrap sandbox is not available on this machine")
	}
	if sb.Home != "" {
		home := filepath.Clean(sb.Home)
		cleanCmd := filepath.Clean(cmdPath)
		inProject := projectDir != "" && strings.HasPrefix(cleanCmd, filepath.Clean(projectDir)+string(filepath.Separator))
		if !inProject && (cleanCmd == home || strings.HasPrefix(cleanCmd, home+string(filepath.Separator))) {
			return nil, nil, fmt.Errorf("sandboxed command %q is inside the home directory; the sandbox only exposes /usr, /bin, /lib*, /opt, /etc with a temporary $HOME — install the command system-wide or turn off the sandbox", cmdPath)
		}
	}
	s := sandboxSpec{
		connectorID: spec.ConnectorID,
		cmdPath:     cmdPath,
		args:        cmdArgs,
		env:         envSlice,
		network:     spec.Network,
		proxySock:   "proxy.sock",
	}
	if projectDir != "" {
		// A custom project: its code read-only, a writable temporary home
		// (HOME/TMPDIR point there), and the memory limit.
		s.roDirs = []string{projectDir}
		s.rwDirs = []string{m.projectHome(spec.ConnectorID)}
		s.chdir = projectDir
		s.memMB = m.cfg.MemoryLimitMB
	}
	return m.sandboxCommand(ctx, s)
}

// sandboxSpec is one bubblewrap run: a local MCP server, or an install or
// build step of a custom project (#107).
type sandboxSpec struct {
	connectorID string
	cmdPath     string
	args        []string
	env         []string
	network     []string // host:port reachable through the filtered proxy
	roDirs      []string // bound read-only at the same path
	rwDirs      []string // bound writable at the same path
	chdir       string
	proxySock   string // socket file name in the connector's state folder
	memMB       int    // data segment limit, 0: none
	cpuSec      int    // CPU time limit, 0: none
}

// sandboxCommand builds the bwrap command for s. The environment goes in
// cmd.Env, never on the command line (secret values would show in
// /proc/<pid>/cmdline).
func (m *MCPManager) sandboxCommand(ctx context.Context, s sandboxSpec) (*exec.Cmd, *SandboxProxy, error) {
	sb := m.cfg.Sandbox
	if sb == nil || runtime.GOOS == "windows" {
		return nil, nil, errors.New("bubblewrap sandbox is not available on this machine")
	}
	a := []string{
		"--die-with-parent", "--new-session",
		"--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-net",
		"--ro-bind", "/usr", "/usr",
		"--ro-bind", "/etc", "/etc",
		"--proc", "/proc", "--dev", "/dev",
		"--tmpfs", "/tmp", "--tmpfs", "/run",
	}
	for _, d := range []string{"/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/opt"} {
		a = append(a, systemDir(d)...)
	}
	for _, f := range []string{"/etc/shadow", "/etc/gshadow", "/etc/sudoers"} {
		if exists(f) {
			a = append(a, "--ro-bind", "/dev/null", f)
		}
	}
	if exists("/etc/ssh") {
		a = append(a, "--tmpfs", "/etc/ssh")
	}
	if real, err := filepath.EvalSymlinks("/etc/resolv.conf"); err == nil && !strings.HasPrefix(real, "/etc/") {
		a = append(a, "--ro-bind", real, real)
	}
	if sb.Home != "" {
		a = append(a, "--tmpfs", sb.Home)
	}
	for _, d := range deniedPaths(sb.Home) {
		if exists(d) {
			a = append(a, hide(d)...)
		}
	}
	for _, f := range sb.Hide {
		if f == "" {
			continue
		}
		if real, err := filepath.EvalSymlinks(f); err == nil {
			f = real
		}
		if exists(f) {
			a = append(a, hide(f)...)
		}
	}
	if exists(sb.Root) {
		a = append(a, "--tmpfs", sb.Root)
	}
	// The project's own folders come last, so they show through the tmpfs
	// over the home and the guard's state folder.
	for _, d := range s.roDirs {
		a = append(a, "--ro-bind", d, d)
	}
	for _, d := range s.rwDirs {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, nil, err
		}
		a = append(a, "--bind", d, d)
	}
	if s.chdir != "" {
		a = append(a, "--chdir", s.chdir)
	}

	var proxy *SandboxProxy
	childEnv := append([]string{}, s.env...)
	if len(s.network) > 0 {
		colonyBin := sb.ColonyBin
		if colonyBin == "" {
			colonyBin, _ = colonyBinaryPath()
		}
		if colonyBin == "" || !exists(colonyBin) {
			return nil, nil, errors.New("colony binary not found for sandboxed network proxy")
		}
		dir := filepath.Join(m.cfg.StateDir, s.connectorID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, err
		}
		sockPath := filepath.Join(dir, s.proxySock)
		var err error
		proxy, err = StartSandboxProxy(ProxyConfig{
			Mode:     "filtered",
			Allow:    s.network,
			SockPath: sockPath,
			Log:      m.cfg.Log,
		})
		if err != nil {
			return nil, nil, err
		}
		a = append(a, "--ro-bind", colonyBin, colonyBin, "--bind", sockPath, sockPath)
		childEnv = append(childEnv,
			"HTTPS_PROXY=http://127.0.0.1:3128",
			"HTTP_PROXY=http://127.0.0.1:3128",
			"https_proxy=http://127.0.0.1:3128",
			"http_proxy=http://127.0.0.1:3128",
		)
		a = append(a, "--", colonyBin, "sandbox-bridge", "-sock", sockPath, "-port", "3128", "--", s.cmdPath)
	} else {
		a = append(a, "--", s.cmdPath)
	}
	a = append(a, s.args...)
	exe, exeArgs := m.limited(sb.Bwrap, a, s.memMB, s.cpuSec)
	cmd := exec.CommandContext(ctx, exe, exeArgs...)
	cmd.Env = childEnv
	return cmd, proxy, nil
}

// limited wraps exe in the memory and CPU limits, and logs once when this
// machine cannot apply them (no prlimit, or not Linux).
func (m *MCPManager) limited(exe string, args []string, memMB, cpuSec int) (string, []string) {
	exe, args, ok := withLimits(exe, args, memMB, cpuSec)
	if !ok {
		m.limitWarn.Do(func() {
			if m.cfg.Log != nil {
				m.cfg.Log.Warn("guard: local MCP memory and CPU limits cannot be applied on this machine (needs Linux and prlimit)")
			}
		})
	}
	return exe, args
}

// projectHome is a custom project's temporary HOME and TMPDIR.
func (m *MCPManager) projectHome(connectorID string) string {
	return filepath.Join(m.cfg.StateDir, "tmp-home", connectorID)
}

func (inst *managedMCP) collectStderr(r io.ReadCloser) {
	defer func() { _ = r.Close() }()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 64*1024)
	for sc.Scan() {
		line := sc.Text()
		inst.mu.Lock()
		redacted := redactSecrets(line, inst.secrets)
		inst.stderr = append(inst.stderr, redacted)
		if len(inst.stderr) > mcpMaxStderrLines {
			inst.stderr = inst.stderr[len(inst.stderr)-mcpMaxStderrLines:]
		}
		inst.mu.Unlock()
	}
}

func redactSecrets(text string, secrets []string) string {
	for _, s := range secrets {
		if len(s) >= 4 && strings.Contains(text, s) {
			text = strings.ReplaceAll(text, s, "[secret]")
		}
	}
	return text
}

func (m *MCPManager) sessionFor(connectorID string) (*mcp.ClientSession, []string, error) {
	if !m.cfg.Enabled {
		return nil, nil, errors.New("refused by the machine: local_mcp is disabled in guard.yaml")
	}
	m.mu.Lock()
	inst, ok := m.servers[connectorID]
	m.mu.Unlock()
	if !ok {
		return nil, nil, errors.New("local MCP server is not configured on this machine")
	}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.state == mcpStateRefused {
		return nil, nil, fmt.Errorf("refused by the machine: %s", inst.lastErr)
	}
	if inst.sess == nil {
		if inst.lastErr != "" {
			return nil, nil, fmt.Errorf("local MCP server is %s: %s", inst.state, inst.lastErr)
		}
		return nil, nil, fmt.Errorf("local MCP server is %s", inst.state)
	}
	return inst.sess, append([]string{}, inst.secrets...), nil
}

// ListTools lists tools on the running local stdio MCP server for connectorID.
func (m *MCPManager) ListTools(ctx context.Context, connectorID string) ([]apispec.HostMcpResultTool, error) {
	sess, secrets, err := m.sessionFor(connectorID)
	if err != nil {
		return nil, err
	}
	var out []apispec.HostMcpResultTool
	for t, err := range sess.Tools(ctx, nil) {
		if err != nil {
			return nil, errors.New(redactSecrets(err.Error(), secrets))
		}
		if len(out) >= 100 {
			break
		}
		desc := t.Description
		if len(desc) > 1000 {
			desc = desc[:1000]
		}
		tool := apispec.HostMcpResultTool{
			Name:        t.Name,
			Description: desc,
			Risk:        apispec.ToolRisk(mcpToolRisk(t.Annotations)),
		}
		if t.InputSchema != nil {
			if raw, err := json.Marshal(t.InputSchema); err == nil {
				var schemaMap map[string]any
				if json.Unmarshal(raw, &schemaMap) == nil {
					tool.InputSchema = &schemaMap
				}
			}
		}
		out = append(out, tool)
	}
	return out, nil
}

// CallTool invokes a tool on the running local stdio MCP server for connectorID.
func (m *MCPManager) CallTool(ctx context.Context, connectorID, tool string, args map[string]any) (string, bool, error) {
	sess, secrets, err := m.sessionFor(connectorID)
	if err != nil {
		return "", false, err
	}
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", false, errors.New(redactSecrets(err.Error(), secrets))
	}
	var b strings.Builder
	for _, part := range res.Content {
		switch p := part.(type) {
		case *mcp.TextContent:
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(p.Text)
		default:
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString("[non-text content omitted]")
		}
	}
	if b.Len() == 0 && res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil {
			b.Write(raw)
		}
	}
	return redactSecrets(b.String(), secrets), res.IsError, nil
}

func mcpToolRisk(a *mcp.ToolAnnotations) string {
	switch {
	case a == nil:
		return "write"
	case a.ReadOnlyHint:
		return "read"
	case a.OpenWorldHint != nil && *a.OpenWorldHint:
		return "external"
	}
	return "write"
}

// ServeHostMCPRequest fetches a pending mcp.request from the server, runs it
// against the local stdio MCP server, and posts the answer (#106).
func ServeHostMCPRequest(ctx context.Context, c *Client, mgr *MCPManager, requestID string, log *slog.Logger) {
	if log == nil {
		log = slog.Default()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	req, err := c.HostMCPRequest(reqCtx, requestID)
	if err != nil {
		log.Warn("guard: fetch host mcp request failed", "req_id", requestID, "err", err)
		return
	}
	var out apispec.HostMcpResult
	if mgr == nil {
		msg := "refused by the machine: local_mcp is disabled"
		out.Error = &msg
	} else {
		switch string(req.Op) {
		case "tools/list":
			tools, err := mgr.ListTools(reqCtx, req.ConnectorId.String())
			if err != nil {
				msg := err.Error()
				out.Error = &msg
			} else {
				out.Tools = &tools
			}
		case "tools/call":
			toolName := ""
			if req.Tool != nil {
				toolName = *req.Tool
			}
			var args map[string]any
			if req.Args != nil {
				args = *req.Args
			}
			text, isErr, err := mgr.CallTool(reqCtx, req.ConnectorId.String(), toolName, args)
			if err != nil {
				msg := err.Error()
				out.Error = &msg
			} else {
				out.Text = &text
				out.IsError = &isErr
			}
		default:
			msg := "unknown mcp op"
			out.Error = &msg
		}
	}
	if err := c.PostHostMCPResult(reqCtx, requestID, out); err != nil {
		log.Warn("guard: post host mcp result failed", "req_id", requestID, "err", err)
	}
}
