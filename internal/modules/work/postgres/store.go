// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres is the Postgres work.Store.
package postgres

import (
	"context"
	"encoding/json"
	"maps"
	"time"

	"colonyhall/internal/modules/work"
	"colonyhall/internal/modules/work/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/ptr"
)

// Store implements work.Store on Postgres.
type Store struct{ DB *db.Postgres }

var _ work.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

func orEmpty[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

func toRun(r sqlcgen.WorkPlanRun) work.Run {
	finals := []work.FinalPR{}
	_ = json.Unmarshal(r.FinalPrs, &finals) // a jsonb array by the column's check
	return work.Run{FinalPRs: finals, PlanID: r.PlanID, WorkspaceID: r.WorkspaceID, Version: r.Version, OrchestratorID: r.OrchestratorID, WorkerIDs: orEmpty(r.WorkerIds),
		Parallelism: int(r.Parallelism), BudgetRuns: ptr.Int(r.BudgetRuns), RunsUsed: int(r.RunsUsed), BudgetWarned: r.BudgetWarned,
		TargetEnvironment: r.TargetEnvironment, ApproveBreakdown: r.ApproveBreakdown, BreakdownState: r.BreakdownState,
		BreakdownNote: r.BreakdownNote, ApprovedBy: r.ApprovedBy, BreakdownProposedAt: r.BreakdownProposedAt,
		BreakdownApprovedBy: r.BreakdownApprovedBy, BreakdownApprovedAt: r.BreakdownApprovedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		ReviewerIDs: orEmpty(r.ReviewerIds), FinalPRNumber: int(r.FinalPrNumber), FinalPRURL: r.FinalPrUrl,
		DocumenterID: r.DocumenterID, SupervisorID: r.SupervisorID, DigestAt: r.DigestAt, TesterIDs: orEmpty(r.TesterIds),
		AcceptedAt: r.AcceptedAt, AcceptedBy: r.AcceptedBy, ClosedAt: r.ClosedAt,
		APIBranch: r.ApiBranch, APIPRNumber: int(r.ApiPrNumber), APIPRURL: r.ApiPrUrl, APIPRReported: r.ApiPrReported}
}

func toItem(r sqlcgen.WorkItem) (work.Item, error) {
	it := work.Item{ID: r.ID, WorkspaceID: r.WorkspaceID, Version: r.Version, PlanID: r.PlanID, Number: int(r.Number), Title: r.Title,
		Description: r.Description, ProjectID: r.ProjectID, AssigneeID: r.AssigneeID, State: r.State, Size: r.Size, Wave: int(r.Wave),
		SkipTest: r.SkipTest, TestKind: r.TestKind, Environment: r.Environment, Refs: orEmpty(r.Refs), Areas: orEmpty(r.Areas),
		RuleSections: orEmpty(r.RuleSections), DependsOn: orEmpty(r.DependsOn), RulesVersion: ptr.Int(r.RulesVersion), Branch: r.Branch,
		PRURL: r.PrUrl, CommitSHA: r.CommitSha, Rounds: int(r.Rounds), OpenQuestions: int(r.OpenQuestions), HumanTouch: r.HumanTouch,
		BlockedReason: r.BlockedReason, Summary: r.Summary, TestRunID: r.TestRunID, ThreadRootID: r.ThreadRootID, CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, AssignedAt: r.AssignedAt, StartedAt: r.StartedAt,
		ReviewerID: r.ReviewerID, ReviewCommit: r.ReviewCommit, PRNumber: int(r.PrNumber), Kind: r.Kind, DocImpact: r.DocImpact, TesterID: r.TesterID,
		BudgetWaitReason: r.BudgetWaitReason, BudgetWaitUntil: r.BudgetWaitUntil, FailedRuns: int(r.FailedRuns), SessionName: r.SessionName,
		Checklist: []work.CheckItem{}, Findings: []work.Finding{}}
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

// InsertRun implements work.Store.
func (s *Store) InsertRun(ctx context.Context, r work.Run) error {
	return db.Conflict(s.q(ctx).InsertWorkRun(ctx, sqlcgen.InsertWorkRunParams{PlanID: r.PlanID, WorkspaceID: r.WorkspaceID,
		OrchestratorID: r.OrchestratorID, WorkerIds: r.WorkerIDs, Parallelism: int32(r.Parallelism), BudgetRuns: ptr.Int32(r.BudgetRuns),
		RunsUsed: int32(r.RunsUsed), BudgetWarned: r.BudgetWarned, TargetEnvironment: r.TargetEnvironment,
		ApproveBreakdown: r.ApproveBreakdown, BreakdownState: r.BreakdownState, BreakdownNote: r.BreakdownNote, ApprovedBy: r.ApprovedBy,
		BreakdownProposedAt: r.BreakdownProposedAt, BreakdownApprovedBy: r.BreakdownApprovedBy, BreakdownApprovedAt: r.BreakdownApprovedAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ReviewerIds: orEmpty(r.ReviewerIDs), DocumenterID: r.DocumenterID,
		SupervisorID: r.SupervisorID, TesterIds: orEmpty(r.TesterIDs)}))
}

// UpdateRun implements work.Store.
func (s *Store) UpdateRun(ctx context.Context, r *work.Run) error {
	finals := r.FinalPRs
	if finals == nil {
		finals = []work.FinalPR{}
	}
	finalsJSON, err := json.Marshal(finals)
	if err != nil {
		return err
	}
	n, err := s.q(ctx).UpdateWorkRun(ctx, sqlcgen.UpdateWorkRunParams{FinalPrs: finalsJSON, RunsUsed: int32(r.RunsUsed), BudgetWarned: r.BudgetWarned,
		BreakdownState: r.BreakdownState, BreakdownNote: r.BreakdownNote, BreakdownProposedAt: r.BreakdownProposedAt,
		BreakdownApprovedBy: r.BreakdownApprovedBy, BreakdownApprovedAt: r.BreakdownApprovedAt, UpdatedAt: r.UpdatedAt,
		FinalPrNumber: int32(r.FinalPRNumber), FinalPrUrl: r.FinalPRURL, DigestAt: r.DigestAt, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID,
		AcceptedAt: r.AcceptedAt, AcceptedBy: r.AcceptedBy, ClosedAt: r.ClosedAt,
		ApiBranch: r.APIBranch, ApiPrNumber: int32(r.APIPRNumber), ApiPrUrl: r.APIPRURL, ApiPrReported: r.APIPRReported, Version: r.Version,
		TesterIds: orEmpty(r.TesterIDs)})
	if err != nil {
		return err
	}
	if n == 0 {
		// Gone, or another write got there first.
		if _, err := s.q(ctx).GetWorkRun(ctx, sqlcgen.GetWorkRunParams{WorkspaceID: r.WorkspaceID, PlanID: r.PlanID}); err != nil {
			return db.NotFound(err)
		}
		return db.ErrConflict
	}
	r.Version++
	return nil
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
	cl, err := json.Marshal(orEmpty(it.Checklist))
	if err != nil {
		return err
	}
	fs, err := json.Marshal(orEmpty(it.Findings))
	if err != nil {
		return err
	}
	return db.Conflict(s.q(ctx).InsertWorkItem(ctx, sqlcgen.InsertWorkItemParams{ID: it.ID, WorkspaceID: it.WorkspaceID, PlanID: it.PlanID,
		Number: int32(it.Number), Title: it.Title, Description: it.Description, ProjectID: it.ProjectID, AssigneeID: it.AssigneeID,
		State: it.State, Size: it.Size, Wave: int32(it.Wave), SkipTest: it.SkipTest, TestKind: it.TestKind, Environment: it.Environment,
		Refs: orEmpty(it.Refs), Areas: orEmpty(it.Areas), RuleSections: orEmpty(it.RuleSections), DependsOn: orEmpty(it.DependsOn),
		RulesVersion: ptr.Int32(it.RulesVersion), Branch: it.Branch, PrUrl: it.PRURL, CommitSha: it.CommitSHA, Rounds: int32(it.Rounds),
		OpenQuestions: int32(it.OpenQuestions), HumanTouch: it.HumanTouch, BlockedReason: it.BlockedReason, Summary: it.Summary,
		Checklist: cl, Findings: fs, TestRunID: it.TestRunID, ThreadRootID: it.ThreadRootID, CreatedBy: it.CreatedBy,
		CreatedAt: it.CreatedAt, UpdatedAt: it.UpdatedAt, AssignedAt: it.AssignedAt, StartedAt: it.StartedAt,
		ReviewerID: it.ReviewerID, ReviewCommit: it.ReviewCommit, PrNumber: int32(it.PRNumber),
		Kind: kindOr(it.Kind), DocImpact: it.DocImpact, BudgetWaitReason: it.BudgetWaitReason, BudgetWaitUntil: it.BudgetWaitUntil,
		FailedRuns: int32(it.FailedRuns), TesterID: it.TesterID, SessionName: it.SessionName}))
}

// UpdateItem implements work.Store.
func (s *Store) UpdateItem(ctx context.Context, it *work.Item) error {
	return s.updateItem(ctx, it, nil)
}

// MoveItem implements work.Store.
func (s *Store) MoveItem(ctx context.Context, it *work.Item, from string) error {
	return s.updateItem(ctx, it, &from)
}

func (s *Store) updateItem(ctx context.Context, it *work.Item, from *string) error {
	cl, err := json.Marshal(orEmpty(it.Checklist))
	if err != nil {
		return err
	}
	fs, err := json.Marshal(orEmpty(it.Findings))
	if err != nil {
		return err
	}
	n, err := s.q(ctx).UpdateWorkItem(ctx, sqlcgen.UpdateWorkItemParams{Title: it.Title, Description: it.Description,
		ProjectID: it.ProjectID, AssigneeID: it.AssigneeID, State: it.State, Size: it.Size, Wave: int32(it.Wave), SkipTest: it.SkipTest,
		TestKind: it.TestKind, Environment: it.Environment, Refs: orEmpty(it.Refs), Areas: orEmpty(it.Areas),
		RuleSections: orEmpty(it.RuleSections), DependsOn: orEmpty(it.DependsOn), RulesVersion: ptr.Int32(it.RulesVersion), Branch: it.Branch,
		PrUrl: it.PRURL, CommitSha: it.CommitSHA, Rounds: int32(it.Rounds), OpenQuestions: int32(it.OpenQuestions),
		HumanTouch: it.HumanTouch, BlockedReason: it.BlockedReason, Summary: it.Summary, Checklist: cl, Findings: fs,
		TestRunID: it.TestRunID, ThreadRootID: it.ThreadRootID, UpdatedAt: it.UpdatedAt, AssignedAt: it.AssignedAt,
		StartedAt: it.StartedAt, ReviewerID: it.ReviewerID, ReviewCommit: it.ReviewCommit, PrNumber: int32(it.PRNumber),
		DocImpact: it.DocImpact, FailedRuns: int32(it.FailedRuns), BudgetWaitReason: it.BudgetWaitReason, BudgetWaitUntil: it.BudgetWaitUntil,
		TesterID: it.TesterID, SessionName: it.SessionName, WorkspaceID: it.WorkspaceID, ID: it.ID, Version: it.Version, FromState: from})
	if err != nil {
		return err
	}
	if n == 0 {
		// Gone, or another write got there first.
		if _, err := s.q(ctx).GetWorkItem(ctx, sqlcgen.GetWorkItemParams{WorkspaceID: it.WorkspaceID, ID: it.ID}); err != nil {
			return db.NotFound(err)
		}
		return db.ErrConflict
	}
	it.Version++
	return nil
}

// InIntegration implements work.Store.
func (s *Store) InIntegration(ctx context.Context, limit int) ([]work.Item, error) {
	return toItems(s.q(ctx).WorkItemsInIntegration(ctx, int32(limit)))
}

// APIPullRuns implements work.Store.
func (s *Store) APIPullRuns(ctx context.Context, limit int) ([]work.Run, error) {
	rows, err := s.q(ctx).APIPullWorkRuns(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	out := make([]work.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRun(r))
	}
	return out, nil
}

// FinalRetryRuns implements work.Store.
func (s *Store) FinalRetryRuns(ctx context.Context, limit int) ([]work.Run, error) {
	rows, err := s.q(ctx).FinalRetryWorkRuns(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	out := make([]work.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRun(r))
	}
	return out, nil
}

// AcceptedRuns implements work.Store.
func (s *Store) AcceptedRuns(ctx context.Context, limit int) ([]work.Run, error) {
	rows, err := s.q(ctx).AcceptedWorkRuns(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	out := make([]work.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRun(r))
	}
	return out, nil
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
		return false, db.Conflict(err)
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
	b, err := json.Marshal(details)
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

// GetWorkspaceBudget implements work.Store.
func (s *Store) GetWorkspaceBudget(ctx context.Context, ws ids.ID) (work.WorkspaceBudget, error) {
	r, err := s.q(ctx).GetWorkspaceBudget(ctx, ws)
	if err != nil {
		return work.WorkspaceBudget{}, db.NotFound(err)
	}
	return work.WorkspaceBudget{
		WorkspaceID:        r.WorkspaceID,
		Timezone:           r.Timezone,
		DailyShareCap:      r.DailyShareCap,
		FiveHourStartLimit: int(r.FiveHourStartLimit),
		WeeklyReserve:      int(r.WeeklyReserve),
		Supervisor: work.SupervisorSettings{
			StallAfterS: minutes(r.StallAfterSMin), StallAfterM: minutes(r.StallAfterMMin), FailedRuns: int(r.FailedRunsSignal),
			ChatterLimit: int(r.ChatterLimit), ChatterWindow: minutes(r.ChatterWindowMin), QuestionTimeout: minutes(r.QuestionTimeoutMin),
			OfflineReassign: offMinutes(r.WorkerOfflineReassignMin)},
		UpdatedBy: r.UpdatedBy,
		UpdatedAt: r.UpdatedAt,
	}, nil
}

// UpsertWorkspaceBudget implements work.Store.
func (s *Store) UpsertWorkspaceBudget(ctx context.Context, b work.WorkspaceBudget) error {
	return s.q(ctx).UpsertWorkspaceBudget(ctx, sqlcgen.UpsertWorkspaceBudgetParams{
		WorkspaceID:              b.WorkspaceID,
		Timezone:                 b.Timezone,
		DailyShareCap:            b.DailyShareCap,
		FiveHourStartLimit:       int32(b.FiveHourStartLimit),
		WeeklyReserve:            int32(b.WeeklyReserve),
		UpdatedBy:                b.UpdatedBy,
		UpdatedAt:                b.UpdatedAt,
		StallAfterSMin:           inMinutes(b.Supervisor.StallAfterS),
		StallAfterMMin:           inMinutes(b.Supervisor.StallAfterM),
		FailedRunsSignal:         int32(b.Supervisor.FailedRuns),
		ChatterLimit:             int32(b.Supervisor.ChatterLimit),
		ChatterWindowMin:         inMinutes(b.Supervisor.ChatterWindow),
		QuestionTimeoutMin:       inMinutes(b.Supervisor.QuestionTimeout),
		WorkerOfflineReassignMin: inOffMinutes(b.Supervisor.OfflineReassign),
	})
}

func minutes(n int32) time.Duration   { return time.Duration(n) * time.Minute }
func inMinutes(d time.Duration) int32 { return int32(d / time.Minute) }

// offMinutes reads a duration whose 0 means off.
func offMinutes(n int32) time.Duration {
	if n == 0 {
		return work.OfflineReassignOff
	}
	return minutes(n)
}

// inOffMinutes writes a duration whose 0 means off; the zero duration is
// the default.
func inOffMinutes(d time.Duration) int32 {
	switch {
	case d < 0:
		return 0
	case d == 0:
		return inMinutes(work.OfflineReassign)
	}
	return inMinutes(d)
}

func toAccountBudget(r sqlcgen.WorkAccountBudget) work.AccountBudget {
	return work.AccountBudget{
		ID:                  r.ID,
		WorkspaceID:         r.WorkspaceID,
		AccountKey:          r.AccountKey,
		Client:              r.Client,
		Label:               r.Label,
		HostID:              r.HostID,
		FiveHourPct:         r.FiveHourPct,
		FiveHourResetsAt:    r.FiveHourResetsAt,
		SevenDayPct:         r.SevenDayPct,
		SevenDayResetsAt:    r.SevenDayResetsAt,
		WarnPct:             int(r.WarnPct),
		ReservePct:          int(r.ReservePct),
		Paused:              r.Paused,
		SnapshotDay:         r.SnapshotDay,
		SnapshotSevenDayPct: r.SnapshotSevenDayPct,
		DailyAllowancePct:   r.DailyAllowancePct,
		DailyUsedPct:        r.DailyUsedPct,
		DailyOverrunPct:     r.DailyOverrunPct,
		ConsecutiveCapDays:  int(r.ConsecutiveCapDays),
		LastCapDay:          r.LastCapDay,
		MidweekSignalDay:    r.MidweekSignalDay,
		CapStreakSignalDay:  r.CapStreakSignalDay,
		UpdatedAt:           r.UpdatedAt,
	}
}

// ListAccountBudgets implements work.Store.
func (s *Store) ListAccountBudgets(ctx context.Context, ws ids.ID) ([]work.AccountBudget, error) {
	rows, err := s.q(ctx).ListAccountBudgets(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]work.AccountBudget, 0, len(rows))
	for _, r := range rows {
		out = append(out, toAccountBudget(r))
	}
	return out, nil
}

// ListAllAccountBudgets implements work.Store.
func (s *Store) ListAllAccountBudgets(ctx context.Context) ([]work.AccountBudget, error) {
	rows, err := s.q(ctx).ListAllAccountBudgets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]work.AccountBudget, 0, len(rows))
	for _, r := range rows {
		out = append(out, toAccountBudget(r))
	}
	return out, nil
}

