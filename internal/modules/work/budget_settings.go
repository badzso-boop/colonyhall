// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// BudgetSettingsUpdate updates workspace-level budget pacing defaults.
type BudgetSettingsUpdate struct {
	DailyShareCap      *float64
	FiveHourStartLimit *int
	WeeklyReserve      *int
	Supervisor         *SupervisorUpdate
}

// SupervisorUpdate changes the supervisor's thresholds (13.13); nil fields
// stay.
type SupervisorUpdate struct {
	StallAfterS, StallAfterM *time.Duration
	FailedRuns, ChatterLimit *int
	ChatterWindow            *time.Duration
	QuestionTimeout          *time.Duration
	OfflineReassign          *time.Duration // 0: never
}

// apply checks and applies the change (the limits are the database's).
func (u SupervisorUpdate) apply(cur SupervisorSettings) (SupervisorSettings, error) {
	dur := func(d *time.Duration, lo, hi time.Duration, to *time.Duration) bool {
		if d == nil {
			return true
		}
		if *d < lo || *d > hi || *d%time.Minute != 0 {
			return false
		}
		*to = *d
		return true
	}
	num := func(n *int, lo, hi int, to *int) bool {
		if n == nil {
			return true
		}
		if *n < lo || *n > hi {
			return false
		}
		*to = *n
		return true
	}
	week := 7 * 24 * time.Hour
	if !dur(u.StallAfterS, 10*time.Minute, week, &cur.StallAfterS) || !dur(u.StallAfterM, 10*time.Minute, week, &cur.StallAfterM) ||
		!num(u.FailedRuns, 1, 20, &cur.FailedRuns) || !num(u.ChatterLimit, 5, 500, &cur.ChatterLimit) ||
		!dur(u.ChatterWindow, time.Minute, 4*time.Hour, &cur.ChatterWindow) ||
		!dur(u.QuestionTimeout, 5*time.Minute, 4*time.Hour, &cur.QuestionTimeout) {
		return cur, ErrInvalid
	}
	if u.OfflineReassign != nil && *u.OfflineReassign == 0 {
		cur.OfflineReassign = OfflineReassignOff
	} else if !dur(u.OfflineReassign, 5*time.Minute, 24*time.Hour, &cur.OfflineReassign) {
		return cur, ErrInvalid
	}
	return cur, nil
}

// offText is the offline reassignment for the log: "off" or the duration.
func offText(d time.Duration) string {
	if d < 0 {
		return "off"
	}
	return d.String()
}

