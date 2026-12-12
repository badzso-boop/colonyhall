// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/runs"
	"colonyhall/internal/platform/ids"
)

// MeasuredRunsReader loads historical runs with measured weekly quota deltas.
type MeasuredRunsReader interface {
	MeasuredRunsSince(ctx context.Context, workspaceID ids.ID, since time.Time) ([]runs.MeasuredRun, error)
}

// HostsProvider reads host usage reports and agent-host assignments.
type HostsProvider interface {
	HostByID(ctx context.Context, id ids.ID) (hosts.Host, error)
	Assignment(ctx context.Context, agentID ids.ID) (hosts.Assignment, error)
	WorkspaceHosts(ctx context.Context, workspaceID ids.ID) ([]hosts.Host, error)
	WorkspaceAssignments(ctx context.Context, workspaceID ids.ID) ([]hosts.Assignment, error)
}

// BudgetLocation loads the workspace IANA timezone (default Europe/Budapest).
func BudgetLocation(tz string) *time.Location {
	if tz == "" {
		tz = DefaultTimezone
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.FixedZone("CET", 3600)
}

// LocalDay returns YYYY-MM-DD in loc.
func LocalDay(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("2006-01-02")
}

// DayKey returns the lowercase 3-letter weekday key used by weekly_split overrides.
func DayKey(wd time.Weekday) string {
	switch wd {
	case time.Monday:
		return "mon"
	case time.Tuesday:
		return "tue"
	case time.Wednesday:
		return "wed"
	case time.Thursday:
		return "thu"
	case time.Friday:
		return "fri"
	case time.Saturday:
		return "sat"
	default:
		return "sun"
	}
}

func isWorkday(wd time.Weekday, allowWeekend bool) bool {
	if allowWeekend {
		return true
	}
	return wd >= time.Monday && wd <= time.Friday
}

func isWorkdayStr(dayStr string, loc *time.Location) bool {
	t, err := time.ParseInLocation("2006-01-02", dayStr, loc)
	if err != nil {
		return false
	}
	return isWorkday(t.Weekday(), false)
}

// NextWorkdayMidnight returns the next day midnight (00:00 in loc) that can run new tasks.
func NextWorkdayMidnight(now time.Time, loc *time.Location, allowWeekend bool) time.Time {
	local := now.In(loc)
	for d := 1; d <= 7; d++ {
		next := time.Date(local.Year(), local.Month(), local.Day()+d, 0, 0, 0, 0, loc)
		if isWorkday(next.Weekday(), allowWeekend) {
			return next
		}
	}
	return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, loc)
}

// RemainingWorkdays counts workdays from today through resetsAt (inclusive of today, at least 1).
func RemainingWorkdays(now time.Time, resetsAt *time.Time, loc *time.Location, allowWeekend bool) int {
	local := now.In(loc)
	todayDate := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	count := 0
	if resetsAt == nil || !resetsAt.After(now) {
		for d := 0; d < 7; d++ {
			cur := todayDate.AddDate(0, 0, d)
			if d > 0 && cur.Weekday() == time.Monday {
				break
			}
			if isWorkday(cur.Weekday(), allowWeekend) {
				count++
			}
		}
		return max(1, count)
	}
	resetLocal := resetsAt.In(loc)
	for d := 0; d < 7; d++ {
		cur := todayDate.AddDate(0, 0, d)
		if d > 0 && !cur.Before(resetLocal) {
			break
		}
		if isWorkday(cur.Weekday(), allowWeekend) {
			count++
		}
	}
	return max(1, count)
}

// DefaultAccountKey identifies an account from its host and client when no custom key is configured.
func DefaultAccountKey(hostID ids.ID, client string) string {
	c := strings.ToLower(strings.TrimSpace(client))
	if c == "" {
		c = "default"
	}
	return fmt.Sprintf("host:%s:%s", hostID.String(), c)
}

func effectiveReserve(ws WorkspaceBudget, acc AccountBudget) int {
	res := ws.WeeklyReserve
	if res <= 0 {
		res = DefaultWeeklyReserve
	}
	if acc.ReservePct > 0 && acc.ReservePct < res {
		res = acc.ReservePct
	}
	return res
}

