// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/ids"
)

// registerFocus mounts Focus-wide aggregation endpoints when COLONY_FEATURE_FOCUS is on.
func registerFocus(mux *http.ServeMux, idSvc *identity.Service, pnSvc *plans.Service, wkSvc *work.Service, qSvc *question.Service, clk clock.Clock) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(idSvc, h) }

	// GET /api/v1/focus/attention (docs/27 §12.4): priority-ordered "Needs your attention" items.
	// In F1 (#46): pending delete requests (priority 3) and plans ready for "Mehet" (priority 6).
	// In F2 (#47): items past the human round limit (1), a breakdown to approve (2), items waiting
	// for a human's review, test or merge (4; manual until parts 8, 9 and 12), blocked items (5).
	// In F5 (#56): a paused plan (1).
	// Part 7b: the orchestrator's daily digest of answers from the plan (9).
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
			more, err := workAttention(r, actor, wkSvc, p)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			items = append(items, more...)
			if d := questionDigest(r, actor, qSvc, p, clk.Now()); d != nil {
				items = append(items, *d)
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

// workAttention lists a plan's work items a human must act on (12.4).
func workAttention(r *http.Request, actor identity.Actor, wkSvc *work.Service, p plans.Plan) ([]apispec.FocusAttentionItem, error) {
	run, err := wkSvc.GetRun(r.Context(), actor, p.ID)
	if errors.Is(err, work.ErrRunNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []apispec.FocusAttentionItem
	if p.State == plans.StateBreakdown && run.BreakdownState == work.BreakdownProposed && run.BreakdownProposedAt != nil {
		out = append(out, apispec.FocusAttentionItem{Id: "breakdown:" + p.ID.String(), Kind: apispec.BreakdownProposed, Priority: 2,
			PlanId: p.ID, PlanRef: p.Ref(), PlanTitle: p.Title, CreatedAt: *run.BreakdownProposedAt})
	}
	if p.State == plans.StatePaused {
		// The plan is paused (11): by the server, the supervisor or a human;
		// only a human resumes it. The reason is the last pause signal.
		item := apispec.FocusAttentionItem{Id: "paused:" + p.ID.String(), Kind: apispec.PlanPaused, Priority: 1,
			PlanId: p.ID, PlanRef: p.Ref(), PlanTitle: p.Title, CreatedAt: p.UpdatedAt}
		sigs, err := wkSvc.Signals(r.Context(), actor, p.ID)
		if err != nil {
			return nil, err
		}
		for i := len(sigs) - 1; i >= 0; i-- {
			if sigs[i].Pauses() {
				reason := sigs[i].Note
				item.Reason = &reason
				break
			}
		}
		out = append(out, item)
	}
	if run.FinalPRURL != "" && p.State == plans.StateInProgress {
		// The final pull request waits for a human merge (9.2, D-27).
		url := run.FinalPRURL
		out = append(out, apispec.FocusAttentionItem{Id: "final_pr:" + p.ID.String(), Kind: apispec.WorkFinalPr, Priority: 7,
			PlanId: p.ID, PlanRef: p.Ref(), PlanTitle: p.Title, Reason: &url, CreatedAt: run.UpdatedAt})
	}
	items, _, err := wkSvc.List(r.Context(), actor, p.ID)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		var kind apispec.FocusAttentionItemKind
		prio := 4
		switch {
		case it.Rounds >= work.HumanFixRounds && !it.Done():
			kind, prio = apispec.WorkRounds, 1
		case it.State == work.StateReview && it.ReviewerID != nil:
			continue // the plan's reviewer has it (9.1); no human card
		case it.State == work.StateReview:
			kind = apispec.WorkReview
		case it.State == work.StateTest:
			kind = apispec.WorkTest
		case it.State == work.StateIntegration && it.PRNumber > 0:
			continue // the server integrates it (9.2): its pull request is open
		case it.State == work.StateIntegration:
			kind = apispec.WorkIntegration
		case it.State == work.StateBlocked:
			kind, prio = apispec.WorkBlocked, 5
		default:
			continue
		}
		id, ref, title := it.ID, work.Ref(p.Number, it.Number), it.Title
		item := apispec.FocusAttentionItem{Id: string(kind) + ":" + it.ID.String(), Kind: kind, Priority: prio, PlanId: p.ID,
			PlanRef: p.Ref(), PlanTitle: p.Title, WorkItemId: &id, WorkItemRef: &ref, WorkItemTitle: &title, CreatedAt: it.UpdatedAt}
		if it.State == work.StateBlocked {
			reason := it.BlockedReason
			item.Reason = &reason
		}
		out = append(out, item)
	}
	if p.State == plans.StateInProgress {
		if b, err := wkSvc.PlanBudgetAttention(r.Context(), actor, p); err == nil && b != nil {
			reason := fmt.Sprintf("%.0f/%.0f%% · %d", b.UsedPct, b.AllowancePct, b.WaitingCount)
			wc := b.WaitingCount
			it := apispec.FocusAttentionItem{
				Id:                 "budget:" + p.ID.String(),
				Kind:               apispec.WorkBudgetExhausted,
				Priority:           8,
				PlanId:             p.ID,
				PlanRef:            p.Ref(),
				PlanTitle:          p.Title,
				Reason:             &reason,
				BudgetUsedPct:      &b.UsedPct,
				BudgetAllowancePct: &b.AllowancePct,
				WaitingCount:       &wc,
				CreatedAt:          b.LatestAt,
			}
			if b.AccountKey != "" {
				ak := b.AccountKey
				it.AccountKey = &ak
			}
			out = append(out, it)
		}
	}
	return out, nil
}

// digestWindow is how far back the daily digest of answers from the plan
// looks (docs/27 7.4/8).
const digestWindow = 24 * time.Hour

// questionDigest is the orchestrator's daily digest card of a plan (7.4/8,
// 12.4/9): its answers from the plan in the last day not yet marked wrong.
// Humans only; agents do not review the orchestrator.
func questionDigest(r *http.Request, actor identity.Actor, qSvc *question.Service, p plans.Plan, now time.Time) *apispec.FocusAttentionItem {
	if qSvc == nil || actor.Kind == identity.KindAgent {
		return nil
	}
	list, err := qSvc.ListByPlan(r.Context(), actor, p.ID)
	if err != nil {
		return nil
	}
	var qids []ids.ID
	var newest time.Time
	for _, q := range list {
		if q.State != question.StateAnswered || !q.FromPlan || q.FlaggedAt != nil || q.AnsweredAt == nil {
			continue
		}
		if now.Sub(*q.AnsweredAt) > digestWindow {
			continue
		}
		qids = append(qids, q.ID)
		if q.AnsweredAt.After(newest) {
			newest = *q.AnsweredAt
		}
	}
	if len(qids) == 0 {
		return nil
	}
	n := len(qids)
	return &apispec.FocusAttentionItem{
		Id:           "qdigest:" + p.ID.String(),
		Kind:         apispec.QuestionDigest,
		Priority:     9,
		PlanId:       p.ID,
		PlanRef:      p.Ref(),
		PlanTitle:    p.Title,
		WaitingCount: &n,
		QuestionIds:  &qids,
		CreatedAt:    newest,
	}
}
