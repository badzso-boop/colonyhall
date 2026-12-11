// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"testing"
	"time"

	"colonyhall/internal/platform/ids"
)

func TestRemainingWorkdaysAndBaseAllowance(t *testing.T) {
	loc := BudgetLocation("Europe/Budapest")
	mon := time.Date(2026, 12, 7, 9, 0, 0, 0, loc) // Monday
	nextMon := mon.AddDate(0, 0, 7)
	if got := RemainingWorkdays(mon, &nextMon, loc, false); got != 5 {
		t.Fatalf("mon->nextMon workdays = %d, want 5", got)
	}
	wed := time.Date(2026, 12, 9, 9, 0, 0, 0, loc) // Wednesday
	friReset := time.Date(2026, 12, 11, 18, 0, 0, 0, loc)
	if got := RemainingWorkdays(wed, &friReset, loc, false); got != 3 {
		t.Fatalf("wed->fri workdays = %d, want 3", got)
	}
	sameDayReset := time.Date(2026, 12, 9, 15, 0, 0, 0, loc)
	if got := RemainingWorkdays(wed, &sameDayReset, loc, false); got != 1 {
		t.Fatalf("wed->sameDay workdays = %d, want 1", got)
	}

	ws := DefaultWorkspaceBudget(ids.Nil, mon)
	acc := AccountBudget{SnapshotSevenDayPct: 50, SevenDayResetsAt: &friReset, ReservePct: 90}
	// (90 - 50) / 3 = 13.333... < cap 20
	allow := ComputeBaseDailyAllowance(ws, acc, wed, false)
	if allow < 13.3 || allow > 13.4 {
		t.Fatalf("self-balancing allowance = %.3f, want ~13.33", allow)
	}

	accLow := AccountBudget{SnapshotSevenDayPct: 10, SevenDayResetsAt: &nextMon, ReservePct: 90}
	if monAllow := ComputeBaseDailyAllowance(ws, accLow, mon, false); monAllow != 16 {
		t.Fatalf("mon allowance = %.3f, want 16", monAllow)
	}
	wedCap := time.Date(2026, 12, 9, 9, 0, 0, 0, loc)
	if capAllow := ComputeBaseDailyAllowance(ws, AccountBudget{SnapshotSevenDayPct: 0, SevenDayResetsAt: &friReset, ReservePct: 90}, wedCap, false); capAllow != 20 {
		t.Fatalf("capped allowance = %.3f, want 20", capAllow)
	}

	sat := time.Date(2026, 12, 12, 10, 0, 0, 0, loc)
	if wknd := ComputeBaseDailyAllowance(ws, accLow, sat, false); wknd != 0 {
		t.Fatalf("weekend allowance = %.3f, want 0", wknd)
	}
}

