// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"math"
	"sort"
	"time"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// BudgetOverview returns subscription accounts, daily metrics, overrides, waiting tasks and plan cost estimates.
func (s *Service) BudgetOverview(ctx context.Context, by identity.Actor, planID *ids.ID) (BudgetOverview, error) {
	if err := by.CanWrite(); err != nil {
		return BudgetOverview{}, err
	}
	now := s.Clock.Now()
	wsBudget, err := s.getWorkspaceBudget(ctx, by.WorkspaceID)
	if err != nil {
		return BudgetOverview{}, err
	}
	loc := BudgetLocation(wsBudget.Timezone)
	today := LocalDay(now, loc)

	accts, err := s.Store.ListAccountBudgets(ctx, by.WorkspaceID)
	if err != nil {
		return BudgetOverview{}, err
	}
	overrides, err := s.Store.ListBudgetOverrides(ctx, by.WorkspaceID, planID, 100)
	if err != nil {
		return BudgetOverview{}, err
	}
	agentAccounts, err := s.Store.ListAgentAccounts(ctx, by.WorkspaceID)
	if err != nil {
		return BudgetOverview{}, err
	}
	mapped := map[ids.ID]string{}
	agentsByAccount := map[string][]ids.ID{}
	for _, aa := range agentAccounts {
		mapped[aa.AgentID] = aa.AccountKey
		agentsByAccount[aa.AccountKey] = append(agentsByAccount[aa.AccountKey], aa.AgentID)
	}
	if s.Hosts != nil {
		if assigns, err := s.Hosts.WorkspaceAssignments(ctx, by.WorkspaceID); err == nil {
			for _, as := range assigns {
				if _, explicit := mapped[as.AgentID]; !explicit {
					k, _, _ := s.resolveAgentAccountKey(ctx, by.WorkspaceID, as.AgentID, mapped)
					if k != "" {
						agentsByAccount[k] = append(agentsByAccount[k], as.AgentID)
					}
				}
			}
		}
	}

	var checkPlanID ids.ID
	if planID != nil {
		checkPlanID = *planID
	}
	views := make([]BudgetAccountView, 0, len(accts))
	var alerts []BudgetAlert
	for _, acct := range accts {
		RollAccountSnapshot(wsBudget, &acct, now)
		dec := EvaluateGate(wsBudget, acct, overrides, checkPlanID, 0, false, now)
		status := "ok"
		switch dec.WaitReason {
		case WaitFiveHour:
			status = "five_hour_wait"
		case WaitDaily:
			status = "daily_exhausted"
		case WaitWeekend:
			status = "weekend"
		case WaitReserve:
			status = "reserve_paused"
		}
		agentList := agentsByAccount[acct.AccountKey]
		if agentList == nil {
			agentList = []ids.ID{}
		}
		views = append(views, BudgetAccountView{
			AccountBudget:     acct,
			AgentIDs:          agentList,
			DailyAllowancePct: math.Round(dec.AllowancePct*100) / 100,
			DailyRemainingPct: math.Round(dec.RemainingDailyPct*100) / 100,
			Status:            status,
			WaitUntil:         dec.WaitUntil,
		})
		alerts = append(alerts, currentAccountAlerts(wsBudget, acct, now)...)
	}

	sinceDay := LocalDay(now.AddDate(0, 0, -7), loc)
	metrics, err := s.Store.ListBudgetDaily(ctx, by.WorkspaceID, sinceDay, 200)
	if err != nil {
		return BudgetOverview{}, err
	}

	var waiting []BudgetWaitingItem
	activeRuns, err := s.Store.ListActiveRuns(ctx, by.WorkspaceID)
	if err != nil {
		return BudgetOverview{}, err
	}
	var est *PlanCostEstimate
	for _, r := range activeRuns {
		if planID != nil && *planID != ids.Nil && r.PlanID != *planID {
			continue
		}
		p, err := s.Plans.Get(ctx, by, r.PlanID)
		if err != nil {
			continue
		}
		items, err := s.Store.ListItems(ctx, by.WorkspaceID, r.PlanID)
		if err != nil {
			continue
		}
		for _, it := range items {
			if it.State == StateNew && it.BudgetWaitReason != "" {
				waiting = append(waiting, BudgetWaitingItem{
					ID:         it.ID,
					PlanID:     p.ID,
					PlanRef:    p.Ref(),
					Ref:        Ref(p.Number, it.Number),
					Title:      it.Title,
					Size:       it.Size,
					WaitReason: it.BudgetWaitReason,
					WaitUntil:  it.BudgetWaitUntil,
				})
			}
		}
	}
	if planID != nil && *planID != ids.Nil {
		items, _ := s.Store.ListItems(ctx, by.WorkspaceID, *planID)
		sPct, mPct := s.estimateSizeCosts(ctx, by.WorkspaceID, items)
		e := EstimatePlanCost(*planID, items, sPct, mPct)
		est = &e
	}
	if waiting == nil {
		waiting = []BudgetWaitingItem{}
	}
	if alerts == nil {
		alerts = []BudgetAlert{}
	}
	_ = today
	return BudgetOverview{
		Settings:     wsBudget,
		Accounts:     views,
		Overrides:    overrides,
		DailyMetrics: metrics,
		Alerts:       alerts,
		WaitingItems: waiting,
		PlanEstimate: est,
	}, nil
}

