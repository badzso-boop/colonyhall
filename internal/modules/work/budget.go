// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

func (s *Service) getWorkspaceBudget(ctx context.Context, wsID ids.ID) (WorkspaceBudget, error) {
	b, err := s.Store.GetWorkspaceBudget(ctx, wsID)
	if errors.Is(err, db.ErrNotFound) {
		return DefaultWorkspaceBudget(wsID, s.Clock.Now()), nil
	}
	b.Supervisor = b.Supervisor.orDefault()
	return b, err
}

func (s *Service) resolveAgentAccountKey(ctx context.Context, wsID, agentID ids.ID, mapped map[ids.ID]string) (string, string, ids.ID) {
	if k, ok := mapped[agentID]; ok && k != "" {
		return k, "", ids.Nil
	}
	if s.Hosts == nil {
		return "", "", ids.Nil
	}
	as, err := s.Hosts.Assignment(ctx, agentID)
	if err != nil {
		return "", "", ids.Nil
	}
	h, err := s.Hosts.HostByID(ctx, as.HostID)
	if err == nil {
		for _, ba := range h.Report.BudgetAccounts {
			if strings.EqualFold(ba.Client, as.Client) && ba.AccountKey != "" {
				return ba.AccountKey, as.Client, as.HostID
			}
		}
	}
	return DefaultAccountKey(as.HostID, as.Client), as.Client, as.HostID
}

// estimateSizeCosts returns average measured weekly % consumed per S/M item over the last 30 days.
func (s *Service) estimateSizeCosts(ctx context.Context, wsID ids.ID, items []Item) (float64, float64) {
	if s.Runs == nil {
		return 0, 0
	}
	runsList, err := s.Runs.MeasuredRunsSince(ctx, wsID, s.Clock.Now().AddDate(0, 0, -30))
	if err != nil || len(runsList) == 0 {
		return 0, 0
	}
	sizeByThread := map[ids.ID]string{}
	for _, it := range items {
		if it.ThreadRootID != nil {
			sizeByThread[*it.ThreadRootID] = it.Size
		}
	}
	perThread := map[ids.ID]float64{}
	var anySum float64
	var anyCount int
	for _, r := range runsList {
		if r.WeeklyDeltaPct > 0 {
			anySum += r.WeeklyDeltaPct
			anyCount++
			if r.ThreadRootID != ids.Nil {
				perThread[r.ThreadRootID] += r.WeeklyDeltaPct
			}
		}
	}
	var sSum, mSum float64
	var sCnt, mCnt int
	for tid, total := range perThread {
		switch sizeByThread[tid] {
		case SizeS:
			sSum += total
			sCnt++
		case SizeM:
			mSum += total
			mCnt++
		}
	}
	var sAvg, mAvg float64
	if sCnt > 0 {
		sAvg = sSum / float64(sCnt)
	}
	if mCnt > 0 {
		mAvg = mSum / float64(mCnt)
	}
	if sAvg == 0 && anyCount > 0 {
		avgRun := anySum / float64(anyCount)
		sAvg = avgRun * 4
		if mAvg == 0 {
			mAvg = avgRun * 8
		}
	} else if mAvg == 0 && sAvg > 0 {
		mAvg = sAvg * 2
	}
	return sAvg, mAvg
}

func roundPct(pct float64) float64 {
	return math.Round(min(max(pct, 0), 100)*100) / 100
}

