// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package hosts owns the machines that run a guard (`colony guard`): their
// pairing, which agents run on which machine, and which folders each agent
// may use there. The machine owner's root folders (guard.yaml) are the
// upper bound; the server can only grant folders inside them, and the
// guard re-checks every path itself.
package hosts

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"path"
	"strings"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/platform/ids"
)

// Host states.
const (
	StateApproved = "approved"
	StateRevoked  = "revoked"
)

// Grant modes.
const (
	ModeRead  = "read"
	ModeWrite = "write"
)

// Lifetimes.
const (
	PairingTTL    = 10 * time.Minute
	AgentTokenTTL = time.Hour
)

// PairingCode lets one guard register; it is shown once to the admin.
type PairingCode struct {
	ID          ids.ID
	WorkspaceID ids.ID
	CodeHash    []byte
	CreatedBy   ids.ID
	CreatedAt   time.Time
	ExpiresAt   time.Time
	UsedAt      *time.Time
}

// Host is a machine running a guard.
type Host struct {
	ID          ids.ID
	WorkspaceID ids.ID
	Name        string
	Color       string // a palette hue (platform/palette)
	TokenHash   []byte
	State       string
	CreatedBy   ids.ID
	CreatedAt   time.Time
	LastSeenAt  *time.Time
	Report      Report
	// OwnerID is the person the machine belongs to (round 38), ids.Nil
	// when nobody's: they see it on the Machines page and set its Claude login.
	OwnerID ids.ID
}

// Report is what the guard says about its machine. It is informational
// for the admin; the guard enforces its own roots regardless.
type Report struct {
	GuardVersion     string   `json:"guard_version,omitempty"`
	OS               string   `json:"os,omitempty"`
	Roots            []string `json:"roots"`
	Clients          []Client `json:"clients"`
	Sandbox          string   `json:"sandbox,omitempty"` // e.g. "bwrap 0.9.0"; empty: none
	AllowUnsandboxed bool     `json:"allow_unsandboxed"`
	ExchangeDir      string   `json:"exchange_dir,omitempty"`
	ExchangeOK       bool     `json:"exchange_ok"`
	// Round 38: the guard can take a Claude login from the PWA, and when one
	// was set. Never the token.
	ClaudeLoginConfigured bool       `json:"claude_login_configured,omitempty"`
	ClaudeLoginSetAt      *time.Time `json:"claude_login_set_at,omitempty"`
	// Round 39: CodeGraph's version and the repositories the guard indexed.
	Codegraph *apispec.CodegraphReport `json:"codegraph,omitempty"`
	// Round 41: the guard's doctor checks.
	Doctor          []apispec.DoctorCheck       `json:"doctor,omitempty"`
	DoctorCheckedAt *time.Time                  `json:"doctor_checked_at,omitempty"`
	Rejected        []Rejected                  `json:"rejected"`
	Worktrees       []Worktree                  `json:"worktrees,omitempty"`
	ClaudeLimits    *apispec.ClaudeLimits       `json:"claude_limits,omitempty"`
	AgyLimits       []apispec.AgyLimit          `json:"agy_limits,omitempty"`
	AgyUsage        []apispec.AgyUsageGroup     `json:"agy_usage,omitempty"`
	UsageCheckedAt  *time.Time                  `json:"usage_checked_at,omitempty"`
	BudgetAccounts  []apispec.HostBudgetAccount `json:"budget_accounts,omitempty"`
	// Round 54: the guard starts no runs, the workspace storage is full.
	StoragePaused bool `json:"storage_paused,omitempty"`
	// Issue #106 & #107: local stdio and custom uploaded MCP servers on this machine.
	LocalMCP     string            `json:"local_mcp,omitempty"`  // "enabled" | "disabled"
	CustomMCP    string            `json:"custom_mcp,omitempty"` // "enabled" | "disabled"
	SharedHosted bool              `json:"shared_hosted,omitempty"`
	MCPServers   []MCPServerReport `json:"mcp_servers,omitempty"`
}

// MCPServerReport is the guard's latest status and redacted stderr/build tail
// for one local stdio MCP connector (#106, #107).
type MCPServerReport struct {
	ConnectorID   string   `json:"connector_id"`
	State         string   `json:"state"` // building, starting, running, build_failed, crashed, refused
	Error         string   `json:"error,omitempty"`
	Stderr        []string `json:"stderr,omitempty"`
	ActiveVersion int      `json:"active_version,omitempty"`
	BuildOutput   []string `json:"build_output,omitempty"`
}