// ComputeBaseDailyAllowance implements §7.7's self-balancing formula capped at DailyShareCap.
func ComputeBaseDailyAllowance(ws WorkspaceBudget, acc AccountBudget, now time.Time, allowWeekend bool) float64 {
	loc := BudgetLocation(ws.Timezone)
	if !isWorkday(now.In(loc).Weekday(), allowWeekend) {
		return 0
	}
	res := float64(effectiveReserve(ws, acc))
	headroom := max(0.0, res-acc.SnapshotSevenDayPct)
	remDays := float64(RemainingWorkdays(now, acc.SevenDayResetsAt, loc, allowWeekend))
	capPct := ws.DailyShareCap
	if capPct <= 0 {
		capPct = DefaultDailyShareCap
	}
	share := min(capPct, headroom/remDays)
	return max(0.0, share)
}

// RollAccountSnapshot rolls 5h/weekly resets and Europe/Budapest midnight snapshots cleanly.
func RollAccountSnapshot(ws WorkspaceBudget, acc *AccountBudget, now time.Time) (dayChanged bool, fiveHourReset bool) {
	loc := BudgetLocation(ws.Timezone)
	if acc.FiveHourResetsAt != nil && !now.Before(*acc.FiveHourResetsAt) {
		acc.FiveHourPct = 0
		acc.FiveHourResetsAt = nil
		if acc.Paused && acc.SevenDayPct < float64(effectiveReserve(ws, *acc)) {
			acc.Paused = false
		}
		fiveHourReset = true
	}
	if acc.SevenDayResetsAt != nil && !now.Before(*acc.SevenDayResetsAt) {
		acc.SevenDayPct = 0
		acc.SevenDayResetsAt = nil
		if acc.Paused && acc.FiveHourPct < float64(effectiveReserve(ws, *acc)) {
			acc.Paused = false
		}
		acc.SnapshotSevenDayPct = 0
		acc.DailyAllowancePct = ComputeBaseDailyAllowance(ws, *acc, now, false)
	}
	today := LocalDay(now, loc)
	if acc.SnapshotDay != today {
		if acc.SnapshotDay != "" && isWorkdayStr(acc.SnapshotDay, loc) && acc.DailyAllowancePct > 0 {
			if acc.DailyUsedPct >= acc.DailyAllowancePct {
				if acc.LastCapDay != acc.SnapshotDay {
					acc.ConsecutiveCapDays++
					acc.LastCapDay = acc.SnapshotDay
				}
			} else {
				acc.ConsecutiveCapDays = 0
			}
		}
		acc.SnapshotDay = today
		acc.SnapshotSevenDayPct = acc.SevenDayPct
		acc.DailyUsedPct = 0
		acc.DailyOverrunPct = 0
		acc.DailyAllowancePct = ComputeBaseDailyAllowance(ws, *acc, now, false)
		dayChanged = true
	}
	return dayChanged, fiveHourReset
}

func overrideMatches(o BudgetOverride, planID ids.ID, accountKey, today string, now time.Time) bool {
	if o.PlanID != nil && planID != ids.Nil && *o.PlanID != planID {
		return false
	}
	if o.PlanID != nil && planID == ids.Nil {
		return false
	}
	if o.AccountKey != "" && o.AccountKey != accountKey {
		return false
	}
	switch o.Kind {
	case OverrideTodayExtra, OverrideUnlimitedToday, OverrideDismissToday:
		return o.Day == today
	case OverrideAllowWeekend:
		if o.Until != nil && !now.Before(*o.Until) {
			return false
		}
		return o.Day == "" || o.Day == today || (o.Until != nil && now.Before(*o.Until))
	case OverrideSuspend:
		return o.Until == nil || now.Before(*o.Until)
	case OverrideWeeklySplit:
		if o.Until != nil && !now.Before(*o.Until) {
			return false
		}
		return true
	}
	return false
}

