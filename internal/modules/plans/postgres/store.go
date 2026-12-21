// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres is the Postgres plans.Store (tables focus_plan*; the
// name plan belongs to the hosting plans).
package postgres

import (
	"context"
	"encoding/json"

	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/plans/postgres/sqlcgen"
	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// Store implements plans.Store on Postgres.
type Store struct{ DB *db.Postgres }

var _ plans.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

func toPlan(r sqlcgen.FocusPlan) plans.Plan {
	p := plans.Plan{ID: r.ID, WorkspaceID: r.WorkspaceID, Number: int(r.Number), Title: r.Title, Slug: r.Slug, State: r.State,
		ProjectID: r.ProjectID, ArchitectID: r.ArchitectID, ChannelID: r.ChannelID, ThreadRootID: r.ThreadRootID,
		FilePath: r.FilePath, PlanBranch: r.PlanBranch, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		ReadyProposedAt: r.ReadyProposedAt, ReadyAt: r.ReadyAt, ReadyBy: r.ReadyBy}
	if r.PausedFrom != nil {
		p.PausedFrom = *r.PausedFrom
	}
	return p
}

func toRevision(r sqlcgen.FocusPlanRevision) (plans.Revision, error) {
	out := plans.Revision{ID: r.ID, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID, Revision: int(r.Revision), CommitSHA: r.CommitSha,
		Content: r.Content, Valid: r.Valid, SubmittedBy: r.SubmittedBy, CreatedAt: r.CreatedAt, Problems: []planfile.Problem{}}
	return out, json.Unmarshal(r.Problems, &out.Problems)
}

func toRequest(r sqlcgen.FocusPlanDeleteRequest) plans.DeleteRequest {
	out := plans.DeleteRequest{ID: r.ID, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID, BlockIDs: r.BlockIds, Reason: r.Reason,
		RequestMessageID: r.RequestMessageID, RequestedBy: r.RequestedBy, State: r.State, DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, CreatedAt: r.CreatedAt}
	if out.BlockIDs == nil {
		out.BlockIDs = []string{}
	}
	return out
}

func notFound[T any](v T, err error) (T, error) {
	return v, db.NotFound(err)
}

// NextNumber implements plans.Store.
func (s *Store) NextNumber(ctx context.Context, ws ids.ID) (int, error) {
	n, err := s.q(ctx).NextPlanNumber(ctx, ws)
	return int(n), err
}

// Insert implements plans.Store.
func (s *Store) Insert(ctx context.Context, p plans.Plan) error {
	return db.Conflict(s.q(ctx).InsertPlan(ctx, sqlcgen.InsertPlanParams{ID: p.ID, WorkspaceID: p.WorkspaceID, Number: int32(p.Number),
		Title: p.Title, Slug: p.Slug, State: p.State, PausedFrom: textutil.EmptyAsNull(p.PausedFrom), ProjectID: p.ProjectID, ArchitectID: p.ArchitectID,
		ChannelID: p.ChannelID, ThreadRootID: p.ThreadRootID, FilePath: p.FilePath, PlanBranch: p.PlanBranch, CreatedBy: p.CreatedBy,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, ReadyProposedAt: p.ReadyProposedAt, ReadyAt: p.ReadyAt, ReadyBy: p.ReadyBy}))
}

// UpdateState implements plans.Store.
func (s *Store) UpdateState(ctx context.Context, p plans.Plan) error {
	n, err := s.q(ctx).UpdatePlanState(ctx, sqlcgen.UpdatePlanStateParams{State: p.State, PausedFrom: textutil.EmptyAsNull(p.PausedFrom),
		PlanBranch: p.PlanBranch, ReadyProposedAt: p.ReadyProposedAt, ReadyAt: p.ReadyAt, ReadyBy: p.ReadyBy,
		UpdatedAt: p.UpdatedAt, WorkspaceID: p.WorkspaceID, ID: p.ID})
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}

// SetProject implements plans.Store.
func (s *Store) SetProject(ctx context.Context, p plans.Plan) error {
	n, err := s.q(ctx).UpdatePlanProject(ctx, sqlcgen.UpdatePlanProjectParams{ProjectID: p.ProjectID, UpdatedAt: p.UpdatedAt,
		WorkspaceID: p.WorkspaceID, ID: p.ID})
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}

// Get implements plans.Store.
func (s *Store) Get(ctx context.Context, ws, id ids.ID) (plans.Plan, error) {
	r, err := s.q(ctx).GetPlan(ctx, sqlcgen.GetPlanParams{WorkspaceID: ws, ID: id})
	return notFound(toPlan(r), err)
}

// GetByNumber implements plans.Store.
func (s *Store) GetByNumber(ctx context.Context, ws ids.ID, number int) (plans.Plan, error) {
	r, err := s.q(ctx).GetPlanByNumber(ctx, sqlcgen.GetPlanByNumberParams{WorkspaceID: ws, Number: int32(number)})
	return notFound(toPlan(r), err)
}

// ThreadTaken implements plans.Store.
func (s *Store) ThreadTaken(ctx context.Context, ws, threadRootID ids.ID) (bool, error) {
	return s.q(ctx).PlanThreadTaken(ctx, sqlcgen.PlanThreadTakenParams{WorkspaceID: ws, ThreadRootID: threadRootID})
}

// List implements plans.Store.
func (s *Store) List(ctx context.Context, ws ids.ID, state string, limit int) ([]plans.Plan, error) {
	rows, err := s.q(ctx).ListPlans(ctx, sqlcgen.ListPlansParams{WorkspaceID: ws, State: state, Lim: int32(limit)})
	out := make([]plans.Plan, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPlan(r))
	}
	return out, err
}

