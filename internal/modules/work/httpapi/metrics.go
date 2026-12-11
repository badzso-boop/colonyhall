// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
)

func registerMetricsRoutes(mux *http.ServeMux, svc *work.Service, wrap func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/v1/focus/metrics", wrap(func(w http.ResponseWriter, r *http.Request) {
		var planPtr *ids.ID
		if raw := r.URL.Query().Get("plan_id"); raw != "" {
			pid, err := ids.Parse(raw)
			if err != nil {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid plan_id"})
				return
			}
			planPtr = &pid
		}
		ov, err := svc.MetricsOverview(r.Context(), httpx.Actor(r), planPtr)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toMetricsOverview(ov))
	}))

	mux.Handle("POST /api/v1/focus/ab-baselines", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.FocusCreateABBaseline
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		b, err := svc.CreateABBaseline(r.Context(), httpx.Actor(r), work.CreateABBaselineInput{
			Title:         in.Title,
			Size:          deref(in.Size),
			ThreadRootID:  in.ThreadRootId,
			HumanMessages: derefInt(in.HumanMessages),
			HumanCards:    derefInt(in.HumanCards),
			Interruptions: derefInt(in.Interruptions),
			RunsCount:     derefInt(in.RunsCount),
			LeadSeconds:   derefInt64(in.LeadSeconds),
			RepairPRs14d:  derefInt(in.RepairPrs14d),
			CostUSD:       derefFloat(in.CostUsd),
			Note:          deref(in.Note),
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, toABBaseline(b))
	}))
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func derefFloat(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func toABBaseline(b work.ABBaseline) apispec.FocusABBaseline {
	return apispec.FocusABBaseline{
		Id:            b.ID,
		Title:         b.Title,
		Size:          b.Size,
		ThreadRootId:  b.ThreadRootID,
		HumanMessages: b.HumanMessages,
		HumanCards:    b.HumanCards,
		Interruptions: b.Interruptions,
		RunsCount:     b.RunsCount,
		LeadSeconds:   b.LeadSeconds,
		RepairPrs14d:  b.RepairPRs14d,
		CostUsd:       b.CostUSD,
		Note:          b.Note,
		CreatedBy:     b.CreatedBy,
		CreatedAt:     b.CreatedAt,
	}
}

func toCohortSummary(c work.CohortSummary) apispec.FocusCohortSummary {
	return apispec.FocusCohortSummary{
		SampleCount:             c.SampleCount,
		CompletedCount:          c.CompletedCount,
		AvgHumanMessagesPerTask: c.AvgHumanMessagesPerTask,
		AvgHumanCards:           c.AvgHumanCards,
		AvgLeadTimeSeconds:      c.AvgLeadTimeSeconds,
		AvgRunsPerTask:          c.AvgRunsPerTask,
		AvgCostUsd:              c.AvgCostUSD,
		FirstTryAcceptPct:       c.FirstTryAcceptPct,
		TotalRepairPrs14d:       c.TotalRepairPRs14d,
	}
}

func toMetricsOverview(ov work.MetricsOverview) apispec.FocusMetricsOverview {
	plansOut := make([]apispec.FocusPlanMetric, len(ov.Plans))
	for i, pm := range ov.Plans {
		byRole := pm.RunsByRole
		if byRole == nil {
			byRole = map[string]int{}
		}
		byAcct := pm.WeeklyPctByAccount
		if byAcct == nil {
			byAcct = map[string]float64{}
		}
		plansOut[i] = apispec.FocusPlanMetric{
			PlanId:                    pm.PlanID,
			PlanRef:                   pm.PlanRef,
			PlanTitle:                 pm.PlanTitle,
			PlanState:                 pm.PlanState,
			StartedAt:                 pm.StartedAt,
			CompletedAt:               pm.CompletedAt,
			Completed:                 pm.Completed,
			LeadTimeSeconds:           pm.LeadTimeSeconds,
			TotalItems:                pm.TotalItems,
			IntegratedItems:           pm.IntegratedItems,
			SItems:                    pm.SItems,
			MItems:                    pm.MItems,
			HumanMessages:             pm.HumanMessages,
			HumanMessagesPerTask:      pm.HumanMessagesPerTask,
			HumanCardsTotal:           pm.HumanCardsTotal,
			HumanCardsNonF2:           pm.HumanCardsNonF2,
			HumanCardsPerTask:         pm.HumanCardsPerTask,
			PushNotifications:         pm.PushNotifications,
			QuestionsTotal:            pm.QuestionsTotal,
			QuestionsAnsweredFromPlan: pm.QuestionsAnsweredFromPlan,
			QuestionsEscalated:        pm.QuestionsEscalated,
			QuestionsBadCount:         pm.QuestionsBadCount,
			QuestionsPlanPct:          pm.QuestionsPlanPct,
			QuestionsCorrectPct:       pm.QuestionsCorrectPct,
			ReviewSendbacks:           pm.ReviewSendbacks,
			TestSendbacks:             pm.TestSendbacks,
			AcceptanceSendbacks:       pm.AcceptanceSendbacks,
			FirstTryAcceptPct:         pm.FirstTryAcceptPct,
			RunsUsed:                  pm.RunsUsed,
			RunsPerTask:               pm.RunsPerTask,
			EstimatedRunsMin:          pm.EstimatedRunsMin,
			EstimatedRunsMax:          pm.EstimatedRunsMax,
			RunsByRole:                byRole,
			InputTokens:               pm.InputTokens,
			OutputTokens:              pm.OutputTokens,
			CostUsd:                   pm.CostUSD,
			WeeklyPctUsed:             pm.WeeklyPctUsed,
			WeeklyPctByAccount:        byAcct,
			RepairPrs14d:              pm.RepairPRs14d,
		}
	}
	baselinesOut := make([]apispec.FocusABBaseline, len(ov.AB.Baselines))
	for i, b := range ov.AB.Baselines {
		baselinesOut[i] = toABBaseline(b)
	}
	threadsOut := make([]apispec.FocusChannelBaselineThread, len(ov.AB.ChannelThreads))
	for i, ct := range ov.AB.ChannelThreads {
		threadsOut[i] = apispec.FocusChannelBaselineThread{
			ThreadRootId:  ct.ThreadRootID,
			ChannelId:     ct.ChannelID,
			ChannelName:   ct.ChannelName,
			Title:         ct.Title,
			HumanMessages: ct.HumanMessages,
			Interruptions: ct.Interruptions,
			RunsCount:     ct.RunsCount,
			LeadSeconds:   ct.LeadSeconds,
			CostUsd:       ct.CostUSD,
			StartedAt:     ct.StartedAt,
			LastRunAt:     ct.LastRunAt,
		}
	}
	return apispec.FocusMetricsOverview{
		Plans: plansOut,
		Ab: apispec.FocusABComparison{
			Focus:          toCohortSummary(ov.AB.Focus),
			Channels:       toCohortSummary(ov.AB.Channels),
			Baselines:      baselinesOut,
			ChannelThreads: threadsOut,
		},
		Sessions: apispec.FocusSessionMetrics{
			TotalSessions:                 ov.Sessions.TotalSessions,
			ActiveSessions:                ov.Sessions.ActiveSessions,
			StaleSessions:                 ov.Sessions.StaleSessions,
			StaleEventsTotal:              ov.Sessions.StaleEventsTotal,
			StaleRatioPct:                 ov.Sessions.StaleRatioPct,
			UntitledSessions:              ov.Sessions.UntitledSessions,
			UntitledPct:                   ov.Sessions.UntitledPct,
			AvgStartContextWithSession:    ov.Sessions.AvgStartContextWithSession,
			AvgStartContextWithoutSession: ov.Sessions.AvgStartContextWithoutSession,
			SamplesWithSession:            ov.Sessions.SamplesWithSession,
			SamplesWithoutSession:         ov.Sessions.SamplesWithoutSession,
			BlockedToAnswerAvgSeconds:     ov.Sessions.BlockedToAnswerAvgSeconds,
			BlockedToAnswerMedianSeconds:  ov.Sessions.BlockedToAnswerMedianSeconds,
			BlockedAnswerSamples:          ov.Sessions.BlockedAnswerSamples,
		},
		Gate: apispec.FocusGateSummary{
			CompletedPlans:         ov.Gate.CompletedPlans,
			MinPlansRequired:       ov.Gate.MinPlansRequired,
			MaxNonF2CardsPerPlan:   ov.Gate.MaxNonF2CardsPerPlan,
			MaxCardsAllowed:        ov.Gate.MaxCardsAllowed,
			QuestionsCorrectPct:    ov.Gate.QuestionsCorrectPct,
			MinCorrectPct:          ov.Gate.MinCorrectPct,
			MaxRunsToEstimateRatio: ov.Gate.MaxRunsToEstimateRatio,
			MaxRatioAllowed:        ov.Gate.MaxRatioAllowed,
			GateReady:              ov.Gate.GateReady,
		},
		GeneratedAt: ov.GeneratedAt,
	}
}
