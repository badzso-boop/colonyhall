// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"net/http"
	"sort"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/ptr"
)

// registerFocus mounts Focus-wide aggregation endpoints when COLONY_FEATURE_FOCUS is on.
func registerFocus(mux *http.ServeMux, idSvc *identity.Service, pnSvc *plans.Service, pjSvc *projects.Service, wkSvc *work.Service, dpSvc *deploy.Service, qSvc *question.Service, clk clock.Clock) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(idSvc, h) }

	// GET /api/v1/focus/attention (docs/27 §12.4): priority-ordered "Needs your attention" items.
	// The plans module gives the delete requests (3) and the plans ready for
	// "Mehet" (6), the work module its cards (work.Attention), the deploy
	// module the deploys waiting for approval (3), the question module the
	// daily digest of answers from the plan (9, part 7b). Each is read once
	// for the workspace, not per plan.
	mux.Handle("GET /api/v1/focus/attention", wrap(func(w http.ResponseWriter, r *http.Request) {
		items, err := focusAttention(r, httpx.Actor(r), pnSvc, wkSvc, dpSvc, qSvc, clk.Now())
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		rules, err := rulesProposalCards(r, httpx.Actor(r), pjSvc)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		items = append(items, rules...)
		sort.Slice(items, func(i, j int) bool {
			if items[i].Priority != items[j].Priority {
				return items[i].Priority < items[j].Priority
			}
			return items[i].CreatedAt.After(items[j].CreatedAt)
		})
		httpx.JSON(w, http.StatusOK, apispec.FocusAttentionList{Items: items})
	}))
}

func focusAttention(r *http.Request, actor identity.Actor, pnSvc *plans.Service, wkSvc *work.Service, dpSvc *deploy.Service, qSvc *question.Service, now time.Time) ([]apispec.FocusAttentionItem, error) {
	ctx := r.Context()
	list, err := pnSvc.List(ctx, actor, "")
	if err != nil {
		return nil, err
	}
	live := make([]plans.Plan, 0, len(list))
	planByID := make(map[ids.ID]plans.Plan, len(list))
	for _, p := range list {
		planByID[p.ID] = p
		if p.State != plans.StateCancelled {
			live = append(live, p)
		}
	}
	items := []apispec.FocusAttentionItem{}
	card := func(id string, kind apispec.FocusAttentionItemKind, prio int, p plans.Plan) apispec.FocusAttentionItem {
		return apispec.FocusAttentionItem{Id: id, Kind: kind, Priority: prio, PlanId: p.ID, PlanRef: p.Ref(), PlanTitle: p.Title}
	}

	reqs, err := pnSvc.PendingDeleteRequests(ctx, actor)
	if err != nil {
		return nil, err
	}
	for _, q := range reqs {
		p, ok := planByID[q.PlanID]
		if !ok || p.State == plans.StateCancelled {
			continue
		}
		c := card("del:"+q.ID.String(), apispec.DeleteRequest, 3, p)
		c.DeleteRequestId, c.BlockIds, c.Reason = ptr.To(q.ID), ptr.To(append([]string(nil), q.BlockIDs...)), ptr.To(q.Reason)
		c.CreatedAt = q.CreatedAt
		items = append(items, c)
	}
	for _, p := range live {
		if p.State == plans.StateDraft && p.ReadyProposedAt != nil {
			c := card("ready:"+p.ID.String(), apispec.PlanReadyProposed, 6, p)
			c.CreatedAt = *p.ReadyProposedAt
			items = append(items, c)
		}
	}

	cards, err := wkSvc.Attention(ctx, actor, live)
	if err != nil {
		return nil, err
	}
	for _, a := range cards {
		c := card(a.Key, apispec.FocusAttentionItemKind(a.Kind), a.Priority, a.Plan)
		c.CreatedAt, c.Reason = a.CreatedAt, a.Reason
		if a.Item != nil {
			c.WorkItemId, c.WorkItemRef, c.WorkItemTitle = ptr.To(a.Item.ID), ptr.To(work.Ref(a.Plan.Number, a.Item.Number)), ptr.To(a.Item.Title)
		}
		if b := a.Budget; b != nil {
			c.BudgetUsedPct, c.BudgetAllowancePct, c.WaitingCount = ptr.To(b.UsedPct), ptr.To(b.AllowancePct), ptr.To(b.WaitingCount)
			if b.AccountKey != "" {
				c.AccountKey = ptr.To(b.AccountKey)
			}
		}
		items = append(items, c)
	}

	if dpSvc != nil && actor.Kind == identity.KindHuman {
		pending, err := dpSvc.ListAwaitingApproval(ctx, actor)
		if err != nil {
			return nil, err
		}
		for _, d := range pending {
			planRef, planTitle := d.EnvironmentName, d.GitRef
			p := plans.Plan{ID: ids.Nil}
			if d.PlanID != nil {
				if pl, ok := planByID[*d.PlanID]; ok {
					p, planRef, planTitle = pl, pl.Ref(), pl.Title
				}
			}
			c := apispec.FocusAttentionItem{Id: "deploy:" + d.ID.String(), Kind: apispec.DeployApproval, Priority: 3,
				PlanId: p.ID, PlanRef: planRef, PlanTitle: planTitle, CreatedAt: d.CreatedAt}
			c.DeployId, c.ProjectId, c.EnvironmentName, c.GitRef = ptr.To(d.ID), ptr.To(d.ProjectID), ptr.To(d.EnvironmentName), ptr.To(d.GitRef)
			c.Reason = ptr.To(d.EnvironmentName + " · " + d.GitRef)
			items = append(items, c)
		}
	}
	digests, err := questionDigests(r, actor, qSvc, planByID, now)
	if err != nil {
		return nil, err
	}
	return append(items, digests...), nil
}

