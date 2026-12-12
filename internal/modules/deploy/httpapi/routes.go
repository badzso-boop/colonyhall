// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package httpapi exposes deploy requests, logs, and host guard endpoints over REST.
package httpapi

import (
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

func init() {
	httpx.RegisterForbidden(deploy.ErrForbidden, deploy.ErrProductionHumanOnly)
	httpx.RegisterValidation(deploy.ErrInvalidInput, deploy.ErrInvalidRef, deploy.ErrHostRequired)
	httpx.RegisterStatus(http.StatusNotFound, deploy.ErrNotFound, deploy.ErrProjectNotFound, deploy.ErrEnvironmentNotFound, deploy.ErrNotHost)
	httpx.RegisterStatus(http.StatusConflict, deploy.ErrNotAwaitingApproval, deploy.ErrInvalidState, deploy.ErrLeaseTaken)
}

func deployToAPI(r deploy.Request) apispec.DeployRequest {
	secrets := append([]string(nil), r.SecretNames...)
	if secrets == nil {
		secrets = []string{}
	}
	out := apispec.DeployRequest{
		Id:              r.ID,
		ProjectId:       r.ProjectID,
		EnvironmentId:   r.EnvironmentID,
		EnvironmentName: r.EnvironmentName,
		Kind:            apispec.DeployKind(r.Kind),
		Production:      r.Production,
		HostId:          r.HostID,
		CommandPath:     r.CommandPath,
		Url:             r.URL,
		LeaseName:       r.LeaseName,
		TtlMinutes:      r.TTLMinutes,
		SecretNames:     secrets,
		PlanId:          r.PlanID,
		WorkItemId:      r.WorkItemID,
		GitRef:          r.GitRef,
		CommitSha:       r.CommitSHA,
		RequestedBy:     r.RequestedBy,
		State:           apispec.DeployState(r.State),
		ApprovalMode:    apispec.DeployApprovalMode(r.ApprovalMode),
		ApprovedBy:      r.ApprovedBy,
		ApprovedAt:      r.ApprovedAt,
		DecisionReason:  r.DecisionReason,
		RunId:           r.RunID,
		LeaseId:         r.LeaseID,
		ExpiresAt:       r.ExpiresAt,
		ExitCode:        r.ExitCode,
		ErrorMessage:    r.ErrorMessage,
		StartedAt:       r.StartedAt,
		FinishedAt:      r.FinishedAt,
		StoppedAt:       r.StoppedAt,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
	}
	if r.ProjectName != "" {
		pn := r.ProjectName
		out.ProjectName = &pn
	}
	return out
}

func deployListToAPI(list []deploy.Request) apispec.DeployList {
	out := apispec.DeployList{Deploys: make([]apispec.DeployRequest, 0, len(list))}
	for _, r := range list {
		out.Deploys = append(out.Deploys, deployToAPI(r))
	}
	return out
}

func optionalIDQuery(r *http.Request, name string) (*ids.ID, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil, nil
	}
	id, err := ids.Parse(raw)
	if err != nil {
		return nil, &httpx.BadRequest{Detail: "invalid " + name}
	}
	return &id, nil
}

// Register mounts the authenticated deploy routes on mux.
func Register(mux *http.ServeMux, svc *deploy.Service, auth identity.RequestAuthenticator) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(auth, h) }

	mux.Handle("GET /api/v1/deploys", wrap(func(w http.ResponseWriter, r *http.Request) {
		var f deploy.ListFilter
		var err error
		if f.ProjectID, err = optionalIDQuery(r, "project_id"); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if f.EnvironmentID, err = optionalIDQuery(r, "environment_id"); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if f.PlanID, err = optionalIDQuery(r, "plan_id"); err != nil {
			httpx.Error(w, r, err)
			return
		}
		f.State = r.URL.Query().Get("state")
		list, err := svc.List(r.Context(), httpx.Actor(r), f)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, deployListToAPI(list))
	}))

	mux.Handle("POST /api/v1/deploys", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.CreateDeployRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		var envName, gitRef, commitSHA string
		if in.EnvironmentName != nil {
			envName = *in.EnvironmentName
		}
		if in.GitRef != nil {
			gitRef = *in.GitRef
		}
		if in.CommitSha != nil {
			commitSHA = *in.CommitSha
		}
		req, err := svc.Request(r.Context(), httpx.Actor(r), deploy.RequestInput{
			ProjectID:       in.ProjectId,
			EnvironmentID:   in.EnvironmentId,
			EnvironmentName: envName,
			GitRef:          gitRef,
			CommitSHA:       commitSHA,
			PlanID:          in.PlanId,
			WorkItemID:      in.WorkItemId,
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, deployToAPI(req))
	}))

	mux.Handle("GET /api/v1/deploys/{deployId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "deployId")
		if !ok {
			return
		}
		req, err := svc.Get(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, deployToAPI(req))
	}))

	mux.Handle("GET /api/v1/deploys/{deployId}/logs", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "deployId")
		if !ok {
			return
		}
		logs, err := svc.Logs(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.DeployLogList{Logs: make([]apispec.DeployRunLog, 0, len(logs))}
		for _, l := range logs {
			out.Logs = append(out.Logs, apispec.DeployRunLog{
				Id:        l.ID,
				DeployId:  l.DeployID,
				Seq:       l.Seq,
				Stream:    apispec.DeployLogStream(l.Stream),
				Line:      l.Line,
				CreatedAt: l.CreatedAt,
			})
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	decide := func(call func(*http.Request, ids.ID, string) (deploy.Request, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id, ok := httpx.PathID(w, r, "deployId")
			if !ok {
				return
			}
			var in apispec.DecideDeployRequest
			if r.ContentLength > 0 {
				if err := httpx.Decode(r, &in); err != nil {
					httpx.Error(w, r, err)
					return
				}
			}
			var reason string
			if in.Reason != nil {
				reason = *in.Reason
			}
			req, err := call(r, id, reason)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusOK, deployToAPI(req))
		}
	}

	mux.Handle("POST /api/v1/deploys/{deployId}/approve", wrap(decide(func(r *http.Request, id ids.ID, reason string) (deploy.Request, error) {
		return svc.Approve(r.Context(), httpx.Actor(r), id, reason)
	})))
	mux.Handle("POST /api/v1/deploys/{deployId}/reject", wrap(decide(func(r *http.Request, id ids.ID, reason string) (deploy.Request, error) {
		return svc.Reject(r.Context(), httpx.Actor(r), id, reason)
	})))
	mux.Handle("POST /api/v1/deploys/{deployId}/stop", wrap(decide(func(r *http.Request, id ids.ID, reason string) (deploy.Request, error) {
		return svc.Stop(r.Context(), httpx.Actor(r), id, reason)
	})))
}