// EffectiveDailyAllowance computes today's effective allowance and active override flags.
func EffectiveDailyAllowance(ws WorkspaceBudget, acc AccountBudget, overrides []BudgetOverride, planID ids.ID, now time.Time) (allowance float64, unlimited bool, suspended bool, allowWeekend bool) {
	loc := BudgetLocation(ws.Timezone)
	today := LocalDay(now, loc)
	dayKey := DayKey(now.In(loc).Weekday())
	res := float64(effectiveReserve(ws, acc))
	headroom := max(0.0, res-acc.SnapshotSevenDayPct)

	var extra float64
	var splitCap *float64
	// Apply overrides in chronological order (overrides list is newest-first from store).
	for i := len(overrides) - 1; i >= 0; i-- {
		o := overrides[i]
		if !overrideMatches(o, planID, acc.AccountKey, today, now) {
			continue
		}
		switch o.Kind {
		case OverrideSuspend:
			suspended = true
		case OverrideAllowWeekend:
			allowWeekend = o.AllowWeekend
		case OverrideWeeklySplit:
			if v, ok := o.DayShares[dayKey]; ok {
				cp := min(max(v, 0), headroom)
				splitCap = &cp
				if cp > 0 {
					allowWeekend = true
				}
			}
		case OverrideTodayExtra:
			extra += o.ExtraPct
			if o.ExtraPct > 0 {
				allowWeekend = true
			}
		case OverrideUnlimitedToday:
			unlimited = true
			allowWeekend = true
		}
	}

	if unlimited {
		allowance = max(0.0, res-acc.SevenDayPct+acc.DailyUsedPct)
		return allowance, true, suspended, allowWeekend
	}
	if splitCap != nil {
		allowance = *splitCap + extra
	} else {
		base := acc.DailyAllowancePct
		if allowWeekend && base == 0 && !isWorkday(now.In(loc).Weekday(), false) {
			base = ComputeBaseDailyAllowance(ws, acc, now, true)
		}
		allowance = base + extra
	}
	if acc.SnapshotDay != today {
		base := ComputeBaseDailyAllowance(ws, acc, now, allowWeekend)
		if splitCap != nil {
			base = *splitCap
		}
		allowance = base + extra
	}
	return min(allowance, headroom), false, suspended, allowWeekend
}

// GateDecision describes whether an item may start on an account and why if not.
type GateDecision struct {
	Allowed           bool
	WaitReason        string
	WaitUntil         *time.Time
	RemainingDailyPct float64
	AllowancePct      float64
}

// EvaluateGate checks §7.7 pacing limits for starting a new task on acc.
func EvaluateGate(ws WorkspaceBudget, acc AccountBudget, overrides []BudgetOverride, planID ids.ID, estPct float64, hasSmallerReady bool, now time.Time) GateDecision {
	RollAccountSnapshot(ws, &acc, now)
	loc := BudgetLocation(ws.Timezone)
	res := float64(effectiveReserve(ws, acc))

	// 1. Hard reserve (never crossed, even by overrides).
	if acc.Paused || acc.FiveHourPct >= res || acc.SevenDayPct >= res {
		var until *time.Time
		if acc.FiveHourPct >= res && acc.FiveHourResetsAt != nil {
			t := *acc.FiveHourResetsAt
			until = &t
		} else if acc.SevenDayPct >= res && acc.SevenDayResetsAt != nil {
			t := *acc.SevenDayResetsAt
			until = &t
		}
		return GateDecision{Allowed: false, WaitReason: WaitReserve, WaitUntil: until, AllowancePct: acc.DailyAllowancePct}
	}

	allowance, unlimited, suspended, allowWeekend := EffectiveDailyAllowance(ws, acc, overrides, planID, now)
	reserveHeadroom := max(0.0, res-acc.SevenDayPct)
	if suspended {
		return GateDecision{Allowed: true, RemainingDailyPct: reserveHeadroom, AllowancePct: allowance}
	}

	// 2. 5-hour start limit (default 80%).
	limit5h := ws.FiveHourStartLimit
	if limit5h <= 0 {
		limit5h = DefaultFiveHourStartLimit
	}
	if acc.WarnPct > 0 && acc.WarnPct < limit5h {
		limit5h = acc.WarnPct
	}
	if acc.FiveHourPct >= float64(limit5h) {
		var until *time.Time
		if acc.FiveHourResetsAt != nil {
			t := *acc.FiveHourResetsAt
			until = &t
		}
		return GateDecision{Allowed: false, WaitReason: WaitFiveHour, WaitUntil: until, AllowancePct: allowance}
	}

	// 3. Weekend gate when no override enables weekend runs.
	if !isWorkday(now.In(loc).Weekday(), allowWeekend) {
		next := NextWorkdayMidnight(now, loc, false)
		return GateDecision{Allowed: false, WaitReason: WaitWeekend, WaitUntil: &next, AllowancePct: allowance}
	}

	// 4. Daily share limit (bounded by hard reserve headroom).
	var remaining float64
	if unlimited {
		remaining = reserveHeadroom
	} else {
		remaining = min(reserveHeadroom, max(0.0, allowance-acc.DailyUsedPct))
	}
	if remaining <= 0 {
		next := NextWorkdayMidnight(now, loc, allowWeekend)
		return GateDecision{Allowed: false, WaitReason: WaitDaily, WaitUntil: &next, RemainingDailyPct: 0, AllowancePct: allowance}
	}
	if !unlimited && estPct > 0 && estPct > remaining && (acc.DailyUsedPct > 0 || hasSmallerReady) {
		next := NextWorkdayMidnight(now, loc, allowWeekend)
		return GateDecision{Allowed: false, WaitReason: WaitDaily, WaitUntil: &next, RemainingDailyPct: remaining, AllowancePct: allowance}
	}
	return GateDecision{Allowed: true, RemainingDailyPct: remaining, AllowancePct: allowance}
}