// GetAccountBudget implements work.Store.
func (s *Store) GetAccountBudget(ctx context.Context, ws ids.ID, accountKey string) (work.AccountBudget, error) {
	r, err := s.q(ctx).GetAccountBudget(ctx, sqlcgen.GetAccountBudgetParams{WorkspaceID: ws, AccountKey: accountKey})
	if err != nil {
		return work.AccountBudget{}, db.NotFound(err)
	}
	return toAccountBudget(r), nil
}

// UpsertAccountBudget implements work.Store.
func (s *Store) UpsertAccountBudget(ctx context.Context, a work.AccountBudget) error {
	return s.q(ctx).UpsertAccountBudget(ctx, sqlcgen.UpsertAccountBudgetParams{
		ID:                  a.ID,
		WorkspaceID:         a.WorkspaceID,
		AccountKey:          a.AccountKey,
		Client:              a.Client,
		Label:               a.Label,
		HostID:              a.HostID,
		FiveHourPct:         a.FiveHourPct,
		FiveHourResetsAt:    a.FiveHourResetsAt,
		SevenDayPct:         a.SevenDayPct,
		SevenDayResetsAt:    a.SevenDayResetsAt,
		WarnPct:             int32(a.WarnPct),
		ReservePct:          int32(a.ReservePct),
		Paused:              a.Paused,
		SnapshotDay:         a.SnapshotDay,
		SnapshotSevenDayPct: a.SnapshotSevenDayPct,
		DailyAllowancePct:   a.DailyAllowancePct,
		DailyUsedPct:        a.DailyUsedPct,
		DailyOverrunPct:     a.DailyOverrunPct,
		ConsecutiveCapDays:  int32(a.ConsecutiveCapDays),
		LastCapDay:          a.LastCapDay,
		MidweekSignalDay:    a.MidweekSignalDay,
		CapStreakSignalDay:  a.CapStreakSignalDay,
		UpdatedAt:           a.UpdatedAt,
	})
}

