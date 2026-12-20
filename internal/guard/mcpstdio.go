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
	mcpStateStarting = "starting"
	mcpStateRunning  = "running"
	mcpStateCrashed  = "crashed"
	mcpStateRefused  = "refused"

	mcpMaxStderrLines = 50
	mcpMaxRestarts    = 5
	mcpRestartWindow  = 10 * time.Minute
)

// MCPManagerConfig wires MCPManager into Supervisor (or unit tests).
type MCPManagerConfig struct {
	Enabled          bool
	AllowUnsandboxed bool
	Sandbox          *Sandbox
	StateDir         string
	FetchSecrets     func(ctx context.Context, connectorID string) (map[string]string, error)
	OnChange         func()
	Log              *slog.Logger
	Now              func() time.Time
	Backoff          func(attempt int) time.Duration
}

// MCPManager reconciles and supervises local stdio MCP server processes.
type MCPManager struct {
	cfg     MCPManagerConfig
	mu      sync.Mutex
	servers map[string]*managedMCP
}

type managedMCP struct {
	spec     HostMCPServer
	cancel   context.CancelFunc
	done     chan struct{}
	mu       sync.Mutex
	state    string
	lastErr  string
	sess     *mcp.ClientSession
	stderr   []string
	secrets  []string
	restarts []time.Time
}

// NewMCPManager creates a manager for local stdio MCP servers.
func NewMCPManager(cfg MCPManagerConfig) *MCPManager {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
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
	var toStart []*managedMCP
	changed := false

	m.mu.Lock()
	for id, cur := range m.servers {
		next, ok := want[id]
		if !ok || cur.spec.Revision != next.Revision {
			delete(m.servers, id)
			toStop = append(toStop, cur)
			changed = true
		}
	}
	for id, spec := range want {
		if _, ok := m.servers[id]; ok {
			continue
		}
		changed = true
		if reason := m.refusalReason(spec); reason != "" {
			m.servers[id] = &managedMCP{spec: spec, state: mcpStateRefused, lastErr: reason}
			continue
		}
		sctx, cancel := context.WithCancel(ctx)
		inst := &managedMCP{
			spec:   spec,
			cancel: cancel,
			done:   make(chan struct{}),
			state:  mcpStateStarting,
		}
		m.servers[id] = inst
		toStart = append(toStart, inst)
		go m.supervise(sctx, inst)
	}
	m.mu.Unlock()

	for _, cur := range toStop {
		stopManagedMCP(cur)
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

// Report returns the status and redacted stderr tail (last 50 lines) of every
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
			ConnectorID: inst.spec.ConnectorID,
			State:       inst.state,
			Error:       inst.lastErr,
			Stderr:      append([]string{}, inst.stderr...),
		}
		inst.mu.Unlock()
		out = append(out, rep)
	}
	return out
}

func (m *MCPManager) notifyChange() {
	if m.cfg.OnChange != nil {
		m.cfg.OnChange()
	}
}

func (m *MCPManager) supervise(ctx context.Context, inst *managedMCP) {
	defer close(inst.done)
	attempt := 0
	for ctx.Err() == nil {
		inst.setState(mcpStateStarting, "")
		m.notifyChange()

		sess, proxy, err := m.startProcess(ctx, inst)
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

func (m *MCPManager) startProcess(ctx context.Context, inst *managedMCP) (*mcp.ClientSession, *SandboxProxy, error) {
	spec := inst.spec
	secretEnv := map[string]string{}
	if len(spec.SecretEnvKeys) > 0 && m.cfg.FetchSecrets != nil {
		s, err := m.cfg.FetchSecrets(ctx, spec.ConnectorID)
		if err != nil {
			return nil, nil, fmt.Errorf("fetch secrets: %w", err)
		}
		secretEnv = s
	}

	// Build clean environment: ONLY the server's own plain env + secret env.
	// Never inherit the guard's environment (host token, agent tokens, Claude login).
	merged := make(map[string]string, len(spec.Env)+len(secretEnv))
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

	cmdPath := spec.Command
	if resolved, err := exec.LookPath(spec.Command); err == nil {
		cmdPath = resolved
	}

	var cmd *exec.Cmd
	var proxy *SandboxProxy
	if spec.Sandbox {
		var err error
		cmd, proxy, err = m.buildSandboxedCommand(ctx, spec, cmdPath, envSlice)
		if err != nil {
			return nil, nil, err
		}
	} else {
		cmd = exec.CommandContext(ctx, cmdPath, spec.Args...)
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

func (m *MCPManager) buildSandboxedCommand(ctx context.Context, spec HostMCPServer, cmdPath string, envSlice []string) (*exec.Cmd, *SandboxProxy, error) {
	sb := m.cfg.Sandbox
	if sb == nil || runtime.GOOS == "windows" {
		return nil, nil, errors.New("bubblewrap sandbox is not available on this machine")
	}
	if sb.Home != "" {
		home := filepath.Clean(sb.Home)
		cleanCmd := filepath.Clean(cmdPath)
		if cleanCmd == home || strings.HasPrefix(cleanCmd, home+string(filepath.Separator)) {
			return nil, nil, fmt.Errorf("sandboxed command %q is inside the home directory; the sandbox only exposes /usr, /bin, /lib*, /opt, /etc with a temporary $HOME — install the command system-wide or turn off the sandbox", cmdPath)
		}
	}
	// Do not pass --clearenv or --setenv: bwrap inherits cmd.Env (which holds
	// only the server's explicit env and proxy vars), keeping secret values out
	// of /proc/<pid>/cmdline.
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

	var proxy *SandboxProxy
	childEnv := append([]string{}, envSlice...)
	if len(spec.Network) > 0 {
		colonyBin := sb.ColonyBin
		if colonyBin == "" {
			colonyBin, _ = colonyBinaryPath()
		}
		if colonyBin == "" || !exists(colonyBin) {
			return nil, nil, errors.New("colony binary not found for sandboxed network proxy")
		}
		dir := filepath.Join(m.cfg.StateDir, spec.ConnectorID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, err
		}
		sockPath := filepath.Join(dir, "proxy.sock")
		var err error
		proxy, err = StartSandboxProxy(ProxyConfig{
			Mode:     "filtered",
			Allow:    spec.Network,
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
		a = append(a, "--", colonyBin, "sandbox-bridge", "-sock", sockPath, "-port", "3128", "--", cmdPath)
		a = append(a, spec.Args...)
	} else {
		a = append(a, "--", cmdPath)
		a = append(a, spec.Args...)
	}
	if childEnv == nil {
		childEnv = []string{}
	}
	cmd := exec.CommandContext(ctx, sb.Bwrap, a...)
	cmd.Env = childEnv
	return cmd, proxy, nil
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
