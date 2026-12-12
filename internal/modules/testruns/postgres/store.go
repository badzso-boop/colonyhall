// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres is the Postgres testruns.Store.
package postgres

import (
	"context"
	"encoding/json"

	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/modules/testruns/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements testruns.Store on Postgres.
type Store struct{ DB *db.Postgres }

var _ testruns.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

func int32Ptr(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(*p) //nolint:gosec // exit codes fit in int32
	return &v
}

func intPtr(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

func idOrNil(p *ids.ID) ids.ID {
	if p == nil {
		return ids.Nil
	}
	return *p
}

func toRun(r sqlcgen.TestRun) testruns.Run {
	return testruns.Run{
		ID: r.ID, WorkspaceID: r.WorkspaceID,
		ProjectID: idOrNil(r.ProjectID), PlanID: idOrNil(r.PlanID), WorkItemID: idOrNil(r.WorkItemID),
		Source: testruns.Source(r.Source), HostID: idOrNil(r.HostID),
		RequestedBy: r.RequestedBy, RunnerID: idOrNil(r.RunnerID),
		Ref: r.Ref, Commit: r.CommitSha, Level: testruns.Level(r.Level), Command: r.Command, Format: r.Format,
		Status: testruns.Status(r.Status), ExitCode: intPtr(r.ExitCode), URL: r.Url,
		Counts: testruns.Counts{Total: int(r.Total), Passed: int(r.Passed), Failed: int(r.Failed),
			Skipped: int(r.Skipped), Flaky: int(r.Flaky)},
		DurationMS: r.DurationMs, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
}

func toRuns(rows []sqlcgen.TestRun) []testruns.Run {
	out := make([]testruns.Run, len(rows))
	for i, r := range rows {
		out[i] = toRun(r)
	}
	return out
}

// InsertRun implements testruns.Store.
func (s *Store) InsertRun(ctx context.Context, r testruns.Run) error {
	err := s.q(ctx).InsertTestRun(ctx, sqlcgen.InsertTestRunParams{
		ID: r.ID, WorkspaceID: r.WorkspaceID,
		ProjectID: ids.NilAsNull(r.ProjectID), PlanID: ids.NilAsNull(r.PlanID), WorkItemID: ids.NilAsNull(r.WorkItemID),
		Source: string(r.Source), HostID: ids.NilAsNull(r.HostID),
		RequestedBy: r.RequestedBy, RunnerID: ids.NilAsNull(r.RunnerID),
		Ref: r.Ref, CommitSha: r.Commit, Level: string(r.Level), Command: r.Command, Format: r.Format,
		Status: string(r.Status), ExitCode: int32Ptr(r.ExitCode), Url: r.URL,
		Total: int32(r.Counts.Total), Passed: int32(r.Counts.Passed), Failed: int32(r.Counts.Failed), //nolint:gosec // bounded counts
		Skipped: int32(r.Counts.Skipped), Flaky: int32(r.Counts.Flaky), //nolint:gosec // bounded counts
		DurationMs: r.DurationMS, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

// UpdateRun implements testruns.Store.
func (s *Store) UpdateRun(ctx context.Context, r testruns.Run) error {
	return db.Affected(s.q(ctx).UpdateTestRun(ctx, sqlcgen.UpdateTestRunParams{
		WorkspaceID: r.WorkspaceID, ID: r.ID,
		Status: string(r.Status), ExitCode: int32Ptr(r.ExitCode), RunnerID: ids.NilAsNull(r.RunnerID),
		Total: int32(r.Counts.Total), Passed: int32(r.Counts.Passed), Failed: int32(r.Counts.Failed), //nolint:gosec // bounded counts
		Skipped: int32(r.Counts.Skipped), Flaky: int32(r.Counts.Flaky), //nolint:gosec // bounded counts
		DurationMs: r.DurationMS, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}))
}

// GetRun implements testruns.Store.
func (s *Store) GetRun(ctx context.Context, workspaceID, id ids.ID) (testruns.Run, error) {
	r, err := s.q(ctx).GetTestRun(ctx, sqlcgen.GetTestRunParams{WorkspaceID: workspaceID, ID: id})
	if err != nil {
		return testruns.Run{}, db.NotFound(err)
	}
	return toRun(r), nil
}

// GetRunForUpdate implements testruns.Store.
func (s *Store) GetRunForUpdate(ctx context.Context, workspaceID, id ids.ID) (testruns.Run, error) {
	r, err := s.q(ctx).GetTestRunForUpdate(ctx, sqlcgen.GetTestRunForUpdateParams{WorkspaceID: workspaceID, ID: id})
	if err != nil {
		return testruns.Run{}, db.NotFound(err)
	}
	return toRun(r), nil
}

// ListRuns implements testruns.Store.
func (s *Store) ListRuns(ctx context.Context, workspaceID ids.ID, f testruns.ListFilter) ([]testruns.Run, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = testruns.MaxListLimit
	}
	rows, err := s.q(ctx).ListTestRuns(ctx, sqlcgen.ListTestRunsParams{
		WorkspaceID: workspaceID,
		ProjectID:   ids.NilAsNull(f.ProjectID), PlanID: ids.NilAsNull(f.PlanID),
		WorkItemID: ids.NilAsNull(f.WorkItemID), HostID: ids.NilAsNull(f.HostID),
		CommitSha: f.Commit, Status: string(f.Status), Limit: int32(limit), //nolint:gosec // bounded limit
	})
	if err != nil {
		return nil, err
	}
	return toRuns(rows), nil
}

// QueuedForHost implements testruns.Store.
func (s *Store) QueuedForHost(ctx context.Context, workspaceID, hostID ids.ID) ([]testruns.Run, error) {
	rows, err := s.q(ctx).QueuedTestRunsForHost(ctx, sqlcgen.QueuedTestRunsForHostParams{WorkspaceID: workspaceID, HostID: &hostID})
	if err != nil {
		return nil, err
	}
	return toRuns(rows), nil
}

// InsertCases implements testruns.Store.
func (s *Store) InsertCases(ctx context.Context, cases []testruns.CaseResult) error {
	q := s.q(ctx)
	for _, c := range cases {
		att := c.Attachments
		if att == nil {
			att = []testruns.Attachment{}
		}
		raw, err := json.Marshal(att)
		if err != nil {
			return err
		}
		err = q.InsertTestCaseResult(ctx, sqlcgen.InsertTestCaseResultParams{
			ID: c.ID, WorkspaceID: c.WorkspaceID, RunID: c.RunID, Seq: int32(c.Seq), //nolint:gosec // bounded seq
			File: c.File, Name: c.Name, Status: string(c.Status), DurationMs: c.DurationMS,
			Message: c.Message, Location: c.Location, Retried: c.Retried, Attachments: raw, CreatedAt: c.CreatedAt,
		})
		if db.IsUniqueViolation(err) {
			return db.ErrConflict
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ListCases implements testruns.Store.
func (s *Store) ListCases(ctx context.Context, workspaceID, runID ids.ID) ([]testruns.CaseResult, error) {
	rows, err := s.q(ctx).ListTestCaseResults(ctx, sqlcgen.ListTestCaseResultsParams{WorkspaceID: workspaceID, RunID: runID})
	if err != nil {
		return nil, err
	}
	out := make([]testruns.CaseResult, len(rows))
	for i, r := range rows {
		var att []testruns.Attachment
		if err := json.Unmarshal(r.Attachments, &att); err != nil {
			return nil, err
		}
		if len(att) == 0 {
			att = nil
		}
		out[i] = testruns.CaseResult{
			ID: r.ID, WorkspaceID: r.WorkspaceID, RunID: r.RunID, Seq: int(r.Seq),
			File: r.File, Name: r.Name, Status: testruns.CaseStatus(r.Status), DurationMS: r.DurationMs,
			Message: r.Message, Location: r.Location, Retried: r.Retried, Attachments: att, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

// CountCases implements testruns.Store.
func (s *Store) CountCases(ctx context.Context, workspaceID, runID ids.ID) (testruns.Counts, error) {
	r, err := s.q(ctx).CountTestCaseResults(ctx, sqlcgen.CountTestCaseResultsParams{WorkspaceID: workspaceID, RunID: runID})
	if err != nil {
		return testruns.Counts{}, err
	}
	return testruns.Counts{Total: int(r.Total), Passed: int(r.Passed), Failed: int(r.Failed), Skipped: int(r.Skipped)}, nil
}

// FlakyCases implements testruns.Store.
func (s *Store) FlakyCases(ctx context.Context, workspaceID, projectID ids.ID, level testruns.Level, commit string) ([]testruns.CaseKey, error) {
	rows, err := s.q(ctx).FlakyTestCases(ctx, sqlcgen.FlakyTestCasesParams{
		WorkspaceID: workspaceID, ProjectID: ids.NilAsNull(projectID), Level: string(level), CommitSha: commit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]testruns.CaseKey, len(rows))
	for i, r := range rows {
		out[i] = testruns.CaseKey{File: r.File, Name: r.Name}
	}
	return out, nil
}

// InsertAttachment implements testruns.Store.
func (s *Store) InsertAttachment(ctx context.Context, a testruns.RunAttachment) error {
	err := s.q(ctx).InsertTestRunAttachment(ctx, sqlcgen.InsertTestRunAttachmentParams{
		WorkspaceID: a.WorkspaceID, RunID: a.RunID, FileID: a.FileID, CreatedAt: a.CreatedAt,
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

// AttachmentFileIDs implements testruns.Store.
func (s *Store) AttachmentFileIDs(ctx context.Context, workspaceID, runID ids.ID) ([]ids.ID, error) {
	return s.q(ctx).TestRunAttachmentFileIDs(ctx, sqlcgen.TestRunAttachmentFileIDsParams{WorkspaceID: workspaceID, RunID: runID})
}
