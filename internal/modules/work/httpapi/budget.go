// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"net/http"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/ptr"
)

func registerBudgetRoutes(mux *http.ServeMux, svc *work.Service, wrap func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/v1/focus/budget", wrap(func(w http.ResponseWriter, r *http.Request) {
		var planPtr *ids.ID
		if raw := r.URL.Query().Get("plan_id"); raw != "" {
			pid, err := ids.Parse(raw)
			if err != nil {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid plan_id"})
				return
			}
			planPtr = &pid
		}
		ov, err := svc.BudgetOverview(r.Context(), httpx.Actor(r), planPtr)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toBudgetOverview(ov))
	}))

	mux.Handle("PATCH /api/v1/focus/budget/settings", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.FocusBudgetSettingsUpdate
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		up := work.BudgetSettingsUpdate{
			DailyShareCap:      in.DailyShareCap,
			FiveHourStartLimit: in.FiveHourStartLimit,
			WeeklyReserve:      in.WeeklyReserve,
		}
		if sv := in.Supervisor; sv != nil {
			up.Supervisor = &work.SupervisorUpdate{StallAfterS: mins(sv.StallAfterSMin), StallAfterM: mins(sv.StallAfterMMin),
				FailedRuns: sv.FailedRunsSignal, ChatterLimit: sv.ChatterLimit, ChatterWindow: mins(sv.ChatterWindowMin),
				QuestionTimeout: mins(sv.QuestionTimeoutMin), OfflineReassign: mins(sv.WorkerOfflineReassignMin)}
		}
		s, err := svc.UpdateBudgetSettings(r.Context(), httpx.Actor(r), up)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toBudgetSettings(s))
	}))

	mux.Handle("POST /api/v1/focus/budget/overrides", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.FocusCreateBudgetOverride
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		var planPtr *ids.ID
		if in.PlanId != nil {
			pid := *in.PlanId
			planPtr = &pid
		}
		var extra float64
		if in.ExtraPct != nil {
			extra = *in.ExtraPct
		}
		var dayShares map[string]float64
		if in.DayShares != nil {
			dayShares = *in.DayShares
		}
		ov, err := svc.CreateBudgetOverride(r.Context(), httpx.Actor(r), work.CreateBudgetOverrideInput{
			PlanID:       planPtr,
			AccountKey:   ptr.Value(in.AccountKey),
			Kind:         string(in.Kind),
			ExtraPct:     extra,
			DayShares:    dayShares,
			AllowWeekend: in.AllowWeekend != nil && *in.AllowWeekend,
			Until:        in.Until,
			Reason:       ptr.Value(in.Reason),
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, toBudgetOverride(ov))
	}))

	mux.Handle("PUT /api/v1/focus/budget/agents/{agentId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "agentId")
		if !ok {
			return
		}
		var in apispec.FocusAgentBudgetAccountRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if err := svc.SetAgentAccount(r.Context(), httpx.Actor(r), id, in.AccountKey); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// mins turns an optional minute count into a duration.
func mins(n *int) *time.Duration {
	if n == nil {
		return nil
	}
	d := time.Duration(*n) * time.Minute
	return &d
}

func toBudgetSettings(s work.WorkspaceBudget) apispec.FocusBudgetSettings {
	sv := s.Supervisor
	return apispec.FocusBudgetSettings{
		Supervisor: apispec.FocusSupervisorSettings{StallAfterSMin: int(sv.StallAfterS / time.Minute), StallAfterMMin: int(sv.StallAfterM / time.Minute),
			FailedRunsSignal: sv.FailedRuns, ChatterLimit: sv.ChatterLimit, ChatterWindowMin: int(sv.ChatterWindow / time.Minute),
			QuestionTimeoutMin: int(sv.QuestionTimeout / time.Minute), WorkerOfflineReassignMin: int(max(sv.OfflineReassign, 0) / time.Minute)},
		Timezone:           s.Timezone,
		DailyShareCap:      s.DailyShareCap,
		FiveHourStartLimit: s.FiveHourStartLimit,
		WeeklyReserve:      s.WeeklyReserve,
		UpdatedBy:          s.UpdatedBy,
		UpdatedAt:          s.UpdatedAt,
	}
}

func toBudgetOverride(o work.BudgetOverride) apispec.FocusBudgetOverride {
	out := apispec.FocusBudgetOverride{
		Id:           o.ID,
		PlanId:       o.PlanID,
		AccountKey:   o.AccountKey,
		Kind:         apispec.FocusBudgetOverrideKind(o.Kind),
		Day:          o.Day,
		ExtraPct:     o.ExtraPct,
		AllowWeekend: o.AllowWeekend,
		Until:        o.Until,
		Reason:       o.Reason,
		CreatedBy:    o.CreatedBy,
		CreatedAt:    o.CreatedAt,
	}
	if len(o.DayShares) > 0 {
		m := o.DayShares
		out.DayShares = &m
	}
	return out
}

func toBudgetOverview(ov work.BudgetOverview) apispec.FocusBudgetOverview {
	accounts := make([]apispec.FocusAccountBudget, 0, len(ov.Accounts))
	for _, a := range ov.Accounts {
		accounts = append(accounts, apispec.FocusAccountBudget{
			AccountKey:          a.AccountKey,
			Client:              a.Client,
			Label:               a.Label,
			HostId:              a.HostID,
			AgentIds:            a.AgentIDs,
			FiveHourPct:         a.FiveHourPct,
			FiveHourResetsAt:    a.FiveHourResetsAt,
			SevenDayPct:         a.SevenDayPct,
			SevenDayResetsAt:    a.SevenDayResetsAt,
			WarnPct:             a.WarnPct,
			ReservePct:          a.ReservePct,
			Paused:              a.Paused,
			SnapshotDay:         a.SnapshotDay,
			SnapshotSevenDayPct: a.SnapshotSevenDayPct,
			DailyAllowancePct:   a.DailyAllowancePct,
			DailyUsedPct:        a.DailyUsedPct,
			DailyRemainingPct:   a.DailyRemainingPct,
			DailyOverrunPct:     a.DailyOverrunPct,
			ConsecutiveCapDays:  a.ConsecutiveCapDays,
			Status:              apispec.FocusAccountBudgetStatus(a.Status),
			WaitUntil:           a.WaitUntil,
			UpdatedAt:           a.UpdatedAt,
		})
	}
	overrides := make([]apispec.FocusBudgetOverride, 0, len(ov.Overrides))
	for _, o := range ov.Overrides {
		overrides = append(overrides, toBudgetOverride(o))
	}
	metrics := make([]apispec.FocusBudgetDailyMetric, 0, len(ov.DailyMetrics))
	for _, m := range ov.DailyMetrics {
		metrics = append(metrics, apispec.FocusBudgetDailyMetric{
			Day:           m.Day,
			AccountKey:    m.AccountKey,
			PlanId:        m.PlanID,
			UsedPct:       m.UsedPct,
			OverrunPct:    m.OverrunPct,
			WaitedItems:   m.WaitedItems,
			OverrideCount: m.OverrideCount,
		})
	}
	alerts := make([]apispec.FocusBudgetAlert, 0, len(ov.Alerts))
	for _, a := range ov.Alerts {
		alerts = append(alerts, apispec.FocusBudgetAlert{
			Kind:       apispec.FocusBudgetAlertKind(a.Kind),
			AccountKey: a.AccountKey,
			Message:    a.Message,
			Day:        a.Day,
		})
	}
	waiting := make([]apispec.FocusBudgetWaitingItem, 0, len(ov.WaitingItems))
	for _, w := range ov.WaitingItems {
		wi := apispec.FocusBudgetWaitingItem{
			Id:         w.ID,
			PlanId:     w.PlanID,
			PlanRef:    w.PlanRef,
			Ref:        w.Ref,
			Title:      w.Title,
			Size:       apispec.FocusBudgetWaitingItemSize(w.Size),
			WaitReason: w.WaitReason,
			WaitUntil:  w.WaitUntil,
		}
		waiting = append(waiting, wi)
	}
	out := apispec.FocusBudgetOverview{
		Settings:     toBudgetSettings(ov.Settings),
		Accounts:     accounts,
		Overrides:    overrides,
		DailyMetrics: metrics,
		Alerts:       alerts,
		WaitingItems: waiting,
	}
	if ov.PlanEstimate != nil {
		e := ov.PlanEstimate
		out.PlanEstimate = &apispec.FocusPlanCostEstimate{
			PlanId:             e.PlanID,
			SItems:             e.SItems,
			MItems:             e.MItems,
			EstimatedRunsMin:   e.EstimatedRunsMin,
			EstimatedRunsMax:   e.EstimatedRunsMax,
			EstimatedWeeklyPct: e.EstimatedWeeklyPct,
			SItemPct:           e.SItemPct,
			MItemPct:           e.MItemPct,
		}
	}
	return out
}
