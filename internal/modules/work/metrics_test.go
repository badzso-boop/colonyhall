// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"testing"
	"time"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/modules/runs"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/ids"
)

func TestBuildGateSummary(t *testing.T) {
	p1 := PlanMetric{Completed: true, HumanCardsNonF2: 3, RunsUsed: 12, EstimatedRunsMax: 10}
	p2 := PlanMetric{Completed: true, HumanCardsNonF2: 5, RunsUsed: 18, EstimatedRunsMax: 10}
	incomplete := PlanMetric{Completed: false, HumanCardsNonF2: 99, RunsUsed: 100, EstimatedRunsMax: 10}

	g := buildGateSummary([]PlanMetric{p1, p2, incomplete})
	if !g.GateReady || g.CompletedPlans != 2 || g.MaxNonF2CardsPerPlan != 5 || g.MaxRunsToEstimateRatio != 1.8 {
		t.Fatalf("gate ready unexpected: %+v", g)
	}

	// Exceeding 5 non-F2 cards or ratio > 2.0 or < 2 completed plans blocks the gate.
	tooManyCards := PlanMetric{Completed: true, HumanCardsNonF2: 6, RunsUsed: 10, EstimatedRunsMax: 10}
	if got := buildGateSummary([]PlanMetric{p1, tooManyCards}); got.GateReady {
		t.Fatalf("expected GateReady=false with 6 non-F2 cards: %+v", got)
	}

	tooHighRatio := PlanMetric{Completed: true, HumanCardsNonF2: 2, RunsUsed: 25, EstimatedRunsMax: 10}
	if got := buildGateSummary([]PlanMetric{p1, tooHighRatio}); got.GateReady || got.MaxRunsToEstimateRatio != 2.5 {
		t.Fatalf("expected GateReady=false with 2.5x ratio: %+v", got)
	}

	if got := buildGateSummary([]PlanMetric{p1}); got.GateReady || got.CompletedPlans != 1 {
		t.Fatalf("expected GateReady=false with only 1 completed plan: %+v", got)
	}
}

func TestBuildSessionMetrics(t *testing.T) {
	var gen ids.Sequential
	t0 := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	th1 := gen.New()
	th2 := gen.New()

	sessList := []sessions.Session{
		{ID: gen.New(), ThreadRootID: th1, Status: sessions.StatusActive, Stale: false, Unnamed: false},
		{ID: gen.New(), ThreadRootID: th2, Status: sessions.StatusDone, Stale: true, Unnamed: true},
	}
	wsRuns := []runs.Run{
		{ID: gen.New(), ThreadRootID: th1, HasSessionBlock: true, StartContextTokens: 4000},
		{ID: gen.New(), ThreadRootID: th2, HasSessionBlock: true, StartContextTokens: 6000},
		{ID: gen.New(), ThreadRootID: gen.New(), HasSessionBlock: false, StartContextTokens: 12000},
	}
	ans1 := t0.Add(30 * time.Second)
	ans2 := t0.Add(90 * time.Second)
	esc := t0.Add(150 * time.Second)
	ans3 := t0.Add(300 * time.Second) // 150s after escalation
	allQ := []question.Question{
		{ID: gen.New(), ThreadRootID: th1, ToHuman: true, CreatedAt: t0, AnsweredAt: &ans1},
		{ID: gen.New(), ThreadRootID: th2, ToHuman: true, CreatedAt: t0, AnsweredAt: &ans2},
		{ID: gen.New(), ThreadRootID: gen.New(), ToHuman: false, CreatedAt: t0, EscalatedAt: &esc, AnsweredAt: &ans3},
		{ID: gen.New(), ThreadRootID: gen.New(), ToHuman: false, CreatedAt: t0, AnsweredAt: &ans1}, // ignored: non-human non-session
	}

	m := buildSessionMetrics(sessList, wsRuns, allQ, time.Time{})
	if m.TotalSessions != 2 || m.ActiveSessions != 1 || m.StaleSessions != 1 || m.UntitledSessions != 1 || m.UntitledPct != 50 {
		t.Fatalf("session counts unexpected: %+v", m)
	}
	if m.StaleRatioPct != 50 {
		t.Fatalf("StaleRatioPct = %.2f, want 50", m.StaleRatioPct)
	}
	if m.AvgStartContextWithSession != 5000 || m.SamplesWithSession != 2 || m.AvgStartContextWithoutSession != 12000 || m.SamplesWithoutSession != 1 {
		t.Fatalf("start context averages unexpected: %+v", m)
	}
	if m.BlockedAnswerSamples != 3 || m.BlockedToAnswerAvgSeconds != 90 || m.BlockedToAnswerMedianSeconds != 90 {
		t.Fatalf("blocked->answer waits unexpected: %+v", m)
	}
}

