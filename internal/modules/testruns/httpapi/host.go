// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"context"
	"io"
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// HostAuthenticator verifies a guard's bearer token.
type HostAuthenticator interface {
	AuthenticateHost(ctx context.Context, token string) (hosts.Host, error)
}

// RegisterHost mounts the guard routes (host token): the runs requested on
// the machine, claiming them, and reporting their cases and end.
func RegisterHost(mux *http.ServeMux, svc *testruns.Service, hostAuth HostAuthenticator) {
	host := func(h func(w http.ResponseWriter, r *http.Request, ref testruns.HostRef)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			hh, err := hostAuth.AuthenticateHost(r.Context(), httpx.BearerToken(r))
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			h(w, r.WithContext(db.WithWorkspace(r.Context(), hh.WorkspaceID)), testruns.HostRef{ID: hh.ID, WorkspaceID: hh.WorkspaceID})
		}
	}

	mux.HandleFunc("GET /api/v1/host/test-runs", host(func(w http.ResponseWriter, r *http.Request, h testruns.HostRef) {
		list, err := svc.HostQueued(r.Context(), h)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.TestRunList{TestRuns: make([]apispec.TestRun, 0, len(list))}
		for _, run := range list {
			out.TestRuns = append(out.TestRuns, runToAPI(run))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.HandleFunc("POST /api/v1/host/test-runs/{testRunId}/claim", host(func(w http.ResponseWriter, r *http.Request, h testruns.HostRef) {
		id, ok := httpx.PathID(w, r, "testRunId")
		if !ok {
			return
		}
		run, err := svc.HostClaim(r.Context(), h, id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, runToAPI(run))
	}))

	mux.HandleFunc("POST /api/v1/host/test-runs/{testRunId}/cases", host(func(w http.ResponseWriter, r *http.Request, h testruns.HostRef) {
		id, ok := httpx.PathID(w, r, "testRunId")
		if !ok {
			return
		}
		var in apispec.ReportTestCasesRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		out, err := svc.HostReportCases(r.Context(), h, id, caseInputs(in))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, casesToAPI(out))
	}))

	mux.HandleFunc("POST /api/v1/host/test-runs/{testRunId}/attachments", host(func(w http.ResponseWriter, r *http.Request, h testruns.HostRef) {
		uploadAttachment(w, r, svc, func(runID ids.ID, name string, body io.Reader) (testruns.StoredArtifact, error) {
			return svc.HostAddAttachment(r.Context(), h, runID, name, body)
		})
	}))

	mux.HandleFunc("POST /api/v1/host/test-runs/{testRunId}/finish", host(func(w http.ResponseWriter, r *http.Request, h testruns.HostRef) {
		id, ok := httpx.PathID(w, r, "testRunId")
		if !ok {
			return
		}
		var in apispec.FinishTestRunRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		run, err := svc.HostFinish(r.Context(), h, id, finishInput(in))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, runToAPI(run))
	}))
}
