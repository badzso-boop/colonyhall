// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/modules/runs"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// PlanMetricsReader lists readable plans and delete requests for §15.1 metrics.
type PlanMetricsReader interface {
	List(ctx context.Context, by identity.Actor, state string) ([]plans.Plan, error)
	DeleteRequests(ctx context.Context, by identity.Actor, planID ids.ID) ([]plans.DeleteRequest, error)
}

// ActorDirectory reads workspace actors (including archived) for human vs role breakdown.
type ActorDirectory interface {
	ListActorsWithArchived(ctx context.Context, by identity.Actor) ([]identity.Actor, error)
}

// ThreadReader reads channel and thread messages for §15.1 / §15.2 human-message counts.
type ThreadReader interface {
	Thread(ctx context.Context, by identity.Actor, messageID ids.ID) (conversation.Message, []conversation.Message, error)
	ListChannels(ctx context.Context, by identity.Actor, archived bool) ([]conversation.ChannelView, error)
}

// QuestionMetricsReader lists workspace questions for §15.1 / §19.13 metrics.
type QuestionMetricsReader interface {
	List(ctx context.Context, by identity.Actor, state *string) ([]question.Question, error)
}

// FocusSinceReader says when the workspace started with Focus on; the
// session metrics leave out what came before (identity.Service).
type FocusSinceReader interface {
	FocusSince(ctx context.Context, ws ids.ID) (time.Time, error)
}

// SessionMetricsReader lists workspace sessions for §19.13 quality telemetry.
type SessionMetricsReader interface {
	ListSessions(ctx context.Context, actor identity.Actor, filter sessions.ListFilter) ([]sessions.Session, error)
}

// WorkspaceRunMetricsReader reads workspace-wide runs with pricing attached.
type WorkspaceRunMetricsReader interface {
	WorkspaceRuns(ctx context.Context, workspaceID ids.ID, limit int) ([]runs.Run, error)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// CreateABBaseline records a §15.2 channel-feature benchmark snapshot (admin only).
func (s *Service) CreateABBaseline(ctx context.Context, by identity.Actor, in CreateABBaselineInput) (ABBaseline, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return ABBaseline{}, err
	}
	if !by.IsAdmin() {
		return ABBaseline{}, ErrForbidden
	}
	title := textutil.Fit(strings.TrimSpace(in.Title), 140)
	if title == "" {
		return ABBaseline{}, ErrInvalidBaseline
	}
	sz := strings.ToUpper(strings.TrimSpace(in.Size))
	if sz == "" {
		sz = "M"
	}
	if sz != "S" && sz != "M" && sz != "L" {
		return ABBaseline{}, ErrInvalidBaseline
	}
	if in.HumanMessages < 0 || in.HumanCards < 0 || in.Interruptions < 0 ||
		in.RunsCount < 0 || in.LeadSeconds < 0 || in.RepairPRs14d < 0 || in.CostUSD < 0 {
		return ABBaseline{}, ErrInvalidBaseline
	}
	if in.ThreadRootID != nil && *in.ThreadRootID != ids.Nil && s.ConvMetrics != nil {
		root, _, err := s.ConvMetrics.Thread(ctx, by, *in.ThreadRootID)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return ABBaseline{}, db.ErrNotFound
			}
			return ABBaseline{}, ErrForbidden
		}
		if root.WorkspaceID != by.WorkspaceID {
			return ABBaseline{}, db.ErrNotFound
		}
	}
	b := ABBaseline{
		ID:            s.IDs.New(),
		WorkspaceID:   by.WorkspaceID,
		Title:         title,
		Size:          sz,
		ThreadRootID:  in.ThreadRootID,
		HumanMessages: in.HumanMessages,
		HumanCards:    in.HumanCards,
		Interruptions: in.Interruptions,
		RunsCount:     in.RunsCount,
		LeadSeconds:   in.LeadSeconds,
		RepairPRs14d:  in.RepairPRs14d,
		CostUSD:       round2(in.CostUSD),
		Note:          textutil.Fit(strings.TrimSpace(in.Note), 500),
		CreatedBy:     by.ID,
		CreatedAt:     s.Clock.Now(),
	}
	if err := s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if err := s.Store.InsertABBaseline(ctx, b); err != nil {
			return nil, err
		}
		ev, err := eventlog.NewEvent(s.IDs.New(), b.WorkspaceID, EventMetricsBaseline, by.ID, ids.Nil, "ab_baseline", b.ID,
			map[string]any{"title": b.Title, "size": b.Size}, b.CreatedAt)
		if err != nil {
			return nil, err
		}
		return []eventlog.Event{ev}, nil
	}); err != nil {
		return ABBaseline{}, err
	}
	return b, nil
}