// The session metrics count from when the workspace started with Focus
// on: the sessions, runs and questions from before are left out.
func TestBuildSessionMetricsSinceFocus(t *testing.T) {
	var gen ids.Sequential
	since := time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	before, after := since.Add(-time.Hour), since.Add(time.Hour)
	th := gen.New()
	all := []sessions.Session{
		{ID: gen.New(), ThreadRootID: gen.New(), Status: sessions.StatusActive, Unnamed: true, CreatedAt: before},
		{ID: gen.New(), ThreadRootID: th, Status: sessions.StatusActive, CreatedAt: since},
	}
	wsRuns := []runs.Run{
		{ID: gen.New(), ThreadRootID: gen.New(), StartContextTokens: 9000, CreatedAt: before},
		{ID: gen.New(), ThreadRootID: th, HasSessionBlock: true, StartContextTokens: 3000, CreatedAt: after},
	}
	ans := after.Add(time.Minute)
	allQ := []question.Question{
		{ID: gen.New(), ThreadRootID: th, ToHuman: true, CreatedAt: before, AnsweredAt: &ans},
		{ID: gen.New(), ThreadRootID: th, ToHuman: true, CreatedAt: after, AnsweredAt: &ans},
	}
	m := buildSessionMetrics(sinceFocus(all, since), wsRuns, allQ, since)
	if m.TotalSessions != 1 || m.UntitledSessions != 0 {
		t.Fatalf("sessions: %+v", m)
	}
	if m.SamplesWithSession != 1 || m.SamplesWithoutSession != 0 || m.AvgStartContextWithSession != 3000 {
		t.Fatalf("runs: %+v", m)
	}
	if m.BlockedAnswerSamples != 1 || m.BlockedToAnswerAvgSeconds != 60 {
		t.Fatalf("questions: %+v", m)
	}
}

func TestCreateABBaselineValidationAndRoleCheck(t *testing.T) {
	ctx := context.Background()
	var gen ids.Sequential
	ws := gen.New()
	svc := &Service{
		IDs:   &gen,
		Clock: clock.System{},
	}

	agent := identity.Actor{ID: gen.New(), WorkspaceID: ws, Kind: identity.KindAgent, Role: identity.RoleMember}
	if _, err := svc.CreateABBaseline(ctx, agent, CreateABBaselineInput{Title: "agent"}); !errors.Is(err, identity.ErrHumansOnly) {
		t.Fatalf("agent CreateABBaseline err = %v, want ErrHumansOnly", err)
	}
	member := identity.Actor{ID: gen.New(), WorkspaceID: ws, Kind: identity.KindHuman, Role: identity.RoleMember}
	if _, err := svc.CreateABBaseline(ctx, member, CreateABBaselineInput{Title: "member"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member CreateABBaseline err = %v, want ErrForbidden", err)
	}

	admin := identity.Actor{ID: gen.New(), WorkspaceID: ws, Kind: identity.KindHuman, Role: identity.RoleAdmin}
	if _, err := svc.CreateABBaseline(ctx, admin, CreateABBaselineInput{Title: "   "}); !errors.Is(err, ErrInvalidBaseline) {
		t.Fatalf("empty title err = %v, want ErrInvalidBaseline", err)
	}
	if _, err := svc.CreateABBaseline(ctx, admin, CreateABBaselineInput{Title: "Bad size", Size: "XL"}); !errors.Is(err, ErrInvalidBaseline) {
		t.Fatalf("bad size err = %v, want ErrInvalidBaseline", err)
	}
	if _, err := svc.CreateABBaseline(ctx, admin, CreateABBaselineInput{Title: "Negative runs", RunsCount: -1}); !errors.Is(err, ErrInvalidBaseline) {
		t.Fatalf("negative runs err = %v, want ErrInvalidBaseline", err)
	}
}
