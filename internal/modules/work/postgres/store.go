// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres is the Postgres work.Store.
package postgres

import (
	"context"
	"encoding/json"
	"time"

	"colonyhall/internal/modules/work"
	"colonyhall/internal/modules/work/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements work.Store on Postgres.
type Store struct{ DB *db.Postgres }

var _ work.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

func conflict(err error) error {
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

func i32p(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

func intp(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func orEmpty[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

func toRun(r sqlcgen.WorkPlanRun) work.Run {
	return work.Run{PlanID: r.PlanID, WorkspaceID: r.WorkspaceID, OrchestratorID: r.OrchestratorID, WorkerIDs: orEmpty(r.WorkerIds),
		Parallelism: int(r.Parallelism), BudgetRuns: intp(r.BudgetRuns), RunsUsed: int(r.RunsUsed), BudgetWarned: r.BudgetWarned,
		TargetEnvironment: r.TargetEnvironment, ApproveBreakdown: r.ApproveBreakdown, BreakdownState: r.BreakdownState,
		BreakdownNote: r.BreakdownNote, ApprovedBy: r.ApprovedBy, BreakdownProposedAt: r.BreakdownProposedAt,
		BreakdownApprovedBy: r.BreakdownApprovedBy, BreakdownApprovedAt: r.BreakdownApprovedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		ReviewerIDs: orEmpty(r.ReviewerIds), FinalPRNumber: int(r.FinalPrNumber), FinalPRURL: r.FinalPrUrl,
		DocumenterID: r.DocumenterID, SupervisorID: r.SupervisorID, DigestAt: r.DigestAt}
}

func toItem(r sqlcgen.WorkItem) (work.Item, error) {
	it := work.Item{ID: r.ID, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID, Number: int(r.Number), Title: r.Title,
		Description: r.Description, ProjectID: r.ProjectID, AssigneeID: r.AssigneeID, State: r.State, Size: r.Size, Wave: int(r.Wave),
		SkipTest: r.SkipTest, TestKind: r.TestKind, Environment: r.Environment, Refs: orEmpty(r.Refs), Areas: orEmpty(r.Areas),
		RuleSections: orEmpty(r.RuleSections), DependsOn: orEmpty(r.DependsOn), RulesVersion: intp(r.RulesVersion), Branch: r.Branch,
		PRURL: r.PrUrl, CommitSHA: r.CommitSha, Rounds: int(r.Rounds), OpenQuestions: int(r.OpenQuestions), HumanTouch: r.HumanTouch,
		BlockedReason: r.BlockedReason, Summary: r.Summary, TestRunID: r.TestRunID, ThreadRootID: r.ThreadRootID, CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, AssignedAt: r.AssignedAt, StartedAt: r.StartedAt,
		ReviewerID: r.ReviewerID, ReviewCommit: r.ReviewCommit, PRNumber: int(r.PrNumber), Kind: r.Kind, DocImpact: r.DocImpact, FailedRuns: int(r.FailedRuns), Checklist: []work.CheckItem{}, Findings: []work.Finding{}}
	if err := json.Unmarshal(r.Checklist, &it.Checklist); err != nil {
		return work.Item{}, err
	}
	if err := json.Unmarshal(r.Findings, &it.Findings); err != nil {
		return work.Item{}, err
	}
	it.Checklist, it.Findings = orEmpty(it.Checklist), orEmpty(it.Findings)
	return it, nil
}

func toItems(rows []sqlcgen.WorkItem, err error) ([]work.Item, error) {
	if err != nil {
		return nil, err
	}
	out := make([]work.Item, 0, len(rows))
	for _, r := range rows {
		it, err := toItem(r)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

func oneItem(r sqlcgen.WorkItem, err error) (work.Item, error) {
	if err != nil {
		return work.Item{}, db.NotFound(err)
	}
	return toItem(r)
}

func kindOr(k string) string {
	if k == "" {
		return work.ItemCode
	}
	return k
}

func jsonOf(v any) ([]byte, error) { return json.Marshal(v) }

// InsertRun implements work.Store.
func (s *Store) InsertRun(ctx context.Context, r work.Run) error {
	return conflict(s.q(ctx).InsertWorkRun(ctx, sqlcgen.InsertWorkRunParams{PlanID: r.PlanID, WorkspaceID: r.WorkspaceID,
		OrchestratorID: r.OrchestratorID, WorkerIds: r.WorkerIDs, Parallelism: int32(r.Parallelism), BudgetRuns: i32p(r.BudgetRuns),
		RunsUsed: int32(r.RunsUsed), BudgetWarned: r.BudgetWarned, TargetEnvironment: r.TargetEnvironment,
		ApproveBreakdown: r.ApproveBreakdown, BreakdownState: r.BreakdownState, BreakdownNote: r.BreakdownNote, ApprovedBy: r.ApprovedBy,
		BreakdownProposedAt: r.BreakdownProposedAt, BreakdownApprovedBy: r.BreakdownApprovedBy, BreakdownApprovedAt: r.BreakdownApprovedAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ReviewerIds: orEmpty(r.ReviewerIDs), DocumenterID: r.DocumenterID,
		SupervisorID: r.SupervisorID}))
}

// UpdateRun implements work.Store.
func (s *Store) UpdateRun(ctx context.Context, r work.Run) error {
	n, err := s.q(ctx).UpdateWorkRun(ctx, sqlcgen.UpdateWorkRunParams{RunsUsed: int32(r.RunsUsed), BudgetWarned: r.BudgetWarned,
		BreakdownState: r.BreakdownState, BreakdownNote: r.BreakdownNote, BreakdownProposedAt: r.BreakdownProposedAt,
		BreakdownApprovedBy: r.BreakdownApprovedBy, BreakdownApprovedAt: r.BreakdownApprovedAt, UpdatedAt: r.UpdatedAt,
		FinalPrNumber: int32(r.FinalPRNumber), FinalPrUrl: r.FinalPRURL, DigestAt: r.DigestAt, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID})
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}

// GetRun implements work.Store.
func (s *Store) GetRun(ctx context.Context, ws, planID ids.ID) (work.Run, error) {
	r, err := s.q(ctx).GetWorkRun(ctx, sqlcgen.GetWorkRunParams{WorkspaceID: ws, PlanID: planID})
	if err != nil {
		return work.Run{}, db.NotFound(err)
	}
	return toRun(r), nil
}

// RunsWithAgent implements work.Store.
func (s *Store) RunsWithAgent(ctx context.Context, ws, agentID ids.ID) ([]work.Run, error) {
	rows, err := s.q(ctx).WorkRunsWithAgent(ctx, sqlcgen.WorkRunsWithAgentParams{WorkspaceID: ws, AgentID: agentID})
	if err != nil {
		return nil, err
	}
	out := make([]work.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRun(r))
	}
	return out, nil
}

// InsertItem implements work.Store.
func (s *Store) InsertItem(ctx context.Context, it work.Item) error {
	cl, err := jsonOf(orEmpty(it.Checklist))
	if err != nil {
		return err
	}
	fs, err := jsonOf(orEmpty(it.Findings))
	if err != nil {
		return err
	}
	return conflict(s.q(ctx).InsertWorkItem(ctx, sqlcgen.InsertWorkItemParams{ID: it.ID, WorkspaceID: it.WorkspaceID, PlanID: it.PlanID,
		Number: int32(it.Number), Title: it.Title, Description: it.Description, ProjectID: it.ProjectID, AssigneeID: it.AssigneeID,
		State: it.State, Size: it.Size, Wave: int32(it.Wave), SkipTest: it.SkipTest, TestKind: it.TestKind, Environment: it.Environment,
		Refs: orEmpty(it.Refs), Areas: orEmpty(it.Areas), RuleSections: orEmpty(it.RuleSections), DependsOn: orEmpty(it.DependsOn),
		RulesVersion: i32p(it.RulesVersion), Branch: it.Branch, PrUrl: it.PRURL, CommitSha: it.CommitSHA, Rounds: int32(it.Rounds),
		OpenQuestions: int32(it.OpenQuestions), HumanTouch: it.HumanTouch, BlockedReason: it.BlockedReason, Summary: it.Summary,
		Checklist: cl, Findings: fs, TestRunID: it.TestRunID, ThreadRootID: it.ThreadRootID, CreatedBy: it.CreatedBy,
		CreatedAt: it.CreatedAt, UpdatedAt: it.UpdatedAt, AssignedAt: it.AssignedAt, StartedAt: it.StartedAt,
		ReviewerID: it.ReviewerID, ReviewCommit: it.ReviewCommit, PrNumber: int32(it.PRNumber),
		Kind: kindOr(it.Kind), DocImpact: it.DocImpact, FailedRuns: int32(it.FailedRuns)}))
}

// UpdateItem implements work.Store.
func (s *Store) UpdateItem(ctx context.Context, it work.Item) error {
	cl, err := jsonOf(orEmpty(it.Checklist))
	if err != nil {
		return err
	}
	fs, err := jsonOf(orEmpty(it.Findings))
	if err != nil {
		return err
	}
	n, err := s.q(ctx).UpdateWorkItem(ctx, sqlcgen.UpdateWorkItemParams{Title: it.Title, Description: it.Description,
		ProjectID: it.ProjectID, AssigneeID: it.AssigneeID, State: it.State, Size: it.Size, Wave: int32(it.Wave), SkipTest: it.SkipTest,
		TestKind: it.TestKind, Environment: it.Environment, Refs: orEmpty(it.Refs), Areas: orEmpty(it.Areas),
		RuleSections: orEmpty(it.RuleSections), DependsOn: orEmpty(it.DependsOn), RulesVersion: i32p(it.RulesVersion), Branch: it.Branch,
		PrUrl: it.PRURL, CommitSha: it.CommitSHA, Rounds: int32(it.Rounds), OpenQuestions: int32(it.OpenQuestions),
		HumanTouch: it.HumanTouch, BlockedReason: it.BlockedReason, Summary: it.Summary, Checklist: cl, Findings: fs,
		TestRunID: it.TestRunID, ThreadRootID: it.ThreadRootID, UpdatedAt: it.UpdatedAt, AssignedAt: it.AssignedAt,
		StartedAt: it.StartedAt, ReviewerID: it.ReviewerID, ReviewCommit: it.ReviewCommit, PrNumber: int32(it.PRNumber), DocImpact: it.DocImpact, FailedRuns: int32(it.FailedRuns),
		WorkspaceID: it.WorkspaceID, ID: it.ID})
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}

// InIntegration implements work.Store.
func (s *Store) InIntegration(ctx context.Context, limit int) ([]work.Item, error) {
	return toItems(s.q(ctx).WorkItemsInIntegration(ctx, int32(limit)))
}

// Watched implements work.Store.
func (s *Store) Watched(ctx context.Context, limit int) ([]work.Item, error) {
	return toItems(s.q(ctx).WatchedWorkItems(ctx, int32(limit)))
}

// InsertSignal implements work.Store.
func (s *Store) InsertSignal(ctx context.Context, sg work.Signal) (bool, error) {
	n, err := s.q(ctx).InsertWorkSignal(ctx, sqlcgen.InsertWorkSignalParams{ID: sg.ID, WorkspaceID: sg.WorkspaceID, PlanID: sg.PlanID,
		ItemID: sg.ItemID, Kind: sg.Kind, DedupeKey: sg.DedupeKey, Target: sg.Target, Note: sg.Note, ActorID: sg.ActorID,
		CreatedAt: sg.CreatedAt})
	if err != nil {
		return false, conflict(err)
	}
	return n > 0, nil
}

// ListSignals implements work.Store.
func (s *Store) ListSignals(ctx context.Context, ws, planID ids.ID) ([]work.Signal, error) {
	rows, err := s.q(ctx).ListWorkSignals(ctx, sqlcgen.ListWorkSignalsParams{WorkspaceID: ws, PlanID: planID})
	if err != nil {
		return nil, err
	}
	out := make([]work.Signal, 0, len(rows))
	for _, r := range rows {
		out = append(out, work.Signal{ID: r.ID, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID, ItemID: r.ItemID, Kind: r.Kind,
			DedupeKey: r.DedupeKey, Target: r.Target, Note: r.Note, ActorID: r.ActorID, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

// DigestDue implements work.Store.
func (s *Store) DigestDue(ctx context.Context, before time.Time, limit int) ([]work.Run, error) {
	rows, err := s.q(ctx).WorkDigestDue(ctx, sqlcgen.WorkDigestDueParams{Before: &before, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]work.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRun(r))
	}
	return out, nil
}

// GetItem implements work.Store.
func (s *Store) GetItem(ctx context.Context, ws, id ids.ID) (work.Item, error) {
	return oneItem(s.q(ctx).GetWorkItem(ctx, sqlcgen.GetWorkItemParams{WorkspaceID: ws, ID: id}))
}

// GetItemByNumber implements work.Store.
func (s *Store) GetItemByNumber(ctx context.Context, ws, planID ids.ID, number int) (work.Item, error) {
	return oneItem(s.q(ctx).GetWorkItemByNumber(ctx, sqlcgen.GetWorkItemByNumberParams{WorkspaceID: ws, PlanID: planID, Number: int32(number)}))
}

// GetItemByThread implements work.Store.
func (s *Store) GetItemByThread(ctx context.Context, ws, root ids.ID) (work.Item, error) {
	return oneItem(s.q(ctx).GetWorkItemByThread(ctx, sqlcgen.GetWorkItemByThreadParams{WorkspaceID: ws, ThreadRootID: &root}))
}

// ListItems implements work.Store.
func (s *Store) ListItems(ctx context.Context, ws, planID ids.ID) ([]work.Item, error) {
	return toItems(s.q(ctx).ListWorkItems(ctx, sqlcgen.ListWorkItemsParams{WorkspaceID: ws, PlanID: planID}))
}

// ActiveItems implements work.Store.
func (s *Store) ActiveItems(ctx context.Context, ws ids.ID) ([]work.Item, error) {
	return toItems(s.q(ctx).ActiveWorkItems(ctx, ws))
}

// ItemsOf implements work.Store.
func (s *Store) ItemsOf(ctx context.Context, ws, agentID ids.ID) ([]work.Item, error) {
	return toItems(s.q(ctx).WorkItemsOf(ctx, sqlcgen.WorkItemsOfParams{WorkspaceID: ws, AssigneeID: &agentID}))
}

// NextNumber implements work.Store.
func (s *Store) NextNumber(ctx context.Context, ws, planID ids.ID) (int, error) {
	n, err := s.q(ctx).NextWorkItemNumber(ctx, sqlcgen.NextWorkItemNumberParams{WorkspaceID: ws, PlanID: planID})
	return int(n), err
}

// InsertEvent implements work.Store.
func (s *Store) InsertEvent(ctx context.Context, e work.Event) error {
	details := e.Details
	if details == nil {
		details = map[string]any{}
	}
	b, err := jsonOf(details)
	if err != nil {
		return err
	}
	return s.q(ctx).InsertWorkItemEvent(ctx, sqlcgen.InsertWorkItemEventParams{ID: e.ID, WorkspaceID: e.WorkspaceID, ItemID: e.ItemID,
		Kind: e.Kind, FromState: e.FromState, ToState: e.ToState, ActorID: e.ActorID, Note: e.Note, Details: b, CreatedAt: e.CreatedAt})
}

// ListEvents implements work.Store.
func (s *Store) ListEvents(ctx context.Context, ws, itemID ids.ID) ([]work.Event, error) {
	rows, err := s.q(ctx).ListWorkItemEvents(ctx, sqlcgen.ListWorkItemEventsParams{WorkspaceID: ws, ItemID: itemID})
	if err != nil {
		return nil, err
	}
	out := make([]work.Event, 0, len(rows))
	for _, r := range rows {
		e := work.Event{ID: r.ID, WorkspaceID: r.WorkspaceID, ItemID: r.ItemID, Kind: r.Kind, FromState: r.FromState,
			ToState: r.ToState, ActorID: r.ActorID, Note: r.Note, CreatedAt: r.CreatedAt, Details: map[string]any{}}
		if err := json.Unmarshal(r.Details, &e.Details); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}
