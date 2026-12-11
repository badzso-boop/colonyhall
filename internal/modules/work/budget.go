// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/runs"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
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

func (s *Service) getWorkspaceBudget(ctx context.Context, wsID ids.ID) (WorkspaceBudget, error) {
	b, err := s.Store.GetWorkspaceBudget(ctx, wsID)
	if errors.Is(err, db.ErrNotFound) {
		return DefaultWorkspaceBudget(wsID, s.Clock.Now()), nil
	}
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
		for _, sig := range signals {
			// TODO(#56): deliver structured signal directly to supervisor agent once PR #56 merges.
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

// BudgetSettingsUpdate updates workspace-level budget pacing defaults.
type BudgetSettingsUpdate struct {
	DailyShareCap      *float64
	FiveHourStartLimit *int
	WeeklyReserve      *int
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
			BudgetEvent{Kind: "settings", Note: fmt.Sprintf("daily=%.0f%%, 5h=%d%%, reserve=%d%%", cur.DailyShareCap, cur.FiveHourStartLimit, cur.WeeklyReserve)}, now)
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
	if err := human(by); err != nil {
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
	if err := human(by); err != nil {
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

// BudgetOverview returns subscription accounts, daily metrics, overrides, waiting tasks and plan cost estimates.
func (s *Service) BudgetOverview(ctx context.Context, by identity.Actor, planID *ids.ID) (BudgetOverview, error) {
	if err := active(by); err != nil {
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

// PlanBudgetAttention reports if p has ready items blocked by the daily/weekend cap and not dismissed today.
func (s *Service) PlanBudgetAttention(ctx context.Context, by identity.Actor, p plans.Plan) (*BudgetExhaustedAttention, error) {
	items, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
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

	var free []identity.Actor
	for _, id := range candidates {
		if busy[id] > 0 {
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
