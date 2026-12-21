// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"sort"
	"strings"

	"colonyhall/internal/platform/ids"
)

// StdioRelay sends tools/list and tools/call for a local stdio MCP server to
// its guard over /ws/host (implemented by hosts.McpRelay).
type StdioRelay interface {
	ListTools(ctx context.Context, workspaceID, hostID, connectorID ids.ID) ([]ToolInfo, error)
	CallTool(ctx context.Context, workspaceID, hostID, connectorID ids.ID, name string, args json.RawMessage) (Result, error)
}

// HostLookup reads machine ownership and the guard's latest local MCP status.
type HostLookup interface {
	HostInfo(ctx context.Context, workspaceID, hostID ids.ID) (HostInfo, error)
}

// HostInfo is what Workshop needs from the hosts module for stdio connectors.
type HostInfo struct {
	ID           ids.ID
	Name         string
	OwnerID      ids.ID
	State        string
	LocalMCP     string // "", "enabled", "disabled"
	CustomMCP    string // "", "enabled", "disabled"
	SharedHosted bool
	MCPStates    map[string]MCPServerStatus
}

// MCPServerStatus is the guard's latest reported status for one stdio server.
type MCPServerStatus struct {
	State         string // building, starting, running, build_failed, crashed, refused
	Error         string
	Stderr        []string
	ActiveVersion int
	BuildOutput   []string
}

// HostMCPServer is the non-secret config of one stdio MCP server sent to its
// guard in GET /api/v1/host/config.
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

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

func validateStdio(c *Connector) error {
	if c.HostID == ids.Nil {
		return ErrBadHost
	}
	c.Command = strings.TrimSpace(c.Command)
	if !c.CustomProject {
		if c.Command == "" || len(c.Command) > 500 || strings.ContainsAny(c.Command, "\x00\r\n") {
			return ErrBadCommand
		}
	} else if len(c.Command) > 500 || strings.ContainsAny(c.Command, "\x00\r\n") {
		return ErrBadCommand
	}
	if c.Args == nil {
		c.Args = []string{}
	}
	for _, a := range c.Args {
		if len(a) > 2000 || strings.ContainsRune(a, '\x00') {
			return ErrBadCommand
		}
	}
	if c.Env == nil {
		c.Env = map[string]string{}
	}
	for k, v := range c.Env {
		if !envKeyRe.MatchString(k) || len(v) > 8192 || strings.ContainsRune(v, '\x00') {
			return ErrBadEnvKey
		}
	}
	if c.SecretEnv == nil {
		c.SecretEnv = map[string]ids.ID{}
	}
	if c.Network == nil {
		c.Network = []string{}
	}
	for i, n := range c.Network {
		n = strings.TrimSpace(n)
		host, port, err := net.SplitHostPort(n)
		if err != nil || host == "" || port == "" {
			return ErrBadNetwork
		}
		c.Network[i] = n
	}
	return nil
}