// SyncHostQuotas ingests a guard's HostReport quotas per subscription account and resumes waiting plans.
func (s *Service) SyncHostQuotas(ctx context.Context, h hosts.Host, r hosts.Report) error {
	now := s.Clock.Now()
	wsBudget, err := s.getWorkspaceBudget(ctx, h.WorkspaceID)
	if err != nil {
		return err
	}

	type quotaUpdate struct {
		accountKey string
		client     string
		label      string
		fiveHour   float64
		fiveReset  *time.Time
		sevenDay   float64
		sevenReset *time.Time
		warnPct    int
		reservePct int
		paused     bool
	}
	var updates []quotaUpdate
	seenClient := map[string]bool{}
	for _, ba := range r.BudgetAccounts {
		c := strings.ToLower(strings.TrimSpace(ba.Client))
		seenClient[c] = true
		label := textutil.Fit(ba.AccountKey, 120)
		if ba.Label != nil && strings.TrimSpace(*ba.Label) != "" {
			label = textutil.Fit(*ba.Label, 120)
		}
		var fhPct, sdPct float64
		if ba.FiveHourUtilization != nil {
			fhPct = roundPct(*ba.FiveHourUtilization * 100)
		}
		if ba.SevenDayUtilization != nil {
			sdPct = roundPct(*ba.SevenDayUtilization * 100)
		}
		warn, reserve := wsBudget.FiveHourStartLimit, wsBudget.WeeklyReserve
		if ba.WarnPct != nil && *ba.WarnPct > 0 {
			warn = *ba.WarnPct
		}
		if ba.ReservePct != nil && *ba.ReservePct > 0 {
			reserve = *ba.ReservePct
		}
		updates = append(updates, quotaUpdate{
			accountKey: ba.AccountKey,
			client:     c,
			label:      label,
			fiveHour:   fhPct,
			fiveReset:  ba.FiveHourResetsAt,
			sevenDay:   sdPct,
			sevenReset: ba.SevenDayResetsAt,
			warnPct:    warn,
			reservePct: reserve,
			paused:     ba.Paused != nil && *ba.Paused,
		})
	}
	if r.ClaudeLimits != nil && !seenClient["claude-code"] {
		u := quotaUpdate{
			accountKey: DefaultAccountKey(h.ID, "claude-code"),
			client:     "claude-code",
			label:      textutil.Fit(h.Name+" (Claude)", 120),
			warnPct:    wsBudget.FiveHourStartLimit,
			reservePct: wsBudget.WeeklyReserve,
			paused:     r.ClaudeLimits.Paused != nil && *r.ClaudeLimits.Paused,
		}
		if r.ClaudeLimits.RateLimitWarn != nil && *r.ClaudeLimits.RateLimitWarn > 0 {
			u.warnPct = *r.ClaudeLimits.RateLimitWarn
		}
		if r.ClaudeLimits.RateLimitReserve != nil && *r.ClaudeLimits.RateLimitReserve > 0 {
			u.reservePct = *r.ClaudeLimits.RateLimitReserve
		}
		if r.ClaudeLimits.FiveHour != nil {
			u.fiveHour = roundPct(float64(r.ClaudeLimits.FiveHour.Utilization) * 100)
			u.fiveReset = r.ClaudeLimits.FiveHour.ResetsAt
		}
		if r.ClaudeLimits.SevenDay != nil {
			u.sevenDay = roundPct(float64(r.ClaudeLimits.SevenDay.Utilization) * 100)
			u.sevenReset = r.ClaudeLimits.SevenDay.ResetsAt
		}
		updates = append(updates, u)
	}
	if len(r.AgyUsage) > 0 && !seenClient["antigravity"] {
		u := quotaUpdate{
			accountKey: DefaultAccountKey(h.ID, "antigravity"),
			client:     "antigravity",
			label:      textutil.Fit(h.Name+" (Antigravity)", 120),
			warnPct:    wsBudget.FiveHourStartLimit,
			reservePct: wsBudget.WeeklyReserve,
		}
		for _, g := range r.AgyUsage {
			if g.FiveHour != nil {
				pct := roundPct((1 - float64(g.FiveHour.Remaining)) * 100)
				if pct >= u.fiveHour {
					u.fiveHour = pct
					u.fiveReset = g.FiveHour.ResetsAt
				}
			}
			if g.Weekly != nil {
				pct := roundPct((1 - float64(g.Weekly.Remaining)) * 100)
				if pct >= u.sevenDay {
					u.sevenDay = pct
					u.sevenReset = g.Weekly.ResetsAt
				}
			}
		}
		updates = append(updates, u)
	}
	if len(updates) == 0 {
		return nil
	}

	var shouldSchedule bool
	var signals []BudgetAlert
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		var evs []eventlog.Event
		for _, u := range updates {
			acct, gerr := s.Store.GetAccountBudget(ctx, h.WorkspaceID, u.accountKey)
			if errors.Is(gerr, db.ErrNotFound) {
				acct = AccountBudget{
					ID:          s.IDs.New(),
					WorkspaceID: h.WorkspaceID,
					AccountKey:  u.accountKey,
				}
			} else if gerr != nil {
				return nil, gerr
			}
			prevFiveHour := acct.FiveHourPct
			hid := h.ID
			acct.Client = u.client
			acct.Label = u.label
			acct.HostID = &hid
			acct.FiveHourPct = u.fiveHour
			acct.FiveHourResetsAt = u.fiveReset
			acct.SevenDayPct = u.sevenDay
			acct.SevenDayResetsAt = u.sevenReset
			acct.WarnPct = u.warnPct
			acct.ReservePct = u.reservePct
			acct.Paused = u.paused
			acct.UpdatedAt = now
			dayChanged, fhReset := RollAccountSnapshot(wsBudget, &acct, now)
			if dayChanged || fhReset || u.fiveHour < prevFiveHour {
				shouldSchedule = true
			}
			alerts := evaluateAccountAlerts(wsBudget, &acct, now)
			signals = append(signals, alerts...)
			if err := s.Store.UpsertAccountBudget(ctx, acct); err != nil {
				return nil, err
			}
		}
		if err := s.budgetAlertsToPlans(ctx, h.WorkspaceID, signals); err != nil {
			return nil, err
		}
		for _, sig := range signals {
			ev, err := eventlog.NewEvent(s.IDs.New(), h.WorkspaceID, EventBudgetSignal, ids.Nil, ids.Nil, "budget", ids.Nil,
				BudgetEvent{AccountKey: sig.AccountKey, Kind: sig.Kind, Note: sig.Message}, now)
			if err != nil {
				return nil, err
			}
			evs = append(evs, ev)
		}
		return evs, nil
	})
	if err != nil {
		return err
	}
	if shouldSchedule {
		_, _ = s.rescheduleWorkspace(ctx, h.WorkspaceID)
	}
	return nil
}

