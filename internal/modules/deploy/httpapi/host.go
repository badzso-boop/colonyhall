// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"context"
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/platform/db"
)

// HostAuthenticator verifies a guard's bearer token.
type HostAuthenticator interface {
	AuthenticateHost(ctx context.Context, token string) (hosts.Host, error)
}

// RegisterHost mounts the guard deploy endpoints authenticated by host token.
func RegisterHost(mux *http.ServeMux, svc *deploy.Service, hostAuth HostAuthenticator) {
	host := func(h func(w http.ResponseWriter, r *http.Request, ref deploy.HostRef)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			hh, err := hostAuth.AuthenticateHost(r.Context(), httpx.BearerToken(r))
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			h(w, r.WithContext(db.WithWorkspace(r.Context(), hh.WorkspaceID)), deploy.HostRef{ID: hh.ID, WorkspaceID: hh.WorkspaceID})
		}
	}

	mux.HandleFunc("GET /api/v1/host/deploys", host(func(w http.ResponseWriter, r *http.Request, h deploy.HostRef) {
		list, err := svc.HostQueued(r.Context(), h)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, deployListToAPI(list))
	}))

	mux.HandleFunc("POST /api/v1/host/deploys/{deployId}/claim", host(func(w http.ResponseWriter, r *http.Request, h deploy.HostRef) {
		id, ok := httpx.PathID(w, r, "deployId")
		if !ok {
			return
		}
		req, err := svc.HostClaim(r.Context(), h, id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, deployToAPI(req))
	}))

	mux.HandleFunc("POST /api/v1/host/deploys/{deployId}/logs", host(func(w http.ResponseWriter, r *http.Request, h deploy.HostRef) {
		id, ok := httpx.PathID(w, r, "deployId")
		if !ok {
			return
		}
		var in apispec.HostDeployLogsRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		entries := make([]deploy.LogInput, len(in.Entries))
		for i, e := range in.Entries {
			stream := deploy.StreamStdout
			if e.Stream != nil {
				stream = string(*e.Stream)
			}
			entries[i] = deploy.LogInput{Stream: stream, Line: e.Line}
		}
		if err := svc.HostAppendLogs(r.Context(), h, id, entries); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("POST /api/v1/host/deploys/{deployId}/finish", host(func(w http.ResponseWriter, r *http.Request, h deploy.HostRef) {
		id, ok := httpx.PathID(w, r, "deployId")
		if !ok {
			return
		}
		var in apispec.HostFinishDeployRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		var commitSHA, errMsg, runID string
		if in.CommitSha != nil {
			commitSHA = *in.CommitSha
		}
		if in.ErrorMessage != nil {
			errMsg = *in.ErrorMessage
		}
		if in.RunId != nil {
			runID = *in.RunId
		}
		req, err := svc.HostFinish(r.Context(), h, id, deploy.FinishInput{
			Status:       string(in.Status),
			ExitCode:     in.ExitCode,
			CommitSHA:    commitSHA,
			ErrorMessage: errMsg,
			RunID:        runID,
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, deployToAPI(req))
	}))
}