// ListAgentAccounts implements work.Store.
func (s *Store) ListAgentAccounts(ctx context.Context, ws ids.ID) ([]work.AgentAccount, error) {
	rows, err := s.q(ctx).ListAgentAccounts(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]work.AgentAccount, 0, len(rows))
	for _, r := range rows {
		out = append(out, work.AgentAccount{
			AgentID:     r.AgentID,
			WorkspaceID: r.WorkspaceID,
			AccountKey:  r.AccountKey,
			UpdatedBy:   r.UpdatedBy,
			UpdatedAt:   r.UpdatedAt,
		})
	}
	return out, nil
}

// UpsertAgentAccount implements work.Store.
func (s *Store) UpsertAgentAccount(ctx context.Context, a work.AgentAccount) error {
	return s.q(ctx).UpsertAgentAccount(ctx, sqlcgen.UpsertAgentAccountParams{
		AgentID:     a.AgentID,
		WorkspaceID: a.WorkspaceID,
		AccountKey:  a.AccountKey,
		UpdatedBy:   a.UpdatedBy,
		UpdatedAt:   a.UpdatedAt,
	})
}

// DeleteAgentAccount implements work.Store.
func (s *Store) DeleteAgentAccount(ctx context.Context, ws, agentID ids.ID) error {
	return s.q(ctx).DeleteAgentAccount(ctx, sqlcgen.DeleteAgentAccountParams{WorkspaceID: ws, AgentID: agentID})
}