// EstimatePlanCost computes the §7.8 run and weekly-% estimate for a plan's non-cancelled items.
func EstimatePlanCost(planID ids.ID, items []Item, sPct, mPct float64) PlanCostEstimate {
	var sCount, mCount int
	for _, it := range items {
		if it.State == StateCancelled {
			continue
		}
		if it.Size == SizeM {
			mCount++
		} else {
			sCount++
		}
	}
	// §7.8: S ≈ 3-6 runs, M ≈ 6-10 runs, plan overhead ≈ 4-8 runs.
	minRuns := 4 + sCount*3 + mCount*6
	maxRuns := 8 + sCount*6 + mCount*10
	if sCount == 0 && mCount == 0 {
		minRuns, maxRuns = 4, 8
	}
	estPct := float64(sCount)*sPct + float64(mCount)*mPct
	return PlanCostEstimate{
		PlanID:             planID,
		SItems:             sCount,
		MItems:             mCount,
		EstimatedRunsMin:   minRuns,
		EstimatedRunsMax:   maxRuns,
		EstimatedWeeklyPct: math.Round(estPct*100) / 100,
		SItemPct:           math.Round(sPct*100) / 100,
		MItemPct:           math.Round(mPct*100) / 100,
	}
}

// Budget alerts check (§7.7): weekly > 60% by midweek (Wed+), or 3 consecutive cap days.
func evaluateAccountAlerts(ws WorkspaceBudget, acc *AccountBudget, now time.Time) []BudgetAlert {
	loc := BudgetLocation(ws.Timezone)
	local := now.In(loc)
	today := LocalDay(now, loc)
	var out []BudgetAlert
	if local.Weekday() >= time.Wednesday && local.Weekday() <= time.Friday && acc.SevenDayPct > 60 && acc.MidweekSignalDay != today {
		acc.MidweekSignalDay = today
		out = append(out, BudgetAlert{
			Kind:       AlertMidweekOver60,
			AccountKey: acc.AccountKey,
			Message:    fmt.Sprintf("Account %s weekly usage reached %.0f%% by %s (>60%% midweek).", acc.Label, acc.SevenDayPct, local.Weekday().String()),
			Day:        today,
		})
	}
	if acc.ConsecutiveCapDays >= 3 && acc.CapStreakSignalDay != today {
		acc.CapStreakSignalDay = today
		out = append(out, BudgetAlert{
			Kind:       AlertConsecutiveCap3Days,
			AccountKey: acc.AccountKey,
			Message:    fmt.Sprintf("Account %s hit the daily cap %d workdays in a row.", acc.Label, acc.ConsecutiveCapDays),
			Day:        today,
		})
	}
	return out
}

func currentAccountAlerts(ws WorkspaceBudget, acc AccountBudget, now time.Time) []BudgetAlert {
	loc := BudgetLocation(ws.Timezone)
	local := now.In(loc)
	today := LocalDay(now, loc)
	var out []BudgetAlert
	if local.Weekday() >= time.Wednesday && local.Weekday() <= time.Friday && acc.SevenDayPct > 60 {
		out = append(out, BudgetAlert{
			Kind:       AlertMidweekOver60,
			AccountKey: acc.AccountKey,
			Message:    fmt.Sprintf("Account %s weekly usage is %.0f%% (>60%% midweek).", acc.Label, acc.SevenDayPct),
			Day:        today,
		})
	}
	if acc.ConsecutiveCapDays >= 3 {
		out = append(out, BudgetAlert{
			Kind:       AlertConsecutiveCap3Days,
			AccountKey: acc.AccountKey,
			Message:    fmt.Sprintf("Account %s hit the daily cap %d workdays in a row.", acc.Label, acc.ConsecutiveCapDays),
			Day:        today,
		})
	}
	return out
}
