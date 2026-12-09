// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"net/http"
	"sort"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
)

// registerFocus mounts Focus-wide aggregation endpoints when COLONY_FEATURE_FOCUS is on.
func registerFocus(mux *http.ServeMux, idSvc *identity.Service, pnSvc *plans.Service) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(idSvc, h) }

	// GET /api/v1/focus/attention (docs/27 §12.4): priority-ordered "Needs your attention" items.
	// In F1 (#46): pending delete requests (priority 3) and plans ready for "Mehet" (priority 6).
	mux.Handle("GET /api/v1/focus/attention", wrap(func(w http.ResponseWriter, r *http.Request) {
		actor := httpx.Actor(r)
		list, err := pnSvc.List(r.Context(), actor, "")
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		items := []apispec.FocusAttentionItem{}
		for _, p := range list {
			if p.State == plans.StateCancelled {
				continue
			}
			reqs, err := pnSvc.DeleteRequests(r.Context(), actor, p.ID)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			for _, q := range reqs {
				if q.State != plans.RequestPending {
					continue
				}
				rid := q.ID
				reason := q.Reason
				blocks := append([]string(nil), q.BlockIDs...)
				items = append(items, apispec.FocusAttentionItem{
					Id:              "del:" + q.ID.String(),
					Kind:            apispec.DeleteRequest,
					Priority:        3,
					PlanId:          p.ID,
					PlanRef:         p.Ref(),
					PlanTitle:       p.Title,
					DeleteRequestId: &rid,
					BlockIds:        &blocks,
					Reason:          &reason,
					CreatedAt:       q.CreatedAt,
				})
			}
			if p.State == plans.StateDraft && p.ReadyProposedAt != nil {
				items = append(items, apispec.FocusAttentionItem{
					Id:        "ready:" + p.ID.String(),
					Kind:      apispec.PlanReadyProposed,
					Priority:  6,
					PlanId:    p.ID,
					PlanRef:   p.Ref(),
					PlanTitle: p.Title,
					CreatedAt: *p.ReadyProposedAt,
				})
			}
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].Priority != items[j].Priority {
				return items[i].Priority < items[j].Priority
			}
			return items[i].CreatedAt.After(items[j].CreatedAt)
		})
		httpx.JSON(w, http.StatusOK, apispec.FocusAttentionList{Items: items})
	}))
}