// InsertBudgetOverride implements work.Store.
func (s *Store) InsertBudgetOverride(ctx context.Context, o work.BudgetOverride) error {
	shares := o.DayShares
	if shares == nil {
		shares = map[string]float64{}
	}
	b, err := json.Marshal(shares)
	if err != nil {
		return err
	}
	return db.Conflict(s.q(ctx).InsertBudgetOverride(ctx, sqlcgen.InsertBudgetOverrideParams{
		ID:           o.ID,
		WorkspaceID:  o.WorkspaceID,
		PlanID:       o.PlanID,
		AccountKey:   o.AccountKey,
		Kind:         o.Kind,
		Day:          o.Day,
		ExtraPct:     o.ExtraPct,
		DayShares:    b,
		AllowWeekend: o.AllowWeekend,
		Until:        o.Until,
		Reason:       o.Reason,
		CreatedBy:    o.CreatedBy,
		CreatedAt:    o.CreatedAt,
	}))
}

// ListBudgetOverrides implements work.Store.
func (s *Store) ListBudgetOverrides(ctx context.Context, ws ids.ID, planID *ids.ID, limit int) ([]work.BudgetOverride, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows []sqlcgen.WorkBudgetOverride
	var err error
	if planID != nil {
		rows, err = s.q(ctx).ListBudgetOverridesByPlan(ctx, sqlcgen.ListBudgetOverridesByPlanParams{
			WorkspaceID: ws, PlanID: planID, MaxRows: int32(limit),
		})
	} else {
		rows, err = s.q(ctx).ListBudgetOverrides(ctx, sqlcgen.ListBudgetOverridesParams{
			WorkspaceID: ws, MaxRows: int32(limit),
		})
	}
	if err != nil {
		return nil, err
	}
	out := make([]work.BudgetOverride, 0, len(rows))
	for _, r := range rows {
		shares := map[string]float64{}
		if len(r.DayShares) > 0 {
			_ = json.Unmarshal(r.DayShares, &shares)
		}
		out = append(out, work.BudgetOverride{
			ID:           r.ID,
			WorkspaceID:  r.WorkspaceID,
			PlanID:       r.PlanID,
			AccountKey:   r.AccountKey,
			Kind:         r.Kind,
			Day:          r.Day,
			ExtraPct:     r.ExtraPct,
			DayShares:    maps.Clone(shares),
			AllowWeekend: r.AllowWeekend,
			Until:        r.Until,
			Reason:       r.Reason,
			CreatedBy:    r.CreatedBy,
			CreatedAt:    r.CreatedAt,
		})
	}
	return out, nil
}