// BudgetExhaustedAttention returns daily exhaustion details for GET /api/v1/focus/attention (priority 8, §12.4).
type BudgetExhaustedAttention struct {
	PlanID       ids.ID
	AccountKey   string
	UsedPct      float64
	AllowancePct float64
	WaitingCount int
	LatestAt     time.Time
}

// planBudgetAttention reports if p has ready items blocked by the daily or
// weekend cap and not dismissed today; items are the plan's, read by the caller.
func (s *Service) planBudgetAttention(ctx context.Context, by identity.Actor, p plans.Plan, items []Item) (*BudgetExhaustedAttention, error) {
	waitCount := 0
	var latest time.Time
	for _, it := range items {
		if it.State == StateNew && (it.BudgetWaitReason == WaitDaily || it.BudgetWaitReason == WaitWeekend) {
			waitCount++
			if it.UpdatedAt.After(latest) {
				latest = it.UpdatedAt
			}
		}
	}
	if waitCount == 0 {
		return nil, nil
	}
	wsBudget, err := s.getWorkspaceBudget(ctx, by.WorkspaceID)
	if err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	today := LocalDay(now, BudgetLocation(wsBudget.Timezone))
	overrides, err := s.Store.ListBudgetOverrides(ctx, by.WorkspaceID, &p.ID, 50)
	if err != nil {
		return nil, err
	}
	for _, o := range overrides {
		if o.Kind == OverrideDismissToday && o.Day == today && (o.PlanID == nil || *o.PlanID == p.ID) {
			return nil, nil
		}
	}
	ov, err := s.BudgetOverview(ctx, by, &p.ID)
	if err != nil {
		return nil, err
	}
	acctKey := ""
	var used, allow float64
	for _, a := range ov.Accounts {
		if a.Status == "daily_exhausted" || a.Status == "weekend" {
			acctKey, used, allow = a.AccountKey, a.DailyUsedPct, a.DailyAllowancePct
			break
		}
	}
	return &BudgetExhaustedAttention{
		PlanID:       p.ID,
		AccountKey:   acctKey,
		UsedPct:      math.Round(used*100) / 100,
		AllowancePct: math.Round(allow*100) / 100,
		WaitingCount: waitCount,
		LatestAt:     latest,
	}, nil
}