// UpdateBudgetSettings updates §4.3 / §7.7 workspace defaults (human admins only).
func (s *Service) UpdateBudgetSettings(ctx context.Context, by identity.Actor, in BudgetSettingsUpdate) (WorkspaceBudget, error) {
	if !by.IsActiveAdmin() {
		return WorkspaceBudget{}, ErrForbidden
	}
	cur, err := s.getWorkspaceBudget(ctx, by.WorkspaceID)
	if err != nil {
		return WorkspaceBudget{}, err
	}
	if in.DailyShareCap != nil {
		if *in.DailyShareCap <= 0 || *in.DailyShareCap > 100 {
			return WorkspaceBudget{}, ErrInvalid
		}
		cur.DailyShareCap = *in.DailyShareCap
	}
	if in.FiveHourStartLimit != nil {
		if *in.FiveHourStartLimit < 1 || *in.FiveHourStartLimit > 100 {
			return WorkspaceBudget{}, ErrInvalid
		}
		cur.FiveHourStartLimit = *in.FiveHourStartLimit
	}
	if in.WeeklyReserve != nil {
		if *in.WeeklyReserve < 1 || *in.WeeklyReserve > 100 {
			return WorkspaceBudget{}, ErrInvalid
		}
		cur.WeeklyReserve = *in.WeeklyReserve
	}
	cur.Supervisor = cur.Supervisor.orDefault()
	if in.Supervisor != nil {
		sv, err := in.Supervisor.apply(cur.Supervisor)
		if err != nil {
			return WorkspaceBudget{}, err
		}
		cur.Supervisor = sv
	}
	now := s.Clock.Now()
	cur.UpdatedBy = &by.ID
	cur.UpdatedAt = now
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if err := s.Store.UpsertWorkspaceBudget(ctx, cur); err != nil {
			return nil, err
		}
		accts, err := s.Store.ListAccountBudgets(ctx, by.WorkspaceID)
		if err != nil {
			return nil, err
		}
		for i := range accts {
			RollAccountSnapshot(cur, &accts[i], now)
			accts[i].DailyAllowancePct = ComputeBaseDailyAllowance(cur, accts[i], now, false)
			accts[i].UpdatedAt = now
			if err := s.Store.UpsertAccountBudget(ctx, accts[i]); err != nil {
				return nil, err
			}
		}
		ev, err := eventlog.NewEvent(s.IDs.New(), by.WorkspaceID, EventBudgetSettings, by.ID, ids.Nil, "budget", by.WorkspaceID,
			BudgetEvent{Kind: "settings", Note: fmt.Sprintf("daily=%.0f%%, 5h=%d%%, reserve=%d%%; stall S=%s M=%s, failed runs=%d, chatter=%d/%s, question timeout=%s, offline reassign=%s",
				cur.DailyShareCap, cur.FiveHourStartLimit, cur.WeeklyReserve, cur.Supervisor.StallAfterS, cur.Supervisor.StallAfterM,
				cur.Supervisor.FailedRuns, cur.Supervisor.ChatterLimit, cur.Supervisor.ChatterWindow, cur.Supervisor.QuestionTimeout,
				offText(cur.Supervisor.OfflineReassign))}, now)
		if err != nil {
			return nil, err
		}
		return []eventlog.Event{ev}, nil
	})
	if err != nil {
		return WorkspaceBudget{}, err
	}
	_, _ = s.rescheduleWorkspace(ctx, by.WorkspaceID)
	return cur, nil
}

// CreateBudgetOverrideInput holds a human override request (7.7).
type CreateBudgetOverrideInput struct {
	PlanID       *ids.ID
	AccountKey   string
	Kind         string
	ExtraPct     float64
	DayShares    map[string]float64
	AllowWeekend bool
	Until        *time.Time
	Reason       string
}