// ListBudgetDaily implements work.Store.
func (s *Store) ListBudgetDaily(ctx context.Context, ws ids.ID, sinceDay string, limit int) ([]work.BudgetDaily, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.q(ctx).ListBudgetDaily(ctx, sqlcgen.ListBudgetDailyParams{
		WorkspaceID: ws, SinceDay: sinceDay, MaxRows: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]work.BudgetDaily, 0, len(rows))
	for _, r := range rows {
		out = append(out, work.BudgetDaily{
			ID:            r.ID,
			WorkspaceID:   r.WorkspaceID,
			Day:           r.Day,
			AccountKey:    r.AccountKey,
			PlanKey:       r.PlanKey,
			PlanID:        r.PlanID,
			UsedPct:       r.UsedPct,
			OverrunPct:    r.OverrunPct,
			WaitedItems:   int(r.WaitedItems),
			OverrideCount: int(r.OverrideCount),
			UpdatedAt:     r.UpdatedAt,
		})
	}
	return out, nil
}

// AddBudgetDaily implements work.Store.
func (s *Store) AddBudgetDaily(ctx context.Context, d work.BudgetDaily) error {
	return s.q(ctx).UpsertBudgetDaily(ctx, sqlcgen.UpsertBudgetDailyParams{
		ID:            d.ID,
		WorkspaceID:   d.WorkspaceID,
		Day:           d.Day,
		AccountKey:    d.AccountKey,
		PlanKey:       d.PlanKey,
		PlanID:        d.PlanID,
		UsedPct:       d.UsedPct,
		OverrunPct:    d.OverrunPct,
		WaitedItems:   int32(d.WaitedItems),
		OverrideCount: int32(d.OverrideCount),
		UpdatedAt:     d.UpdatedAt,
	})
}