// MetricsOverview computes §15.1–§15.3, §16.0 and §19.13 telemetry from append-only events/stores.
func (s *Service) MetricsOverview(ctx context.Context, by identity.Actor, planID *ids.ID) (MetricsOverview, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return MetricsOverview{}, err
	}
	now := s.Clock.Now()
	if planID != nil {
		if _, err := s.Plans.Get(ctx, by, *planID); err != nil {
			return MetricsOverview{}, err
		}
	}

	planList := []plans.Plan{}
	if s.PlanMetrics != nil {
		var err error
		planList, err = s.PlanMetrics.List(ctx, by, "")
		if err != nil {
			return MetricsOverview{}, err
		}
	} else if planID != nil {
		p, err := s.Plans.Get(ctx, by, *planID)
		if err != nil {
			return MetricsOverview{}, err
		}
		planList = []plans.Plan{p}
	}
	planByID := make(map[ids.ID]plans.Plan, len(planList))
	planThreads := make(map[ids.ID]bool, len(planList))
	for _, p := range planList {
		planByID[p.ID] = p
		if p.ThreadRootID != ids.Nil {
			planThreads[p.ThreadRootID] = true
		}
	}

	workRuns, err := s.Store.ListRuns(ctx, by.WorkspaceID)
	if err != nil {
		return MetricsOverview{}, err
	}
	allItems, err := s.Store.ListWorkspaceItems(ctx, by.WorkspaceID)
	if err != nil {
		return MetricsOverview{}, err
	}
	itemsByPlan := map[ids.ID][]Item{}
	itemThreads := map[ids.ID]ids.ID{}
	for _, it := range allItems {
		itemsByPlan[it.PlanID] = append(itemsByPlan[it.PlanID], it)
		if it.ThreadRootID != nil {
			itemThreads[*it.ThreadRootID] = it.PlanID
		}
	}

	actorsByID := map[ids.ID]identity.Actor{}
	if s.ActorDirectory != nil {
		if list, aerr := s.ActorDirectory.ListActorsWithArchived(ctx, by); aerr == nil {
			for _, a := range list {
				actorsByID[a.ID] = a
			}
		}
	}

	var wsRuns []runs.Run
	if s.WorkspaceRuns != nil {
		if list, rerr := s.WorkspaceRuns.WorkspaceRuns(ctx, by.WorkspaceID, 500); rerr == nil {
			wsRuns = list
		}
	}
	var allQuestions []question.Question
	if s.QuestionMetrics != nil {
		if list, qerr := s.QuestionMetrics.List(ctx, by, nil); qerr == nil {
			allQuestions = list
		}
	}
	var allSessions []sessions.Session
	if s.SessionMetrics != nil {
		if list, serr := s.SessionMetrics.ListSessions(ctx, by, sessions.ListFilter{Limit: 200}); serr == nil {
			allSessions = list
		}
	}
	dailyRows, err := s.Store.ListBudgetDaily(ctx, by.WorkspaceID, "1970-01-01", 500)
	if err != nil {
		return MetricsOverview{}, err
	}
	baselines, err := s.Store.ListABBaselines(ctx, by.WorkspaceID)
	if err != nil {
		return MetricsOverview{}, err
	}

	// Build metrics for all visible plans first (so §16.0 gate and A/B cohorts remain whole),
	// then filter returned plans slice when plan_id is requested.
	var allPlanMetrics []PlanMetric
	for _, r := range workRuns {
		p, ok := planByID[r.PlanID]
		if !ok {
			continue
		}
		pm, err := s.buildPlanMetric(ctx, by, p, r, itemsByPlan[p.ID], itemsByPlan, planByID, actorsByID, wsRuns, allQuestions, dailyRows, now)
		if err != nil {
			return MetricsOverview{}, err
		}
		allPlanMetrics = append(allPlanMetrics, pm)
	}

	filteredPlans := allPlanMetrics
	if planID != nil {
		filteredPlans = nil
		for _, pm := range allPlanMetrics {
			if pm.PlanID == *planID {
				filteredPlans = append(filteredPlans, pm)
			}
		}
		if filteredPlans == nil {
			filteredPlans = []PlanMetric{}
		}
	}

	ab := s.buildABComparison(ctx, by, allPlanMetrics, baselines, wsRuns, allQuestions, actorsByID, planThreads, itemThreads)
	var since time.Time
	if s.FocusSince != nil {
		if t, err := s.FocusSince.FocusSince(ctx, by.WorkspaceID); err == nil {
			since = t
		}
	}
	sessMetrics := buildSessionMetrics(sinceFocus(allSessions, since), wsRuns, allQuestions, since)
	gate := buildGateSummary(allPlanMetrics)

	return MetricsOverview{
		Plans:       filteredPlans,
		AB:          ab,
		Sessions:    sessMetrics,
		Gate:        gate,
		GeneratedAt: now,
	}, nil
}

