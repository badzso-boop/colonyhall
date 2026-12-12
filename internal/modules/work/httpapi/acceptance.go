// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ptr"
	"colonyhall/internal/platform/textutil"
)

// registerAcceptanceRoutes mounts a plan's acceptance (docs/27 10.4, part
// 12b): the human's decision and the list of decisions.
func registerAcceptanceRoutes(mux *http.ServeMux, svc *work.Service, wrap func(http.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/v1/plans/{planId}/acceptances", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		var in apispec.FocusAcceptanceInput
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		pts := ptr.Value(in.Points)
		points := make([]work.AcceptancePoint, len(pts))
		for i, p := range pts {
			points[i] = work.AcceptancePoint{Ref: p.Ref, OK: p.Ok, Note: ptr.Value(p.Note)}
		}
		a, err := svc.Accept(r.Context(), httpx.Actor(r), id, work.AcceptanceInput{Accept: in.Accept, Note: ptr.Value(in.Note), Points: points})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, ToAcceptance(a))
	}))

	mux.Handle("GET /api/v1/plans/{planId}/acceptances", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		list, err := svc.Acceptances(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusAcceptanceList{Items: make([]apispec.FocusAcceptance, len(list))}
		for i, a := range list {
			out.Items[i] = ToAcceptance(a)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))
}

// ToAcceptance converts a human's acceptance decision.
func ToAcceptance(a work.Acceptance) apispec.FocusAcceptance {
	points := make([]apispec.FocusAcceptancePoint, len(a.Points))
	for i, p := range a.Points {
		points[i] = apispec.FocusAcceptancePoint{Ref: p.Ref, Ok: p.OK, Note: textutil.EmptyAsNull(p.Note)}
	}
	return apispec.FocusAcceptance{Id: a.ID, PlanId: a.PlanID, DecidedBy: a.DecidedBy, Accept: a.Accept, Note: a.Note, Points: points,
		CreatedAt: a.CreatedAt}
}