// ListActiveRuns implements work.Store.
func (s *Store) ListActiveRuns(ctx context.Context, ws ids.ID) ([]work.Run, error) {
	rows, err := s.q(ctx).ListActiveRunsForSchedule(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]work.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRun(r))
	}
	return out, nil
}

// ListAllActiveRunWorkspaces implements work.Store.
func (s *Store) ListAllActiveRunWorkspaces(ctx context.Context) ([]ids.ID, error) {
	return s.q(ctx).ListAllActiveRunWorkspaces(ctx)
}

// ListRuns implements work.Store.
func (s *Store) ListRuns(ctx context.Context, ws ids.ID) ([]work.Run, error) {
	rows, err := s.q(ctx).ListWorkRuns(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]work.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRun(r))
	}
	return out, nil
}

// ListWorkspaceItems implements work.Store.
func (s *Store) ListWorkspaceItems(ctx context.Context, ws ids.ID) ([]work.Item, error) {
	return toItems(s.q(ctx).ListWorkspaceWorkItems(ctx, ws))
}

// ListPlanEvents implements work.Store.
func (s *Store) ListPlanEvents(ctx context.Context, ws, planID ids.ID) ([]work.Event, error) {
	rows, err := s.q(ctx).ListWorkPlanEvents(ctx, sqlcgen.ListWorkPlanEventsParams{WorkspaceID: ws, PlanID: planID})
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

// InsertABBaseline implements work.Store.
func (s *Store) InsertABBaseline(ctx context.Context, b work.ABBaseline) error {
	return db.Conflict(s.q(ctx).InsertABBaseline(ctx, sqlcgen.InsertABBaselineParams{
		ID:            b.ID,
		WorkspaceID:   b.WorkspaceID,
		Title:         b.Title,
		Size:          b.Size,
		ThreadRootID:  b.ThreadRootID,
		HumanMessages: int32(b.HumanMessages),
		HumanCards:    int32(b.HumanCards),
		Interruptions: int32(b.Interruptions),
		RunsCount:     int32(b.RunsCount),
		LeadSeconds:   b.LeadSeconds,
		RepairPrs14d:  int32(b.RepairPRs14d),
		CostUsd:       b.CostUSD,
		Note:          b.Note,
		CreatedBy:     b.CreatedBy,
		CreatedAt:     b.CreatedAt,
	}))
}

// ListABBaselines implements work.Store.
func (s *Store) ListABBaselines(ctx context.Context, ws ids.ID) ([]work.ABBaseline, error) {
	rows, err := s.q(ctx).ListABBaselines(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]work.ABBaseline, 0, len(rows))
	for _, r := range rows {
		out = append(out, work.ABBaseline{
			ID:            r.ID,
			WorkspaceID:   r.WorkspaceID,
			Title:         r.Title,
			Size:          r.Size,
			ThreadRootID:  r.ThreadRootID,
			HumanMessages: int(r.HumanMessages),
			HumanCards:    int(r.HumanCards),
			Interruptions: int(r.Interruptions),
			RunsCount:     int(r.RunsCount),
			LeadSeconds:   r.LeadSeconds,
			RepairPRs14d:  int(r.RepairPrs14d),
			CostUSD:       r.CostUsd,
			Note:          r.Note,
			CreatedBy:     r.CreatedBy,
			CreatedAt:     r.CreatedAt,
		})
	}
	return out, nil
}