// pickWorkerWithBudget evaluates budget gates for free candidates and returns the best worker or wait state.
func (s *Service) pickWorkerWithBudget(ctx context.Context, p plans.Plan, r Run, it Item, allItems []Item, busy map[ids.ID]int, sPct, mPct float64) (identity.Actor, bool, string, *time.Time, error) {
	docs := it.Kind == ItemDocs
	var candidates []ids.ID
	if it.AssigneeID != nil {
		if (docs && !r.IsDocumenter(*it.AssigneeID)) || (!docs && !r.HasWorker(*it.AssigneeID)) {
			return identity.Actor{}, false, WaitNone, nil, nil
		}
		candidates = []ids.ID{*it.AssigneeID}
	} else if docs {
		if r.DocumenterID != nil {
			candidates = []ids.ID{*r.DocumenterID}
		}
	} else {
		candidates = r.WorkerIDs
	}

	cfg := s.supervisor(ctx, r.WorkspaceID)
	var free []identity.Actor
	for _, id := range candidates {
		if busy[id] > 0 {
			continue
		}
		if off, err := s.longOffline(ctx, cfg, id); err != nil {
			return identity.Actor{}, false, WaitNone, nil, err
		} else if off {
			continue
		}
		a, err := s.Actors.ActorByID(ctx, id)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return identity.Actor{}, false, WaitNone, nil, err
		}
		if a.ArchivedAt == nil {
			free = append(free, a)
		}
	}
	if len(free) == 0 {
		return identity.Actor{}, false, WaitNone, nil, nil
	}

	now := s.Clock.Now()
	wsBudget, err := s.getWorkspaceBudget(ctx, r.WorkspaceID)
	if err != nil {
		return identity.Actor{}, false, WaitNone, nil, err
	}
	overrides, err := s.Store.ListBudgetOverrides(ctx, r.WorkspaceID, &p.ID, 100)
	if err != nil {
		return identity.Actor{}, false, WaitNone, nil, err
	}
	agentAccounts, err := s.Store.ListAgentAccounts(ctx, r.WorkspaceID)
	if err != nil {
		return identity.Actor{}, false, WaitNone, nil, err
	}
	mapped := map[ids.ID]string{}
	for _, aa := range agentAccounts {
		mapped[aa.AgentID] = aa.AccountKey
	}

	estPct := sPct
	hasSmallerReady := false
	if it.Size == SizeM {
		estPct = mPct
		for _, other := range allItems {
			if other.State == StateNew && other.Size == SizeS {
				hasSmallerReady = true
				break
			}
		}
	}

	type scored struct {
		actor     identity.Actor
		order     int
		remaining float64
		hasLimit  bool
	}
	var allowed []scored
	firstBlockReason := WaitNone
	var firstBlockUntil *time.Time

	for idx, w := range free {
		acctKey, _, _ := s.resolveAgentAccountKey(ctx, r.WorkspaceID, w.ID, mapped)
		if acctKey == "" {
			allowed = append(allowed, scored{actor: w, order: idx, remaining: math.MaxFloat64})
			continue
		}
		acct, gerr := s.Store.GetAccountBudget(ctx, r.WorkspaceID, acctKey)
		if errors.Is(gerr, db.ErrNotFound) {
			allowed = append(allowed, scored{actor: w, order: idx, remaining: math.MaxFloat64})
			continue
		}
		if gerr != nil {
			return identity.Actor{}, false, WaitNone, nil, gerr
		}
		dec := EvaluateGate(wsBudget, acct, overrides, p.ID, estPct, hasSmallerReady, now)
		if dec.Allowed {
			allowed = append(allowed, scored{actor: w, order: idx, remaining: dec.RemainingDailyPct, hasLimit: true})
		} else if firstBlockReason == WaitNone {
			firstBlockReason = dec.WaitReason
			firstBlockUntil = dec.WaitUntil
		}
	}
	if len(allowed) == 0 {
		return identity.Actor{}, false, firstBlockReason, firstBlockUntil, nil
	}
	sort.SliceStable(allowed, func(i, j int) bool {
		if allowed[i].remaining != allowed[j].remaining {
			return allowed[i].remaining > allowed[j].remaining
		}
		return allowed[i].order < allowed[j].order
	})
	return allowed[0].actor, true, WaitNone, nil, nil
}
