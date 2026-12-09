// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"context"
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/db"
)

// HostAuthenticator verifies a guard's bearer token.
type HostAuthenticator interface {
	AuthenticateHost(ctx context.Context, token string) (hosts.Host, error)
}

// registerHost mounts the guard routes (host token): the projects to look
// for, and the machine's checkouts of them.
func registerHost(mux *http.ServeMux, svc *projects.Service, hostAuth HostAuthenticator) {
	host := func(h func(w http.ResponseWriter, r *http.Request, h hosts.Host)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			hh, err := hostAuth.AuthenticateHost(r.Context(), httpx.BearerToken(r))
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			h(w, r.WithContext(db.WithWorkspace(r.Context(), hh.WorkspaceID)), hh)
		}
	}

	mux.HandleFunc("GET /api/v1/host/projects", host(func(w http.ResponseWriter, r *http.Request, h hosts.Host) {
		list, err := svc.HostProjects(r.Context(), h)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.HostProjectList{Projects: make([]apispec.HostProject, len(list))}
		for i, p := range list {
			repos := make([]string, len(p.Repos))
			for j, rp := range p.Repos {
				repos[j] = rp.URL
			}
			out.Projects[i] = apispec.HostProject{Id: p.ID, Name: p.Name, Repos: repos}
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.HandleFunc("PUT /api/v1/host/project-locations", host(func(w http.ResponseWriter, r *http.Request, h hosts.Host) {
		var in apispec.HostProjectLocations
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		list := make([]projects.LocationInput, len(in.Locations))
		for i, l := range in.Locations {
			list[i] = projects.LocationInput{ProjectID: l.ProjectId, Path: l.Path}
		}
		if err := svc.ReportLocations(r.Context(), h, list); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}