// InsertTestReport implements work.Store.
func (s *Store) InsertTestReport(ctx context.Context, t work.TestReport) error {
	steps, err := json.Marshal(orEmpty(t.Steps))
	if err != nil {
		return err
	}
	return s.q(ctx).InsertWorkTestReport(ctx, sqlcgen.InsertWorkTestReportParams{ID: t.ID, WorkspaceID: t.WorkspaceID, PlanID: t.PlanID,
		WorkItemID: t.WorkItemID, TesterID: t.TesterID, Pass: t.Pass, CommitSha: t.Commit, Environment: t.Environment, Note: t.Note,
		Steps: steps, FileIds: orEmpty(t.FileIDs), CreatedAt: t.CreatedAt})
}

// ListTestReports implements work.Store.
func (s *Store) ListTestReports(ctx context.Context, ws, planID ids.ID) ([]work.TestReport, error) {
	rows, err := s.q(ctx).ListWorkTestReports(ctx, sqlcgen.ListWorkTestReportsParams{WorkspaceID: ws, PlanID: planID})
	if err != nil {
		return nil, err
	}
	out := make([]work.TestReport, 0, len(rows))
	for _, r := range rows {
		t := work.TestReport{ID: r.ID, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID, WorkItemID: r.WorkItemID, TesterID: r.TesterID,
			Pass: r.Pass, Commit: r.CommitSha, Environment: r.Environment, Note: r.Note, FileIDs: orEmpty(r.FileIds),
			CreatedAt: r.CreatedAt, Steps: []work.TestStep{}}
		if err := json.Unmarshal(r.Steps, &t.Steps); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// InsertAcceptance implements work.Store.
func (s *Store) InsertAcceptance(ctx context.Context, a work.Acceptance) error {
	points, err := json.Marshal(orEmpty(a.Points))
	if err != nil {
		return err
	}
	return s.q(ctx).InsertWorkAcceptance(ctx, sqlcgen.InsertWorkAcceptanceParams{ID: a.ID, WorkspaceID: a.WorkspaceID, PlanID: a.PlanID,
		DecidedBy: a.DecidedBy, Accept: a.Accept, Note: a.Note, Points: points, CreatedAt: a.CreatedAt})
}

// ListAcceptances implements work.Store.
func (s *Store) ListAcceptances(ctx context.Context, ws, planID ids.ID) ([]work.Acceptance, error) {
	rows, err := s.q(ctx).ListWorkAcceptances(ctx, sqlcgen.ListWorkAcceptancesParams{WorkspaceID: ws, PlanID: planID})
	if err != nil {
		return nil, err
	}
	out := make([]work.Acceptance, 0, len(rows))
	for _, r := range rows {
		a := work.Acceptance{ID: r.ID, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID, DecidedBy: r.DecidedBy, Accept: r.Accept,
			Note: r.Note, CreatedAt: r.CreatedAt, Points: []work.AcceptancePoint{}}
		if err := json.Unmarshal(r.Points, &a.Points); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}
