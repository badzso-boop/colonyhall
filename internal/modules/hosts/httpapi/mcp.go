// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/platform/ids"
)

func init() {
	httpx.RegisterStatus(http.StatusGatewayTimeout, hosts.ErrMcpTimeout)
	httpx.RegisterStatus(http.StatusGone, hosts.ErrMcpGone)
}

// MCPSecretProvider reveals secret env values and project archives for stdio
// connectors belonging to hostID (wired to workshop.Service).
type MCPSecretProvider interface {
	HostMCPServerSecrets(ctx context.Context, workspaceID, hostID, connectorID ids.ID) (map[string]string, error)
	OpenHostMCPArchive(ctx context.Context, workspaceID, hostID, connectorID ids.ID, version int) (io.ReadCloser, string, int64, error)
}

// RegisterMCP mounts the guard's host-token-authenticated endpoints for local
// stdio MCP servers (#106): fetching/delivering relayed requests and fetching
// secret environment variables for this host's own connectors only.
func RegisterMCP(mux *http.ServeMux, svc *hosts.Service, relay *hosts.McpRelay, secrets MCPSecretProvider) {
	mux.Handle("GET /api/v1/host/mcp/{requestId}", requireHost(svc, func(w http.ResponseWriter, r *http.Request) {
		p, err := relay.Request(host(r), r.PathValue("requestId"))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.HostMcpPendingRequest{
			RequestId:   p.ID,
			ConnectorId: p.ConnectorID,
			Op:          apispec.HostMcpPendingRequestOp(p.Op),
		}
		if p.Tool != "" {
			out.Tool = httpx.Ptr(p.Tool)
		}
		if len(p.Args) > 0 {
			var m map[string]any
			if json.Unmarshal(p.Args, &m) == nil {
				out.Args = &m
			}
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/host/mcp/{requestId}/result", requireHost(svc, func(w http.ResponseWriter, r *http.Request) {
		var in apispec.HostMcpResult
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		res := hosts.McpResult{
			Text:    httpx.Deref(in.Text, ""),
			IsError: httpx.Deref(in.IsError, false),
			Error:   httpx.Deref(in.Error, ""),
		}
		if in.Tools != nil {
			res.Tools = make([]hosts.McpToolInfo, 0, len(*in.Tools))
			for _, t := range *in.Tools {
				var schema json.RawMessage
				if t.InputSchema != nil {
					schema, _ = json.Marshal(*t.InputSchema)
				}
				res.Tools = append(res.Tools, hosts.McpToolInfo{
					Name:        t.Name,
					Description: t.Description,
					InputSchema: schema,
					Risk:        string(t.Risk),
				})
			}
		}
		if err := relay.Deliver(host(r), r.PathValue("requestId"), res); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("GET /api/v1/host/mcp-servers/{connectorId}/secrets", requireHost(svc, func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "connectorId")
		if !ok {
			return
		}
		if secrets == nil {
			httpx.Error(w, r, hosts.ErrHostOffline)
			return
		}
		h := host(r)
		env, err := secrets.HostMCPServerSecrets(r.Context(), h.WorkspaceID, h.ID, id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		if env == nil {
			env = map[string]string{}
		}
		httpx.JSON(w, http.StatusOK, apispec.HostMcpSecrets{Env: env})
	}))

	mux.Handle("GET /api/v1/host/mcp-servers/{connectorId}/versions/{version}/archive", requireHost(svc, func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "connectorId")
		if !ok {
			return
		}
		verNum, err := strconv.Atoi(r.PathValue("version"))
		if err != nil || verNum <= 0 {
			httpx.Error(w, r, hosts.ErrNotAssigned)
			return
		}
		if secrets == nil {
			httpx.Error(w, r, hosts.ErrHostOffline)
			return
		}
		h := host(r)
		rc, sha, size, err := secrets.OpenHostMCPArchive(r.Context(), h.WorkspaceID, h.ID, id, verNum)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		defer func() { _ = rc.Close() }()
		w.Header().Set("Content-Type", "application/octet-stream")
		if sha != "" {
			w.Header().Set("X-Archive-Sha256", sha)
		}
		if size > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, rc)
	}))
}