func (s *Service) buildPlanMetric(
	ctx context.Context,
	by identity.Actor,
	p plans.Plan,
	r Run,
	items []Item,
	itemsByPlan map[ids.ID][]Item,
	planByID map[ids.ID]plans.Plan,
	actors map[ids.ID]identity.Actor,
	wsRuns []runs.Run,
	allQuestions []question.Question,
	dailyRows []BudgetDaily,
	now time.Time,
) (PlanMetric, error) {
	events, err := s.Store.ListPlanEvents(ctx, by.WorkspaceID, p.ID)
	if err != nil {
		return PlanMetric{}, err
	}
	sigs, err := s.Store.ListSignals(ctx, by.WorkspaceID, p.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return PlanMetric{}, err
	}
	accs, err := s.Store.ListAcceptances(ctx, by.WorkspaceID, p.ID)
	if err != nil {
		return PlanMetric{}, err
	}
	acceptanceSendbacks := 0
	for _, a := range accs {
		if !a.Accept {
			acceptanceSendbacks += max(1, a.Failed()) // the E points sent back (15); a note alone counts once
		}
	}

	var activeCount, integratedCount, sCount, mCount, firstTryCount int
	threads := map[ids.ID]bool{}
	if p.ThreadRootID != ids.Nil {
		threads[p.ThreadRootID] = true
	}
	var allAreas []string
	for _, it := range items {
		if it.State == StateCancelled {
			continue
		}
		activeCount++
		if it.Size == SizeM {
			mCount++
		} else {
			sCount++
		}
		if it.State == StateIntegrated {
			integratedCount++
			if it.Rounds == 0 {
				firstTryCount++
			}
		}
		if it.ThreadRootID != nil {
			threads[*it.ThreadRootID] = true
		}
		allAreas = append(allAreas, it.Areas...)
	}

	var completedAt *time.Time
	var reviewSendbacks, testSendbacks, manualF2Cards int
	humanInterventions := map[ids.ID]bool{}
	for _, ev := range events {
		if ev.ToState == StateIntegrated {
			if completedAt == nil || ev.CreatedAt.After(*completedAt) {
				t := ev.CreatedAt
				completedAt = &t
			}
		}
		if ev.FromState == StateReview && ev.ToState == StateFix {
			reviewSendbacks++
		}
		if ev.FromState == StateTest && ev.ToState == StateFix {
			testSendbacks++
		}
		if ev.Kind == KindIntervention {
			humanInterventions[ev.ID] = true
		}
		if a, ok := actors[ev.ActorID]; ok && a.Kind == identity.KindHuman {
			if ev.FromState == StateReview || ev.FromState == StateTest || ev.ToState == StateIntegrated {
				manualF2Cards++
			}
		}
	}

	completed := activeCount > 0 && integratedCount == activeCount
	if !completed {
		completedAt = nil
	}
	endAt := now
	if completedAt != nil {
		endAt = *completedAt
	}
	leadSec := max(int64(0), int64(endAt.Sub(r.CreatedAt).Seconds()))

	humanMsgs := 0
	if s.ConvMetrics != nil {
		for tid := range threads {
			root, replies, terr := s.ConvMetrics.Thread(ctx, by, tid)
			if terr != nil {
				continue
			}
			for _, m := range append([]conversation.Message{root}, replies...) {
				if m.DeletedAt != nil || m.Kind != "text" || !m.CreatedAt.After(r.CreatedAt) {
					continue
				}
				if act, ok := actors[m.AuthorID]; ok && act.Kind == identity.KindHuman {
					humanMsgs++
				}
			}
		}
	}

	nonF2Cards := len(humanInterventions)
	if r.ApproveBreakdown {
		nonF2Cards++ // breakdown_proposed approval card (§12.4)
	}
	if s.PlanMetrics != nil {
		if reqs, derr := s.PlanMetrics.DeleteRequests(ctx, by, p.ID); derr == nil {
			for _, q := range reqs {
				if q.CreatedAt.After(r.CreatedAt) {
					nonF2Cards++
				}
			}
		}
	}
	humanSignals := 0
	for _, sig := range sigs {
		if sig.Target == TargetHuman {
			humanSignals++
		}
	}
	nonF2Cards += humanSignals

	var qTotal, qPlan, qEsc, qBad int
	for _, q := range allQuestions {
		if !threads[q.ThreadRootID] || !q.CreatedAt.After(r.CreatedAt) {
			continue
		}
		if q.AskedBy == r.OrchestratorID {
			continue
		}
		qTotal++
		if q.AnsweredBy != nil && *q.AnsweredBy == r.OrchestratorID {
			qPlan++
			if q.FlaggedAt != nil {
				qBad++
			}
		}
		if q.EscalatedAt != nil || q.ToHuman {
			qEsc++
			nonF2Cards++
		}
	}

	pushCount := humanSignals + qEsc
	totalCards := nonF2Cards + manualF2Cards

	runsByRole := map[string]int{}
	var inTok, outTok int64
	var costUSD float64
	runsCount := 0
	for _, run := range wsRuns {
		if !threads[run.ThreadRootID] || run.CreatedAt.Before(r.CreatedAt) {
			continue
		}
		runsCount++
		inTok += run.InputTokens
		outTok += run.OutputTokens
		if run.EstimatedUSD != nil {
			costUSD += *run.EstimatedUSD
		}
		role := "general"
		if act, ok := actors[run.AgentID]; ok && act.AgentRole != "" {
			role = act.AgentRole
		}
		runsByRole[role]++
	}
	if r.RunsUsed > runsCount {
		runsCount = r.RunsUsed
	}

	weeklyByAcct := map[string]float64{}
	var weeklyTotal float64
	for _, dr := range dailyRows {
		if dr.PlanID != nil && *dr.PlanID == p.ID && dr.UsedPct > 0 {
			weeklyByAcct[dr.AccountKey] = round2(weeklyByAcct[dr.AccountKey] + dr.UsedPct)
			weeklyTotal += dr.UsedPct
		}
	}
	if weeklyTotal == 0 {
		for _, run := range wsRuns {
			if threads[run.ThreadRootID] && run.WeeklyDeltaPct != nil && *run.WeeklyDeltaPct > 0 {
				ak := cmp.Or(run.AccountKey, run.Client)
				weeklyByAcct[ak] = round2(weeklyByAcct[ak] + *run.WeeklyDeltaPct)
				weeklyTotal += *run.WeeklyDeltaPct
			}
		}
	}

	repair14d := 0
	if completedAt != nil && len(allAreas) > 0 {
		winEnd := completedAt.AddDate(0, 0, 14)
		for otherPlanID, otherItems := range itemsByPlan {
			if otherPlanID == p.ID {
				continue
			}
			otherPlan, ok := planByID[otherPlanID]
			if !ok || !otherPlan.CreatedAt.After(*completedAt) || otherPlan.CreatedAt.After(winEnd) {
				continue
			}
			lowerTitle := strings.ToLower(otherPlan.Title)
			isFix := strings.Contains(lowerTitle, "fix") || strings.Contains(lowerTitle, "javít") || strings.Contains(lowerTitle, "bug")
			if !isFix {
				continue
			}
			for _, oit := range otherItems {
				if AreasOverlap(allAreas, oit.Areas) {
					repair14d++
					break
				}
			}
		}
	}

	est := EstimatePlanCost(p.ID, items, 0, 0)
	divTasks := float64(max(1, activeCount))
	var firstTryPct *float64
	if integratedCount > 0 {
		v := round2(float64(firstTryCount) * 100 / float64(integratedCount))
		firstTryPct = &v
	}
	var qPlanPct float64
	if qTotal > 0 {
		qPlanPct = round2(float64(qPlan) * 100 / float64(qTotal))
	}

	// Orchestrator accuracy (16.0 gate): its answers not marked wrong in
	// the daily digest (7.4/8).
	var qCorrectPct *float64
	if qPlan > 0 {
		v := round2(float64(qPlan-qBad) * 100 / float64(qPlan))
		qCorrectPct = &v
	}

	return PlanMetric{
		PlanID:                    p.ID,
		PlanRef:                   p.Ref(),
		PlanTitle:                 p.Title,
		PlanState:                 p.State,
		StartedAt:                 r.CreatedAt,
		CompletedAt:               completedAt,
		Completed:                 completed,
		LeadTimeSeconds:           leadSec,
		TotalItems:                activeCount,
		IntegratedItems:           integratedCount,
		SItems:                    sCount,
		MItems:                    mCount,
		HumanMessages:             humanMsgs,
		HumanMessagesPerTask:      round2(float64(humanMsgs) / divTasks),
		HumanCardsTotal:           totalCards,
		HumanCardsNonF2:           nonF2Cards,
		HumanCardsPerTask:         round2(float64(totalCards) / divTasks),
		PushNotifications:         pushCount,
		QuestionsTotal:            qTotal,
		QuestionsAnsweredFromPlan: qPlan,
		QuestionsEscalated:        qEsc,
		QuestionsBadCount:         qBad,
		QuestionsPlanPct:          qPlanPct,
		QuestionsCorrectPct:       qCorrectPct,
		ReviewSendbacks:           reviewSendbacks,
		TestSendbacks:             testSendbacks,
		AcceptanceSendbacks:       acceptanceSendbacks,
		FirstTryAcceptPct:         firstTryPct,
		RunsUsed:                  runsCount,
		RunsPerTask:               round2(float64(runsCount) / divTasks),
		EstimatedRunsMin:          est.EstimatedRunsMin,
		EstimatedRunsMax:          est.EstimatedRunsMax,
		RunsByRole:                runsByRole,
		InputTokens:               inTok,
		OutputTokens:              outTok,
		CostUSD:                   round2(costUSD),
		WeeklyPctUsed:             round2(weeklyTotal),
		WeeklyPctByAccount:        weeklyByAcct,
		RepairPRs14d:              repair14d,
	}, nil
}