// HostMCPProject describes a risk-accepted custom MCP server project version (#107).
type HostMCPProject struct {
	Version        int      `json:"version"`
	SourceKind     string   `json:"source_kind"`
	ArchiveSHA256  string   `json:"archive_sha256,omitempty"`
	ArchiveFormat  string   `json:"archive_format,omitempty"`
	GitURL         string   `json:"git_url,omitempty"`
	GitRef         string   `json:"git_ref,omitempty"`
	Runtime        string   `json:"runtime"`
	InstallCommand string   `json:"install_command,omitempty"`
	BuildCommand   string   `json:"build_command,omitempty"`
	StartCommand   string   `json:"start_command"`
	StartArgs      []string `json:"start_args"`
}

// HostMCPServer is the non-secret config of one stdio MCP server sent to its guard.
type HostMCPServer struct {
	ConnectorID   ids.ID            `json:"connector_id"`
	Slug          string            `json:"slug"`
	Command       string            `json:"command"`
	Args          []string          `json:"args"`
	Env           map[string]string `json:"env"`
	SecretEnvKeys []string          `json:"secret_env_keys"`
	Sandbox       bool              `json:"sandbox"`
	Network       []string          `json:"network"`
	Revision      string            `json:"revision"`
	Project       *HostMCPProject   `json:"project,omitempty"`
}

// Worktree describes a git worktree reported by the guard.
type Worktree struct {
	AgentID string `json:"agent_id"`
	Path    string `json:"path"`
	Branch  string `json:"branch"`
}

// Client is an AI client found on the machine.
type Client struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Rejected is a granted path the guard refused, with the reason.
type Rejected struct {
	AgentID string `json:"agent_id"`
	Path    string `json:"path"`
	Reason  string `json:"reason"`
}

// Agent assignment modes.
const (
	AgentModeDirect  = "direct"
	AgentModeCompact = "compact"
)

// Approval modes for an agent on a host.
const (
	ApprovalsNone = "none"
	ApprovalsChat = "chat"
)

// Assignment says which host runs an agent, and how.
type Assignment struct {
	AgentID          ids.ID
	HostID           ids.ID
	WorkspaceID      ids.ID
	Client           string
	Model            string
	WorkModel        string
	AllowWork        bool
	PermissionMode   string
	Mode             string
	RootDir          string
	Sandbox          bool
	Approvals        string
	MaxSessionTokens int
	DailyTokenLimit  int64
	CreatedBy        ids.ID
	CreatedAt        time.Time
	WorktreeRepo     string
	AllowPreview     bool
	AllowWebRead     bool
	// WriteScope is WriteScopeAll or WriteScopeDocs (round 38); PartnerID
	// is the docs-only agent's sandboxed partner (ids.Nil otherwise).
	WriteScope string
	PartnerID  ids.ID
}

// Sandboxed reports whether the agent's runs are confined. A direct-mode
// run is never wrapped in the sandbox by the guard, whatever the sandbox
// flag says, so a direct agent is full-access for every rule that depends
// on it (round 40, Norbi's decision: keep the combination, treat it as
// full-access).
func (a Assignment) Sandboxed() bool { return a.Sandbox && a.Mode != AgentModeDirect }