// CreateBudgetOverride records a human budget override, writes audit + plan thread log, and reschedules.
func (s *Service) CreateBudgetOverride(ctx context.Context, by identity.Actor, in CreateBudgetOverrideInput) (BudgetOverride, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return BudgetOverride{}, err
	}
	switch in.Kind {
	case OverrideTodayExtra, OverrideUnlimitedToday, OverrideWeeklySplit, OverrideAllowWeekend, OverrideSuspend, OverrideDismissToday:
	default:
		return BudgetOverride{}, ErrInvalid
	}
	if in.PlanID != nil && *in.PlanID != ids.Nil {
		if _, err := s.Plans.Get(ctx, by, *in.PlanID); err != nil {
			return BudgetOverride{}, err
		}
	}
	wsBudget, err := s.getWorkspaceBudget(ctx, by.WorkspaceID)
	if err != nil {
		return BudgetOverride{}, err
	}
	now := s.Clock.Now()
	loc := BudgetLocation(wsBudget.Timezone)
	today := LocalDay(now, loc)

	if in.Kind == OverrideTodayExtra && (in.ExtraPct <= 0 || in.ExtraPct > 100) {
		return BudgetOverride{}, ErrInvalid
	}
	for k, v := range in.DayShares {
		if !slices.Contains([]string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}, k) || v < 0 || v > 100 {
			return BudgetOverride{}, ErrInvalid
		}
	}

	ov := BudgetOverride{
		ID:           s.IDs.New(),
		WorkspaceID:  by.WorkspaceID,
		PlanID:       in.PlanID,
		AccountKey:   textutil.Clip(strings.TrimSpace(in.AccountKey), 120),
		Kind:         in.Kind,
		Day:          today,
		ExtraPct:     in.ExtraPct,
		DayShares:    in.DayShares,
		AllowWeekend: in.AllowWeekend || in.Kind == OverrideAllowWeekend,
		Until:        in.Until,
		Reason:       textutil.Clip(strings.TrimSpace(in.Reason), 500),
		CreatedBy:    by.ID,
		CreatedAt:    now,
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if err := s.Store.InsertBudgetOverride(ctx, ov); err != nil {
			return nil, err
		}
		planKey := ids.Nil
		if ov.PlanID != nil {
			planKey = *ov.PlanID
		}
		if ov.Kind != OverrideDismissToday {
			acctKey := ov.AccountKey
			if acctKey == "" {
				acctKey = "_all"
			}
			if err := s.Store.AddBudgetDaily(ctx, BudgetDaily{
				ID:            s.IDs.New(),
				WorkspaceID:   by.WorkspaceID,
				Day:           today,
				AccountKey:    acctKey,
				PlanKey:       planKey,
				PlanID:        ov.PlanID,
				OverrideCount: 1,
				UpdatedAt:     now,
			}); err != nil {
				return nil, err
			}
		}
		if ov.PlanID != nil && *ov.PlanID != ids.Nil && ov.Kind != OverrideDismissToday {
			if p, perr := s.Plans.Get(ctx, by, *ov.PlanID); perr == nil && p.ThreadRootID != ids.Nil {
				msg := fmt.Sprintf("Budget override (%s) set by @%s", ov.Kind, by.Handle)
				if ov.ExtraPct > 0 {
					msg = fmt.Sprintf("Budget override (+%.0f%% today) set by @%s", ov.ExtraPct, by.Handle)
				}
				if ov.Reason != "" {
					msg += ": " + ov.Reason
				}
				_, _ = s.Conversation.PostSystemMessage(ctx, by.WorkspaceID, p.ChannelID, p.ThreadRootID, by.ID, msg, nil)
			}
		}
		ev, err := eventlog.NewEvent(s.IDs.New(), by.WorkspaceID, EventBudgetOverride, by.ID, ids.Nil, "budget", ov.ID,
			BudgetEvent{PlanID: planKey.String(), AccountKey: ov.AccountKey, Kind: ov.Kind, Note: ov.Reason}, now)
		if err != nil {
			return nil, err
		}
		return []eventlog.Event{ev}, nil
	})
	if err != nil {
		return BudgetOverride{}, err
	}
	if ov.Kind != OverrideDismissToday {
		_, _ = s.rescheduleWorkspace(ctx, by.WorkspaceID)
	}
	return ov, nil
}

// SetAgentAccount assigns (or clears when empty) an explicit subscription account key for an agent.
func (s *Service) SetAgentAccount(ctx context.Context, by identity.Actor, agentID ids.ID, accountKey string) error {
	if err := by.CanWriteAsHuman(); err != nil {
		return err
	}
	a, err := s.Actors.ActorByID(ctx, agentID)
	if err != nil || a.WorkspaceID != by.WorkspaceID || a.Kind != identity.KindAgent {
		if err == nil {
			err = ErrInvalid
		}
		return err
	}
	accountKey = textutil.Clip(strings.TrimSpace(accountKey), 120)
	if accountKey == "" {
		return s.Store.DeleteAgentAccount(ctx, by.WorkspaceID, agentID)
	}
	return s.Store.UpsertAgentAccount(ctx, AgentAccount{
		AgentID:     agentID,
		WorkspaceID: by.WorkspaceID,
		AccountKey:  accountKey,
		UpdatedBy:   &by.ID,
		UpdatedAt:   s.Clock.Now(),
	})
}