// InsertRevision implements plans.Store.
func (s *Store) InsertRevision(ctx context.Context, r plans.Revision) error {
	probs, err := json.Marshal(r.Problems)
	if err != nil {
		return err
	}
	return db.Conflict(s.q(ctx).InsertPlanRevision(ctx, sqlcgen.InsertPlanRevisionParams{ID: r.ID, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID,
		Revision: int32(r.Revision), CommitSha: r.CommitSHA, Content: r.Content, Valid: r.Valid, Problems: probs,
		SubmittedBy: r.SubmittedBy, CreatedAt: r.CreatedAt}))
}

// LatestRevision implements plans.Store.
func (s *Store) LatestRevision(ctx context.Context, ws, planID ids.ID) (plans.Revision, error) {
	r, err := s.q(ctx).LatestPlanRevision(ctx, sqlcgen.LatestPlanRevisionParams{WorkspaceID: ws, PlanID: planID})
	if err != nil {
		return notFound(plans.Revision{}, err)
	}
	return toRevision(r)
}

// LatestValidRevision implements plans.Store.
func (s *Store) LatestValidRevision(ctx context.Context, ws, planID ids.ID) (plans.Revision, error) {
	r, err := s.q(ctx).LatestValidPlanRevision(ctx, sqlcgen.LatestValidPlanRevisionParams{WorkspaceID: ws, PlanID: planID})
	if err != nil {
		return notFound(plans.Revision{}, err)
	}
	return toRevision(r)
}

// GetRevision implements plans.Store.
func (s *Store) GetRevision(ctx context.Context, ws, planID ids.ID, revision int) (plans.Revision, error) {
	r, err := s.q(ctx).GetPlanRevision(ctx, sqlcgen.GetPlanRevisionParams{WorkspaceID: ws, PlanID: planID, Revision: int32(revision)})
	if err != nil {
		return notFound(plans.Revision{}, err)
	}
	return toRevision(r)
}

// ListRevisions implements plans.Store.
func (s *Store) ListRevisions(ctx context.Context, ws, planID ids.ID, limit int) ([]plans.Revision, error) {
	rows, err := s.q(ctx).ListPlanRevisions(ctx, sqlcgen.ListPlanRevisionsParams{WorkspaceID: ws, PlanID: planID, Lim: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]plans.Revision, 0, len(rows))
	for _, r := range rows {
		rev, err := toRevision(sqlcgen.FocusPlanRevision{ID: r.ID, WorkspaceID: r.WorkspaceID, PlanID: r.PlanID, Revision: r.Revision,
			CommitSha: r.CommitSha, Valid: r.Valid, Problems: r.Problems, SubmittedBy: r.SubmittedBy, CreatedAt: r.CreatedAt})
		if err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	return out, nil
}

// InsertDeleteRequest implements plans.Store.
func (s *Store) InsertDeleteRequest(ctx context.Context, r plans.DeleteRequest) error {
	return db.Conflict(s.q(ctx).InsertPlanDeleteRequest(ctx, sqlcgen.InsertPlanDeleteRequestParams{ID: r.ID, WorkspaceID: r.WorkspaceID,
		PlanID: r.PlanID, BlockIds: r.BlockIDs, Reason: r.Reason, RequestMessageID: r.RequestMessageID, RequestedBy: r.RequestedBy,
		State: r.State, CreatedAt: r.CreatedAt}))
}

// DecideDeleteRequest implements plans.Store.
func (s *Store) DecideDeleteRequest(ctx context.Context, r plans.DeleteRequest) error {
	q := s.q(ctx)
	n, err := q.DecidePlanDeleteRequest(ctx, sqlcgen.DecidePlanDeleteRequestParams{State: r.State, DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, WorkspaceID: r.WorkspaceID, ID: r.ID})
	if err != nil || n > 0 {
		return err
	}
	if _, err := s.GetDeleteRequest(ctx, r.WorkspaceID, r.ID); err != nil {
		return err
	}
	return db.ErrConflict
}

// GetDeleteRequest implements plans.Store.
func (s *Store) GetDeleteRequest(ctx context.Context, ws, id ids.ID) (plans.DeleteRequest, error) {
	r, err := s.q(ctx).GetPlanDeleteRequest(ctx, sqlcgen.GetPlanDeleteRequestParams{WorkspaceID: ws, ID: id})
	return notFound(toRequest(r), err)
}

// ListPendingDeleteRequests implements plans.Store.
func (s *Store) ListPendingDeleteRequests(ctx context.Context, ws ids.ID) ([]plans.DeleteRequest, error) {
	rows, err := s.q(ctx).ListPendingPlanDeleteRequests(ctx, ws)
	out := make([]plans.DeleteRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRequest(r))
	}
	return out, err
}

// ListDeleteRequests implements plans.Store.
func (s *Store) ListDeleteRequests(ctx context.Context, ws, planID ids.ID) ([]plans.DeleteRequest, error) {
	rows, err := s.q(ctx).ListPlanDeleteRequests(ctx, sqlcgen.ListPlanDeleteRequestsParams{WorkspaceID: ws, PlanID: planID})
	out := make([]plans.DeleteRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRequest(r))
	}
	return out, err
}