// HostPreview is what a guard needs to know about an active/requested preview.
type HostPreview struct {
	ID          ids.ID    `json:"id"`
	AgentID     ids.ID    `json:"agent_id"`
	Name        string    `json:"name"`
	ComposePath string    `json:"compose_path"`
	State       string    `json:"state"`
	URL         string    `json:"url,omitempty"`
	Error       string    `json:"error,omitempty"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// Grant lets an agent use a folder on its host.
type Grant struct {
	ID          ids.ID
	WorkspaceID ids.ID
	AgentID     ids.ID
	HostID      ids.ID
	Path        string
	Mode        string
	CreatedBy   ids.ID
	CreatedAt   time.Time
	RevokedAt   *time.Time
}

// AgentConfig is one agent of a host's config.
type AgentConfig struct {
	Assignment
	Handle string
	// PartnerHandle is the docs-only agent's partner ("" otherwise).
	PartnerHandle string
	AgentRole     string
	Grants        []Grant
}

// Errors.
var (
	ErrForbidden            = errors.New("not allowed")
	ErrBadCode              = errors.New("invalid or expired pairing code")
	ErrBadHostToken         = errors.New("invalid or revoked host token")
	ErrBadPath              = errors.New("path must be absolute and clean (no '..'), at most 1024 characters")
	ErrBadMode              = errors.New("mode must be read or write")
	ErrBadAgentMode         = errors.New("mode must be direct or compact")
	ErrBadRootDir           = errors.New("root_dir is required unless the agent is sandboxed: give a folder, or choose compact mode with sandbox")
	ErrWorktreeDirectOnly   = errors.New("worktree_repo is only supported for direct agents or sandboxed compact agents")
	ErrPreviewFullAccess    = errors.New("allow_preview needs a full-access agent (direct mode, no sandbox)")
	ErrWebReadSandboxedOnly = errors.New("allow_web_read is only available for sandboxed agents")
	ErrNoSandboxOnHost      = errors.New("this machine has no sandbox (for example macOS, or Linux without bubblewrap): only full-access agents run on it")
	ErrBadClient            = errors.New("client must be claude-code or antigravity")
	ErrBadApprovals         = errors.New("approvals must be none or chat")
	ErrApprovalsChatClient  = errors.New("approvals=chat requires client claude-code")
	ErrBadMaxSessionTokens  = errors.New("max_session_tokens must be non-negative")
	ErrBadDailyTokenLimit   = errors.New("daily_token_limit must be non-negative")
	ErrBadModel             = errors.New("model is required")
	ErrBadName              = errors.New("host name must be 1-64 characters")
	ErrBadColor             = errors.New("color must be one of the palette hues")
	ErrOutsideRoots         = errors.New("the path is outside the folders the machine reported (its guard.yaml roots)")
	ErrClientNotReported    = errors.New("the machine has not reported this client (is its guard running?)")
	ErrNotAssigned          = errors.New("the agent is not assigned to this host")
	ErrNotAgent             = errors.New("only agents can be assigned to a host")
	ErrHostRevoked          = errors.New("the host is revoked")
	ErrBadState             = errors.New("state must be approved or revoked")
	ErrBadWriteScope        = errors.New("write_scope must be all or docs")
	ErrDocsOnlyClient       = errors.New("write_scope docs needs a full-access claude-code agent (direct mode, no sandbox)")
	ErrDocsOnlyApprovals    = errors.New("write_scope docs cannot use chat approvals: a refused action must stay refused")
	ErrDocsOnlyPreview      = errors.New("write_scope docs cannot run previews (they run commands)")
	ErrPartnerRequired      = errors.New("write_scope docs needs a partner: the sandboxed agent that writes the code")
	ErrPartnerDocsOnly      = errors.New("partner_id is only for write_scope docs")
	ErrBadPartner           = errors.New("the partner must be a sandboxed agent of this workspace")
)

// Write scopes of an agent (round 38).
const (
	WriteScopeAll  = "all"
	WriteScopeDocs = "docs"
)

// Clients the guard knows.
var Clients = map[string]bool{"claude-code": true, "antigravity": true}

// ValidatePath checks a granted path's form. The guard re-checks it on the
// machine (symlinks, roots, deny list).
func ValidatePath(p string) error {
	if len(p) == 0 || len(p) > 1024 || !strings.HasPrefix(p, "/") || path.Clean(p) != p || strings.ContainsRune(p, 0) {
		return ErrBadPath
	}
	return nil
}

// Within reports whether p is root or inside it (both clean and absolute).
func Within(p, root string) bool {
	return p == root || root == "/" || strings.HasPrefix(p, root+"/")
}

const (
	hostTokenPrefix = "colh_"
	codeAlphabet    = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O, 1/I
)

// NewHostSecret returns a host token secret.
func NewHostSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hostTokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// NewPairingCode returns a 12-character code (60 bits) as XXXX-XXXX-XXXX.
func NewPairingCode() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var sb strings.Builder
	for i, c := range b {
		if i > 0 && i%4 == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(codeAlphabet[int(c)%len(codeAlphabet)])
	}
	return sb.String(), nil
}

// NormalizeCode makes typing forgiving: case and dashes do not matter.
func NormalizeCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
}

// Hash returns the stored form of a secret or code.
func Hash(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}