func (s *Service) buildABComparison(
	ctx context.Context,
	by identity.Actor,
	planMetrics []PlanMetric,
	baselines []ABBaseline,
	wsRuns []runs.Run,
	allQuestions []question.Question,
	actors map[ids.ID]identity.Actor,
	planThreads map[ids.ID]bool,
	itemThreads map[ids.ID]ids.ID,
) ABComparison {
	focusSummary := CohortSummary{}
	if len(planMetrics) > 0 {
		var msgPerTaskSum, cardsSum, runsPerTaskSum, costSum float64
		var leadSum int64
		var firstTrySum float64
		var firstTryCnt int
		for _, pm := range planMetrics {
			if pm.Completed {
				focusSummary.CompletedCount++
			}
			msgPerTaskSum += pm.HumanMessagesPerTask
			cardsSum += float64(pm.HumanCardsNonF2)
			leadSum += pm.LeadTimeSeconds
			runsPerTaskSum += pm.RunsPerTask
			costSum += pm.CostUSD
			focusSummary.TotalRepairPRs14d += pm.RepairPRs14d
			if pm.FirstTryAcceptPct != nil {
				firstTrySum += *pm.FirstTryAcceptPct
				firstTryCnt++
			}
		}
		n := float64(len(planMetrics))
		focusSummary.SampleCount = len(planMetrics)
		focusSummary.AvgHumanMessagesPerTask = round2(msgPerTaskSum / n)
		focusSummary.AvgHumanCards = round2(cardsSum / n)
		focusSummary.AvgLeadTimeSeconds = leadSum / int64(len(planMetrics))
		focusSummary.AvgRunsPerTask = round2(runsPerTaskSum / n)
		focusSummary.AvgCostUSD = round2(costSum / n)
		if firstTryCnt > 0 {
			v := round2(firstTrySum / float64(firstTryCnt))
			focusSummary.FirstTryAcceptPct = &v
		}
	}

	channelNames := map[ids.ID]string{}
	if s.ConvMetrics != nil {
		if chs, err := s.ConvMetrics.ListChannels(ctx, by, true); err == nil {
			for _, ch := range chs {
				channelNames[ch.ID] = ch.Name
			}
		}
	}

	type threadAgg struct {
		channelID ids.ID
		runsCount int
		costUSD   float64
		firstAt   time.Time
		lastAt    time.Time
	}
	byThread := map[ids.ID]*threadAgg{}
	for _, r := range wsRuns {
		if r.ThreadRootID == ids.Nil || planThreads[r.ThreadRootID] {
			continue
		}
		if _, isItem := itemThreads[r.ThreadRootID]; isItem {
			continue
		}
		ta, ok := byThread[r.ThreadRootID]
		if !ok {
			ta = &threadAgg{channelID: r.ChannelID, firstAt: r.CreatedAt, lastAt: r.CreatedAt}
			byThread[r.ThreadRootID] = ta
		}
		ta.runsCount++
		if r.EstimatedUSD != nil {
			ta.costUSD += *r.EstimatedUSD
		}
		if r.CreatedAt.Before(ta.firstAt) {
			ta.firstAt = r.CreatedAt
		}
		if r.CreatedAt.After(ta.lastAt) {
			ta.lastAt = r.CreatedAt
		}
	}

	qByThread := map[ids.ID]int{}
	for _, q := range allQuestions {
		if q.ToHuman || q.EscalatedAt != nil {
			qByThread[q.ThreadRootID]++
		}
	}

	var chThreads []ChannelBaselineThread
	for tid, ta := range byThread {
		if _, ok := channelNames[ta.channelID]; !ok && len(channelNames) > 0 {
			continue
		}
		title := tid.String()[:8]
		humanMsgs := 0
		startedAt := ta.firstAt
		if s.ConvMetrics != nil {
			root, replies, terr := s.ConvMetrics.Thread(ctx, by, tid)
			if terr != nil {
				continue
			}
			if root.Body != "" {
				title = textutil.Fit(strings.SplitN(root.Body, "\n", 2)[0], 80)
			}
			if root.CreatedAt.Before(startedAt) {
				startedAt = root.CreatedAt
			}
			for _, m := range append([]conversation.Message{root}, replies...) {
				if m.DeletedAt == nil && m.Kind == "text" {
					if act, ok := actors[m.AuthorID]; ok && act.Kind == identity.KindHuman {
						humanMsgs++
					}
				}
			}
		}
		chThreads = append(chThreads, ChannelBaselineThread{
			ThreadRootID:  tid,
			ChannelID:     ta.channelID,
			ChannelName:   channelNames[ta.channelID],
			Title:         title,
			HumanMessages: humanMsgs,
			Interruptions: qByThread[tid],
			RunsCount:     ta.runsCount,
			LeadSeconds:   max(int64(0), int64(ta.lastAt.Sub(startedAt).Seconds())),
			CostUSD:       round2(ta.costUSD),
			StartedAt:     startedAt,
			LastRunAt:     ta.lastAt,
		})
	}
	slices.SortFunc(chThreads, func(a, b ChannelBaselineThread) int { return b.LastRunAt.Compare(a.LastRunAt) })
	if len(chThreads) > 20 {
		chThreads = chThreads[:20]
	}

	channelsSummary := CohortSummary{}
	var chMsgSum, chCardsSum, chRunsSum, chCostSum float64
	var chLeadSum int64
	totalChSamples := 0
	for _, b := range baselines {
		totalChSamples++
		channelsSummary.CompletedCount++
		chMsgSum += float64(b.HumanMessages)
		chCardsSum += float64(b.HumanCards + b.Interruptions)
		chRunsSum += float64(b.RunsCount)
		chCostSum += b.CostUSD
		chLeadSum += b.LeadSeconds
		channelsSummary.TotalRepairPRs14d += b.RepairPRs14d
	}
	for _, ct := range chThreads {
		totalChSamples++
		chMsgSum += float64(ct.HumanMessages)
		chCardsSum += float64(ct.Interruptions)
		chRunsSum += float64(ct.RunsCount)
		chCostSum += ct.CostUSD
		chLeadSum += ct.LeadSeconds
	}
	if totalChSamples > 0 {
		nf := float64(totalChSamples)
		channelsSummary.SampleCount = totalChSamples
		channelsSummary.AvgHumanMessagesPerTask = round2(chMsgSum / nf)
		channelsSummary.AvgHumanCards = round2(chCardsSum / nf)
		channelsSummary.AvgLeadTimeSeconds = chLeadSum / int64(totalChSamples)
		channelsSummary.AvgRunsPerTask = round2(chRunsSum / nf)
		channelsSummary.AvgCostUSD = round2(chCostSum / nf)
	}
	if chThreads == nil {
		chThreads = []ChannelBaselineThread{}
	}

	return ABComparison{
		Focus:          focusSummary,
		Channels:       channelsSummary,
		Baselines:      baselines,
		ChannelThreads: chThreads,
	}
}

