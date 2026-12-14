// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/brufile"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ptr"
)

func init() {
	httpx.RegisterStatus(http.StatusConflict, work.ErrNoRepo, work.ErrHeadChanged)
	httpx.RegisterValidation(work.ErrAPIPath)
}

// registerAPIPanelRoutes mounts the Focus API and CLI panel (docs/27 10.2,
// part 12c): the plan's Bruno collection and CLI scenarios, and a request's
// edit, addition and removal.
func registerAPIPanelRoutes(mux *http.ServeMux, svc *work.Service, wrap func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/v1/plans/{planId}/api/collection", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		c, err := svc.APICollection(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusApiCollection{Ref: c.Ref, Requests: c.Requests, Scenarios: c.Scenarios, Truncated: c.Truncated,
			Environments: make([]apispec.FocusApiEnvironment, len(c.Environments))}
		if c.PullURL != "" {
			out.PullUrl = ptr.To(c.PullURL)
		}
		for i, e := range c.Environments {
			out.Environments[i] = apispec.FocusApiEnvironment{Name: e.Name, Vars: toPairs(e.Vars), Secrets: e.Secrets}
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/plans/{planId}/api/request", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		req, err := svc.APIRequest(r.Context(), httpx.Actor(r), id, r.URL.Query().Get("path"))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		q := req.Request
		httpx.JSON(w, http.StatusOK, apispec.FocusApiRequest{Path: req.Path, Ref: req.Ref, Sha: req.SHA, Raw: req.Raw, Name: q.Name, Seq: q.Seq,
			Method: q.Method, Url: q.URL, BodyMode: q.BodyMode, Body: q.Body, Headers: toPairs(q.Headers), Asserts: toPairs(q.Asserts), Docs: q.Docs})
	}))

	mux.Handle("PUT /api/v1/plans/{planId}/api/request", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		var in apispec.FocusApiRequestEdit
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		e := brufile.Edit{Method: string(in.Method), URL: in.Url, BodyMode: string(in.BodyMode), Body: ptr.Value(in.Body),
			Headers: fromPairs(ptr.Value(in.Headers)), Asserts: fromPairs(ptr.Value(in.Asserts))}
		saved, err := svc.SaveAPIRequest(r.Context(), httpx.Actor(r), id, in.Path, in.Sha, e)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.FocusApiSaved{Commit: saved.Commit, Branch: saved.Branch, PullUrl: saved.PullURL})
	}))

	mux.Handle("POST /api/v1/plans/{planId}/api/request", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		var in apispec.FocusApiRequestNew
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		e := brufile.Edit{Method: string(in.Method), URL: in.Url, BodyMode: string(in.BodyMode), Body: ptr.Value(in.Body),
			Headers: fromPairs(ptr.Value(in.Headers)), Asserts: fromPairs(ptr.Value(in.Asserts))}
		saved, err := svc.CreateAPIRequest(r.Context(), httpx.Actor(r), id, in.Path, in.Name, e)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, apispec.FocusApiSaved{Commit: saved.Commit, Branch: saved.Branch, PullUrl: saved.PullURL})
	}))

	mux.Handle("DELETE /api/v1/plans/{planId}/api/request", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		q := r.URL.Query()
		saved, err := svc.DeleteAPIRequest(r.Context(), httpx.Actor(r), id, q.Get("path"), q.Get("sha"))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.FocusApiSaved{Commit: saved.Commit, Branch: saved.Branch, PullUrl: saved.PullURL})
	}))

	mux.Handle("GET /api/v1/plans/{planId}/api/scenario", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		sc, err := svc.APIScenario(r.Context(), httpx.Actor(r), id, r.URL.Query().Get("path"))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusCliScenario{Path: sc.Path, Ref: sc.Ref, Name: sc.Scenario.Name, Steps: make([]apispec.FocusCliStep, len(sc.Scenario.Steps))}
		for i, st := range sc.Scenario.Steps {
			out.Steps[i] = apispec.FocusCliStep{Name: st.Name, Run: st.Run, Exit: st.Exit}
			if st.Expect != "" {
				out.Steps[i].Expect = ptr.To(st.Expect)
			}
		}
		httpx.JSON(w, http.StatusOK, out)
	}))
}

func toPairs(ps []brufile.Pair) []apispec.FocusApiPair {
	out := make([]apispec.FocusApiPair, len(ps))
	for i, p := range ps {
		out[i] = apispec.FocusApiPair{Name: p.Name, Value: p.Value, Enabled: p.Enabled}
	}
	return out
}

func fromPairs(ps []apispec.FocusApiPair) []brufile.Pair {
	out := make([]brufile.Pair, len(ps))
	for i, p := range ps {
		out[i] = brufile.Pair{Name: p.Name, Value: p.Value, Enabled: p.Enabled}
	}
	return out
}