// digestWindow is how far back the daily digest of answers from the plan
// looks (docs/27 7.4/8).
const digestWindow = 24 * time.Hour

// questionDigests are the orchestrator's daily digest cards (7.4/8, 12.4/9):
// per live plan, its answers from the plan in the last day not yet marked
// wrong. Humans only; agents do not review the orchestrator.
func questionDigests(r *http.Request, actor identity.Actor, qSvc *question.Service, planByID map[ids.ID]plans.Plan, now time.Time) ([]apispec.FocusAttentionItem, error) {
	if qSvc == nil || actor.Kind == identity.KindAgent {
		return nil, nil
	}
	answers, err := qSvc.PlanAnswersSince(r.Context(), actor, now.Add(-digestWindow))
	if err != nil {
		return nil, err
	}
	byPlan := map[ids.ID]*apispec.FocusAttentionItem{}
	var order []ids.ID
	for _, q := range answers { // newest answer first
		p, ok := planByID[*q.PlanID]
		if !ok || p.State == plans.StateCancelled {
			continue
		}
		c := byPlan[p.ID]
		if c == nil {
			c = &apispec.FocusAttentionItem{Id: "qdigest:" + p.ID.String(), Kind: apispec.QuestionDigest, Priority: 9,
				PlanId: p.ID, PlanRef: p.Ref(), PlanTitle: p.Title, CreatedAt: *q.AnsweredAt,
				WaitingCount: ptr.To(0), QuestionIds: ptr.To([]ids.ID{})}
			byPlan[p.ID] = c
			order = append(order, p.ID)
		}
		*c.QuestionIds = append(*c.QuestionIds, q.ID)
		*c.WaitingCount++
	}
	out := make([]apispec.FocusAttentionItem, 0, len(order))
	for _, id := range order {
		out = append(out, *byPlan[id])
	}
	return out, nil
}

// rulesProposalCards are the open rules proposals waiting for a decision
// (docs/27 6.2, 13.17): one card per project, for the admins who decide.
// The card has no plan; its plan_ref is the project's name.
func rulesProposalCards(r *http.Request, actor identity.Actor, pjSvc *projects.Service) ([]apispec.FocusAttentionItem, error) {
	if pjSvc == nil || actor.Kind != identity.KindHuman || !actor.IsActiveAdmin() {
		return nil, nil
	}
	ctx := r.Context()
	list, err := pjSvc.List(ctx, actor, false)
	if err != nil {
		return nil, err
	}
	var out []apispec.FocusAttentionItem
	for _, p := range list {
		open, err := pjSvc.Proposals(ctx, actor, p.ID, projects.ProposalOpen)
		if err != nil {
			return nil, err
		}
		if len(open) == 0 {
			continue
		}
		oldest := open[0].CreatedAt
		for _, pr := range open {
			if pr.CreatedAt.Before(oldest) {
				oldest = pr.CreatedAt
			}
		}
		c := apispec.FocusAttentionItem{Id: "rules:" + p.ID.String(), Kind: apispec.RulesProposals, Priority: 8,
			PlanId: ids.Nil, PlanRef: p.Name, PlanTitle: p.Description, CreatedAt: oldest}
		c.ProjectId, c.WaitingCount = ptr.To(p.ID), ptr.To(len(open))
		out = append(out, c)
	}
	return out, nil
}