func TestEvaluateGateAndOverrides(t *testing.T) {
	loc := BudgetLocation("Europe/Budapest")
	mon := time.Date(2026, 12, 7, 10, 0, 0, 0, loc)
	nextMon := mon.AddDate(0, 0, 7)
	ws := DefaultWorkspaceBudget(ids.Nil, mon)
	planID := ids.V7{}.New()
	acc := AccountBudget{
		AccountKey:          "claude-1",
		SnapshotDay:         LocalDay(mon, loc),
		SnapshotSevenDayPct: 10,
		SevenDayPct:         30,
		SevenDayResetsAt:    &nextMon,
		DailyAllowancePct:   20,
		DailyUsedPct:        20,
		WarnPct:             80,
		ReservePct:          90,
	}

	// Exhausted daily cap -> blocked with WaitDaily.
	dec := EvaluateGate(ws, acc, nil, planID, 2, false, mon)
	if dec.Allowed || dec.WaitReason != WaitDaily {
		t.Fatalf("exhausted gate = %+v, want WaitDaily", dec)
	}

	// +10% override today lets work continue.
	plus10 := BudgetOverride{Kind: OverrideTodayExtra, Day: LocalDay(mon, loc), ExtraPct: 10, PlanID: &planID}
	dec = EvaluateGate(ws, acc, []BudgetOverride{plus10}, planID, 2, false, mon)
	if !dec.Allowed || dec.RemainingDailyPct != 10 {
		t.Fatalf("+10%% gate = %+v, want Allowed with 10%% left", dec)
	}

	// M item exceeding remaining when a smaller S item is ready waits for smaller/tomorrow.
	accPartial := acc
	accPartial.DailyUsedPct = 15 // 5% remaining
	decM := EvaluateGate(ws, accPartial, nil, planID, 8, true, mon)
	if decM.Allowed || decM.WaitReason != WaitDaily {
		t.Fatalf("oversized M with ready S = %+v, want WaitDaily", decM)
	}

	// 5-hour >= 80% blocks until reset.
	reset5h := mon.Add(2 * time.Hour)
	acc5h := acc
	acc5h.DailyUsedPct = 5
	acc5h.FiveHourPct = 82
	acc5h.FiveHourResetsAt = &reset5h
	dec5h := EvaluateGate(ws, acc5h, nil, planID, 2, false, mon)
	if dec5h.Allowed || dec5h.WaitReason != WaitFiveHour || dec5h.WaitUntil == nil || !dec5h.WaitUntil.Equal(reset5h) {
		t.Fatalf("5h gate = %+v, want WaitFiveHour until %v", dec5h, reset5h)
	}

	// Hard reserve 90% cannot be bypassed even by unlimited_today or suspend.
	accRes := acc
	accRes.DailyUsedPct = 0
	accRes.SevenDayPct = 91
	unlim := BudgetOverride{Kind: OverrideUnlimitedToday, Day: LocalDay(mon, loc), PlanID: &planID}
	suspend := BudgetOverride{Kind: OverrideSuspend, PlanID: &planID}
	decRes := EvaluateGate(ws, accRes, []BudgetOverride{unlim, suspend}, planID, 1, false, mon)
	if decRes.Allowed || decRes.WaitReason != WaitReserve {
		t.Fatalf("reserve gate = %+v, want WaitReserve", decRes)
	}
}

func TestRollSnapshotAndAlerts(t *testing.T) {
	loc := BudgetLocation("Europe/Budapest")
	mon := time.Date(2026, 12, 7, 10, 0, 0, 0, loc)
	tue := mon.AddDate(0, 0, 1)
	ws := DefaultWorkspaceBudget(ids.Nil, mon)
	fhReset := mon.Add(2 * time.Hour)
	acc := AccountBudget{
		AccountKey:         "claude-1",
		Label:              "Main Claude",
		SnapshotDay:        LocalDay(mon, loc),
		DailyAllowancePct:  20,
		DailyUsedPct:       20,
		FiveHourPct:        85,
		FiveHourResetsAt:   &fhReset,
		ConsecutiveCapDays: 2,
	}
	dayChanged, fhCleared := RollAccountSnapshot(ws, &acc, tue)
	if !dayChanged || !fhCleared || acc.DailyUsedPct != 0 || acc.FiveHourPct != 0 || acc.ConsecutiveCapDays != 3 {
		t.Fatalf("rollover unexpected: day=%v fh=%v acc=%+v", dayChanged, fhCleared, acc)
	}
	wed := tue.AddDate(0, 0, 1)
	acc.SevenDayPct = 65
	alerts := evaluateAccountAlerts(ws, &acc, wed)
	if len(alerts) != 2 {
		t.Fatalf("alerts = %+v, want 2 (midweek >60%% and 3 cap days)", alerts)
	}
}

func TestEstimatePlanCost(t *testing.T) {
	pid := ids.V7{}.New()
	items := []Item{
		{Size: SizeS, State: StateNew},
		{Size: SizeM, State: StateInProgress},
		{Size: SizeM, State: StateCancelled},
	}
	est := EstimatePlanCost(pid, items, 2.5, 5.0)
	if est.SItems != 1 || est.MItems != 1 || est.EstimatedRunsMin != 13 || est.EstimatedRunsMax != 24 || est.EstimatedWeeklyPct != 7.5 {
		t.Fatalf("estimate = %+v", est)
	}
}