// HostMCPServers returns the stdio MCP connectors configured for hostID
// (plain env only; secret env values are fetched on a separate host-token endpoint).
func (s *Service) HostMCPServers(ctx context.Context, workspaceID, hostID ids.ID) ([]HostMCPServer, error) {
	cs, err := s.Store.ListConnectors(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	var out []HostMCPServer
	for _, c := range cs {
		if c.Kind != KindStdio || c.HostID != hostID {
			continue
		}
		var proj *HostMCPProject
		if c.CustomProject {
			if s.Multitenant || c.ActiveVersion <= 0 {
				continue
			}
			v, err := s.Store.GetConnectorVersion(ctx, workspaceID, c.ID, c.ActiveVersion)
			if err != nil || v.RiskAcceptedAt == nil {
				// Never send an unaccepted version to the guard.
				continue
			}
			proj = &HostMCPProject{
				Version:        v.Version,
				SourceKind:     v.SourceKind,
				ArchiveSHA256:  v.ArchiveSHA256,
				ArchiveFormat:  v.ArchiveFormat,
				GitURL:         v.GitURL,
				GitRef:         v.GitRef,
				Runtime:        v.Runtime,
				InstallCommand: v.InstallCommand,
				BuildCommand:   v.BuildCommand,
				StartCommand:   v.StartCommand,
				StartArgs:      append([]string{}, v.StartArgs...),
			}
		}
		secKeys := make([]string, 0, len(c.SecretEnv))
		for k := range c.SecretEnv {
			secKeys = append(secKeys, k)
		}
		sort.Strings(secKeys)
		// Revision changes whenever command, args, env, secret_env IDs, sandbox, network, or project version change.
		revInput, _ := json.Marshal(struct {
			Command   string            `json:"command"`
			Args      []string          `json:"args"`
			Env       map[string]string `json:"env"`
			SecretEnv map[string]ids.ID `json:"secret_env"`
			Sandbox   bool              `json:"sandbox"`
			Network   []string          `json:"network"`
			Project   *HostMCPProject   `json:"project,omitempty"`
			UpdatedAt int64             `json:"updated_at"`
		}{c.Command, c.Args, c.Env, c.SecretEnv, c.Sandbox, c.Network, proj, c.UpdatedAt.UnixNano()})
		sum := sha256.Sum256(revInput)
		envCopy := make(map[string]string, len(c.Env))
		for k, v := range c.Env {
			envCopy[k] = v
		}
		out = append(out, HostMCPServer{
			ConnectorID:   c.ID,
			Slug:          c.Slug,
			Command:       c.Command,
			Args:          append([]string{}, c.Args...),
			Env:           envCopy,
			SecretEnvKeys: secKeys,
			Sandbox:       c.Sandbox,
			Network:       append([]string{}, c.Network...),
			Revision:      hex.EncodeToString(sum[:8]),
			Project:       proj,
		})
	}
	return out, nil
}

// HostMCPServerSecrets reveals the secret env values of a stdio connector
// belonging to hostID. Only called by the host-token-authenticated guard endpoint.
func (s *Service) HostMCPServerSecrets(ctx context.Context, workspaceID, hostID, connectorID ids.ID) (map[string]string, error) {
	c, err := s.Store.GetConnector(ctx, workspaceID, connectorID)
	if err != nil {
		return nil, notFound(err)
	}
	if c.Kind != KindStdio || c.HostID != hostID {
		return nil, ErrNotFound
	}
	out := make(map[string]string, len(c.SecretEnv))
	for k, sid := range c.SecretEnv {
		if sid == ids.Nil {
			continue
		}
		v, err := s.Secrets.Reveal(ctx, workspaceID, sid)
		if err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, nil
}

func (s *Service) stdioRedactEndpoint(ctx context.Context, c Connector) Endpoint {
	var ep Endpoint
	for _, sid := range c.SecretEnv {
		if sid == ids.Nil || s.Secrets == nil {
			continue
		}
		if v, err := s.Secrets.Reveal(ctx, c.WorkspaceID, sid); err == nil {
			addRedact(&ep, v)
		}
	}
	sort.Slice(ep.secrets, func(i, j int) bool { return len(ep.secrets[i]) > len(ep.secrets[j]) })
	return ep
}

func (s *Service) checkStdioHostStatus(ctx context.Context, c Connector) error {
	if s.Hosts == nil {
		return nil
	}
	h, err := s.Hosts.HostInfo(ctx, c.WorkspaceID, c.HostID)
	if err != nil {
		return nil
	}
	if h.LocalMCP == "disabled" {
		return ErrLocalMCPRefused
	}
	if c.CustomProject && (s.Multitenant || h.SharedHosted) {
		return ErrCustomMCPHostedDisabled
	}
	if c.CustomProject && h.CustomMCP == "disabled" {
		return ErrLocalMCPRefused
	}
	if st, ok := h.MCPStates[c.ID.String()]; ok && st.State == "refused" {
		if st.Error != "" {
			return errors.New("refused by the machine: " + st.Error)
		}
		return ErrLocalMCPRefused
	}
	return nil
}