// sinceFocus keeps the sessions made since the workspace started with
// Focus on (the ones made earlier, e.g. from old agent notes, say nothing
// about Focus).
func sinceFocus(list []sessions.Session, since time.Time) []sessions.Session {
	out := make([]sessions.Session, 0, len(list))
	for _, sess := range list {
		if !sess.CreatedAt.Before(since) {
			out = append(out, sess)
		}
	}
	return out
}

// buildSessionMetrics computes the session telemetry (19.13) from the
// sessions, runs and questions since the workspace started with Focus on.
func buildSessionMetrics(sessList []sessions.Session, wsRuns []runs.Run, allQuestions []question.Question, since time.Time) SessionMetrics {
	m := SessionMetrics{}
	m.TotalSessions = len(sessList)
	sessThreads := map[ids.ID]bool{}
	for _, sess := range sessList {
		if sess.ThreadRootID != ids.Nil {
			sessThreads[sess.ThreadRootID] = true
		}
		if !sess.IsClosed() {
			m.ActiveSessions++
		}
		if sess.Stale {
			m.StaleSessions++
			m.StaleEventsTotal++
		}
		if sess.Unnamed {
			m.UntitledSessions++
		}
	}
	if m.TotalSessions > 0 {
		m.UntitledPct = round2(float64(m.UntitledSessions) * 100 / float64(m.TotalSessions))
	}

	var withSum, withoutSum int64
	var withCnt, withoutCnt, sessRunCnt int
	for _, r := range wsRuns {
		if r.CreatedAt.Before(since) {
			continue
		}
		if sessThreads[r.ThreadRootID] || r.HasSessionBlock {
			sessRunCnt++
		}
		tok := r.StartContextTokens
		if tok <= 0 {
			tok = r.ContextTokens
		}
		if tok <= 0 {
			continue
		}
		if r.HasSessionBlock {
			withSum += tok
			withCnt++
		} else {
			withoutSum += tok
			withoutCnt++
		}
	}
	if withCnt > 0 {
		m.AvgStartContextWithSession = withSum / int64(withCnt)
		m.SamplesWithSession = withCnt
	}
	if withoutCnt > 0 {
		m.AvgStartContextWithoutSession = withoutSum / int64(withoutCnt)
		m.SamplesWithoutSession = withoutCnt
	}
	if sessRunCnt > 0 {
		m.StaleRatioPct = round2(float64(m.StaleEventsTotal) * 100 / float64(sessRunCnt))
	} else if m.TotalSessions > 0 {
		m.StaleRatioPct = round2(float64(m.StaleSessions) * 100 / float64(m.TotalSessions))
	}

	var answerWaits []int64
	var waitSum int64
	for _, q := range allQuestions {
		if q.AnsweredAt == nil || (!q.ToHuman && q.EscalatedAt == nil) || q.CreatedAt.Before(since) {
			continue
		}
		if !sessThreads[q.ThreadRootID] && q.EscalatedAt == nil {
			continue
		}
		start := q.CreatedAt
		if q.EscalatedAt != nil {
			start = *q.EscalatedAt
		}
		sec := max(int64(0), int64(q.AnsweredAt.Sub(start).Seconds()))
		answerWaits = append(answerWaits, sec)
		waitSum += sec
	}
	if len(answerWaits) > 0 {
		slices.Sort(answerWaits)
		m.BlockedAnswerSamples = len(answerWaits)
		m.BlockedToAnswerAvgSeconds = waitSum / int64(len(answerWaits))
		m.BlockedToAnswerMedianSeconds = answerWaits[len(answerWaits)/2]
	}
	return m
}