// budgetAlertsToPlans hands an account's budget alerts (18, 7.7: the
// weekly quota over 60% midweek, the daily cap three days in a row) to the
// running plans whose agents use the account: a human's signal (11) in
// the plan's combined notice, and the plan's supervisor agent, when it has
// one, is woken to judge whether the plan's pace is a problem. It must run
// in inTx.
func (s *Service) budgetAlertsToPlans(ctx context.Context, ws ids.ID, alerts []BudgetAlert) error {
	if len(alerts) == 0 {
		return nil
	}
	runsList, err := s.Store.ListActiveRuns(ctx, ws)
	if err != nil {
		return err
	}
	bound, err := s.Store.ListAgentAccounts(ctx, ws)
	if err != nil {
		return err
	}
	mapped := map[ids.ID]string{}
	for _, aa := range bound {
		mapped[aa.AgentID] = aa.AccountKey
	}
	for _, r := range runsList {
		by := identity.Actor{ID: r.ApprovedBy, WorkspaceID: ws, Kind: identity.KindHuman}
		p, err := s.Plans.Get(ctx, by, r.PlanID)
		if errors.Is(err, plans.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if !p.Running() {
			continue
		}
		agents := append([]ids.ID{r.OrchestratorID}, r.WorkerIDs...)
		agents = append(append(agents, r.ReviewerIDs...), r.TesterIDs...)
		if r.DocumenterID != nil {
			agents = append(agents, *r.DocumenterID)
		}
		uses := map[string]bool{}
		for _, id := range agents {
			if key, _, _ := s.resolveAgentAccountKey(ctx, ws, id, mapped); key != "" {
				uses[key] = true
			}
		}
		for _, a := range alerts {
			if !uses[a.AccountKey] {
				continue
			}
			key := clip("account:"+a.Kind+":"+a.AccountKey+":"+a.Day, 200)
			ok, err := s.signal(ctx, by, p, r, nil, SignalBudget, key, TargetHuman, a.Message)
			if err != nil {
				return err
			}
			if ok {
				body := fmt.Sprintf("Budget (%s) on %s: %s The human gets it in the combined notice; judge whether the plan's pace is a problem.",
					a.Kind, p.Ref(), a.Message)
				if err := s.wakeSupervisor(ctx, r, p, p.ThreadRootID, body); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// recordRunDelta attributes a run's measured weekly quota delta to its subscription account and daily ledger.
func (s *Service) recordRunDelta(ctx context.Context, wsID, agentID ids.ID, accountKey string, planID ids.ID, deltaPct float64) error {
	if deltaPct <= 0 {
		return nil
	}
	now := s.Clock.Now()
	wsBudget, err := s.getWorkspaceBudget(ctx, wsID)
	if err != nil {
		return err
	}
	loc := BudgetLocation(wsBudget.Timezone)
	today := LocalDay(now, loc)

	if accountKey == "" {
		aa, err := s.Store.ListAgentAccounts(ctx, wsID)
		if err == nil {
			for _, a := range aa {
				if a.AgentID == agentID {
					accountKey = a.AccountKey
					break
				}
			}
		}
		if accountKey == "" {
			k, _, _ := s.resolveAgentAccountKey(ctx, wsID, agentID, nil)
			accountKey = k
		}
	}
	if accountKey == "" {
		return nil
	}

	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		acct, err := s.Store.GetAccountBudget(ctx, wsID, accountKey)
		if errors.Is(err, db.ErrNotFound) {
			acct = AccountBudget{
				ID:          s.IDs.New(),
				WorkspaceID: wsID,
				AccountKey:  accountKey,
				Client:      "claude-code",
				Label:       accountKey,
				WarnPct:     wsBudget.FiveHourStartLimit,
				ReservePct:  wsBudget.WeeklyReserve,
			}
		} else if err != nil {
			return nil, err
		}
		RollAccountSnapshot(wsBudget, &acct, now)
		overrunDelta := 0.0
		if acct.DailyUsedPct >= acct.DailyAllowancePct {
			overrunDelta = deltaPct
		} else if acct.DailyUsedPct+deltaPct > acct.DailyAllowancePct {
			overrunDelta = (acct.DailyUsedPct + deltaPct) - acct.DailyAllowancePct
		}
		acct.DailyUsedPct += deltaPct
		acct.DailyOverrunPct += overrunDelta
		acct.SevenDayPct = min(100, acct.SevenDayPct+deltaPct)
		acct.UpdatedAt = now
		if err := s.Store.UpsertAccountBudget(ctx, acct); err != nil {
			return nil, err
		}
		var planPtr *ids.ID
		planKey := ids.Nil
		if planID != ids.Nil {
			cp := planID
			planPtr, planKey = &cp, planID
		}
		if err := s.Store.AddBudgetDaily(ctx, BudgetDaily{
			ID:          s.IDs.New(),
			WorkspaceID: wsID,
			Day:         today,
			AccountKey:  accountKey,
			PlanKey:     planKey,
			PlanID:      planPtr,
			UsedPct:     deltaPct,
			OverrunPct:  overrunDelta,
			UpdatedAt:   now,
		}); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

// BudgetLoop ticks TickDueWorkspaces every interval until ctx ends (caller passes system.Context).
func (s *Service) BudgetLoop(ctx context.Context, interval time.Duration, logf func(msg string, args ...any)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n, err := s.TickBudget(ctx); err != nil && ctx.Err() == nil {
			logf("work: budget tick failed", "err", err)
		} else if n > 0 {
			logf("work: budget resumed plans", "assigned", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// TickBudget checks day rollovers and 5h resets across workspaces and wakes ready items.
func (s *Service) TickBudget(ctx context.Context) (int, error) {
	accts, err := s.Store.ListAllAccountBudgets(ctx)
	if err != nil {
		return 0, err
	}
	activeWS, err := s.Store.ListAllActiveRunWorkspaces(ctx)
	if err != nil {
		return 0, err
	}
	seenWS := map[ids.ID]bool{}
	for _, wsID := range activeWS {
		seenWS[wsID] = true
	}
	for _, a := range accts {
		seenWS[a.WorkspaceID] = true
	}
	assigned := 0
	for wsID := range seenWS {
		n, err := s.rescheduleWorkspace(db.WithWorkspace(ctx, wsID), wsID)
		if err != nil {
			return assigned, err
		}
		assigned += n
	}
	return assigned, nil
}

func (s *Service) rescheduleWorkspace(ctx context.Context, wsID ids.ID) (int, error) {
	now := s.Clock.Now()
	wsBudget, err := s.getWorkspaceBudget(ctx, wsID)
	if err != nil {
		return 0, err
	}
	accts, err := s.Store.ListAccountBudgets(ctx, wsID)
	if err != nil {
		return 0, err
	}
	assigned := 0
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		var evs []eventlog.Event
		for i := range accts {
			dayChanged, fhReset := RollAccountSnapshot(wsBudget, &accts[i], now)
			if dayChanged || fhReset {
				accts[i].UpdatedAt = now
				if err := s.Store.UpsertAccountBudget(ctx, accts[i]); err != nil {
					return nil, err
				}
			}
		}
		runsList, err := s.Store.ListActiveRuns(ctx, wsID)
		if err != nil {
			return nil, err
		}
		for _, r := range runsList {
			sys := identity.Actor{ID: r.ApprovedBy, WorkspaceID: wsID, Kind: identity.KindHuman}
			p, err := s.Plans.Get(ctx, sys, r.PlanID)
			if err != nil || p.State != plans.StateInProgress {
				continue
			}
			more, err := s.schedule(ctx, p, r, sys)
			if err != nil {
				return nil, err
			}
			for _, ev := range more {
				if ev.Type == EventAssigned {
					assigned++
				}
			}
			evs = append(evs, more...)
		}
		return evs, nil
	})
	return assigned, err
}
