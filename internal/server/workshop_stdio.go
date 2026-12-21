// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"
	"encoding/json"
	"errors"

	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

type workshopHostLookup struct {
	hosts *hosts.Service
}

func (l workshopHostLookup) HostInfo(ctx context.Context, workspaceID, hostID ids.ID) (workshop.HostInfo, error) {
	h, err := l.hosts.HostByID(ctx, hostID)
	if err != nil {
		return workshop.HostInfo{}, err
	}
	if h.WorkspaceID != workspaceID {
		return workshop.HostInfo{}, db.ErrNotFound
	}
	states := make(map[string]workshop.MCPServerStatus, len(h.Report.MCPServers))
	for _, s := range h.Report.MCPServers {
		states[s.ConnectorID] = workshop.MCPServerStatus{
			State:         s.State,
			Error:         s.Error,
			Stderr:        append([]string{}, s.Stderr...),
			ActiveVersion: s.ActiveVersion,
			BuildOutput:   append([]string{}, s.BuildOutput...),
		}
	}
	return workshop.HostInfo{
		ID:           h.ID,
		Name:         h.Name,
		OwnerID:      h.OwnerID,
		State:        h.State,
		LocalMCP:     h.Report.LocalMCP,
		CustomMCP:    h.Report.CustomMCP,
		SharedHosted: h.Report.SharedHosted,
		MCPStates:    states,
	}, nil
}

type workshopStdioRelay struct {
	relay *hosts.McpRelay
}

func (r workshopStdioRelay) ListTools(ctx context.Context, workspaceID, hostID, connectorID ids.ID) ([]workshop.ToolInfo, error) {
	ts, err := r.relay.ListTools(ctx, workspaceID, hostID, connectorID)
	if err != nil {
		if errors.Is(err, hosts.ErrHostOffline) {
			return nil, workshop.ErrHostOffline
		}
		if errors.Is(err, hosts.ErrMcpTimeout) {
			return nil, context.DeadlineExceeded
		}
		return nil, err
	}
	out := make([]workshop.ToolInfo, 0, len(ts))
	for _, t := range ts {
		out = append(out, workshop.ToolInfo{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
			Risk:        t.Risk,
		})
	}
	return out, nil
}

func (r workshopStdioRelay) CallTool(ctx context.Context, workspaceID, hostID, connectorID ids.ID, name string, args json.RawMessage) (workshop.Result, error) {
	res, err := r.relay.CallTool(ctx, workspaceID, hostID, connectorID, name, args)
	if err != nil {
		if errors.Is(err, hosts.ErrHostOffline) {
			return workshop.Result{}, workshop.ErrHostOffline
		}
		if errors.Is(err, hosts.ErrMcpTimeout) {
			return workshop.Result{}, context.DeadlineExceeded
		}
		return workshop.Result{}, err
	}
	return workshop.Result{Text: res.Text, IsError: res.IsError}, nil
}

type hostMCPServerAdapter struct {
	ws *workshop.Service
}

func (a hostMCPServerAdapter) HostMCPServers(ctx context.Context, workspaceID, hostID ids.ID) ([]hosts.HostMCPServer, error) {
	list, err := a.ws.HostMCPServers(ctx, workspaceID, hostID)
	if err != nil {
		return nil, err
	}
	out := make([]hosts.HostMCPServer, 0, len(list))
	for _, m := range list {
		item := hosts.HostMCPServer{
			ConnectorID:   m.ConnectorID,
			Slug:          m.Slug,
			Command:       m.Command,
			Args:          m.Args,
			Env:           m.Env,
			SecretEnvKeys: m.SecretEnvKeys,
			Sandbox:       m.Sandbox,
			Network:       m.Network,
			Revision:      m.Revision,
		}
		if m.Project != nil {
			item.Project = &hosts.HostMCPProject{
				Version:        m.Project.Version,
				SourceKind:     m.Project.SourceKind,
				ArchiveSHA256:  m.Project.ArchiveSHA256,
				ArchiveFormat:  m.Project.ArchiveFormat,
				GitURL:         m.Project.GitURL,
				GitRef:         m.Project.GitRef,
				Runtime:        m.Project.Runtime,
				InstallCommand: m.Project.InstallCommand,
				BuildCommand:   m.Project.BuildCommand,
				StartCommand:   m.Project.StartCommand,
				StartArgs:      append([]string{}, m.Project.StartArgs...),
			}
		}
		out = append(out, item)
	}
	return out, nil
}