func buildGateSummary(planMetrics []PlanMetric) GateSummary {
	g := GateSummary{
		MinPlansRequired: 2,
		MaxCardsAllowed:  5,
		MinCorrectPct:    80,
		MaxRatioAllowed:  2.0,
	}
	for _, pm := range planMetrics {
		if !pm.Completed {
			continue
		}
		g.CompletedPlans++
		if pm.HumanCardsNonF2 > g.MaxNonF2CardsPerPlan {
			g.MaxNonF2CardsPerPlan = pm.HumanCardsNonF2
		}
		if pm.EstimatedRunsMax > 0 {
			ratio := round2(float64(pm.RunsUsed) / float64(pm.EstimatedRunsMax))
			if ratio > g.MaxRunsToEstimateRatio {
				g.MaxRunsToEstimateRatio = ratio
			}
		}
		if pm.QuestionsCorrectPct != nil && (g.QuestionsCorrectPct == nil || *pm.QuestionsCorrectPct < *g.QuestionsCorrectPct) {
			v := *pm.QuestionsCorrectPct
			g.QuestionsCorrectPct = &v
		}
	}
	g.GateReady = g.CompletedPlans >= g.MinPlansRequired &&
		g.MaxNonF2CardsPerPlan <= g.MaxCardsAllowed &&
		g.MaxRunsToEstimateRatio <= g.MaxRatioAllowed &&
		(g.QuestionsCorrectPct == nil || *g.QuestionsCorrectPct >= float64(g.MinCorrectPct))
	return g
}
