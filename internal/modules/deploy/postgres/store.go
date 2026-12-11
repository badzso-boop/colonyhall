// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres is the Postgres deploy.Store.
package postgres

import (
	"context"
	"time"

	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/modules/deploy/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements deploy.Store on Postgres.
type Store struct{ DB *db.Postgres }

var _ deploy.Store = (*Store)(nil)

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

func toRequest(r sqlcgen.DeployRequest) deploy.Request {
	secrets := append([]string(nil), r.SecretNames...)
	if secrets == nil {
		secrets = []string{}
	}
	return deploy.Request{
		ID:              r.ID,
		WorkspaceID:     r.WorkspaceID,
		ProjectID:       r.ProjectID,
		EnvironmentID:   r.EnvironmentID,
		EnvironmentName: r.EnvironmentName,
		Kind:            r.Kind,
		Production:      r.Production,
		HostID:          r.HostID,
		CommandPath:     r.CommandPath,
		URL:             r.Url,
		LeaseName:       r.LeaseName,
		TTLMinutes:      int(r.TtlMinutes),
		SecretNames:     secrets,
		PlanID:          r.PlanID,
		WorkItemID:      r.WorkItemID,
		GitRef:          r.GitRef,
		CommitSHA:       r.CommitSha,
		RequestedBy:     r.RequestedBy,
		State:           r.State,
		ApprovalMode:    r.ApprovalMode,
		ApprovedBy:      r.ApprovedBy,
		ApprovedAt:      r.ApprovedAt,
		DecisionReason:  r.DecisionReason,
		RunID:           r.RunID,
		LeaseID:         r.LeaseID,
		ExpiresAt:       r.ExpiresAt,
		ExitCode:        intPtr(r.ExitCode),
		ErrorMessage:    r.ErrorMessage,
		StartedAt:       r.StartedAt,
		FinishedAt:      r.FinishedAt,
		StoppedAt:       r.StoppedAt,
		TeardownPending: r.TeardownPending,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
	}
}

func toRequests(rows []sqlcgen.DeployRequest) []deploy.Request {
	out := make([]deploy.Request, len(rows))
	for i, r := range rows {
		out[i] = toRequest(r)
	}
	return out
}

// Insert stores a deploy request.
func (s *Store) Insert(ctx context.Context, r deploy.Request) error {
	secrets := r.SecretNames
	if secrets == nil {
		secrets = []string{}
	}
	err := s.q(ctx).InsertDeployRequest(ctx, sqlcgen.InsertDeployRequestParams{
		ID:              r.ID,
		WorkspaceID:     r.WorkspaceID,
		ProjectID:       r.ProjectID,
		EnvironmentID:   r.EnvironmentID,
		EnvironmentName: r.EnvironmentName,
		Kind:            r.Kind,
		Production:      r.Production,
		HostID:          r.HostID,
		CommandPath:     r.CommandPath,
		Url:             r.URL,
		LeaseName:       r.LeaseName,
		TtlMinutes:      int32(r.TTLMinutes), //nolint:gosec // bounded TTL in minutes
		SecretNames:     secrets,
		PlanID:          r.PlanID,
		WorkItemID:      r.WorkItemID,
		GitRef:          r.GitRef,
		CommitSha:       r.CommitSHA,
		RequestedBy:     r.RequestedBy,
		State:           r.State,
		ApprovalMode:    r.ApprovalMode,
		ApprovedBy:      r.ApprovedBy,
		ApprovedAt:      r.ApprovedAt,
		DecisionReason:  r.DecisionReason,
		RunID:           r.RunID,
		LeaseID:         r.LeaseID,
		ExpiresAt:       r.ExpiresAt,
		ExitCode:        int32Ptr(r.ExitCode),
		ErrorMessage:    r.ErrorMessage,
		StartedAt:       r.StartedAt,
		FinishedAt:      r.FinishedAt,
		StoppedAt:       r.StoppedAt,
		TeardownPending: r.TeardownPending,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

// Update saves mutable columns on an existing deploy request.
func (s *Store) Update(ctx context.Context, r deploy.Request) error {
	n, err := s.q(ctx).UpdateDeployRequest(ctx, sqlcgen.UpdateDeployRequestParams{
		WorkspaceID:     r.WorkspaceID,
		ID:              r.ID,
		CommitSha:       r.CommitSHA,
		State:           r.State,
		ApprovedBy:      r.ApprovedBy,
		ApprovedAt:      r.ApprovedAt,
		DecisionReason:  r.DecisionReason,
		RunID:           r.RunID,
		LeaseID:         r.LeaseID,
		ExpiresAt:       r.ExpiresAt,
		ExitCode:        int32Ptr(r.ExitCode),
		ErrorMessage:    r.ErrorMessage,
		StartedAt:       r.StartedAt,
		FinishedAt:      r.FinishedAt,
		StoppedAt:       r.StoppedAt,
		TeardownPending: r.TeardownPending,
		UpdatedAt:       r.UpdatedAt,
	})
	return db.Affected(n, err)
}

// Get fetches one deploy request.
func (s *Store) Get(ctx context.Context, workspaceID, id ids.ID) (deploy.Request, error) {
	r, err := s.q(ctx).GetDeployRequest(ctx, sqlcgen.GetDeployRequestParams{WorkspaceID: workspaceID, ID: id})
	if err != nil {
		return deploy.Request{}, db.NotFound(err)
	}
	return toRequest(r), nil
}

// GetForUpdate locks and fetches one deploy request.
func (s *Store) GetForUpdate(ctx context.Context, workspaceID, id ids.ID) (deploy.Request, error) {
	r, err := s.q(ctx).GetDeployRequestForUpdate(ctx, sqlcgen.GetDeployRequestForUpdateParams{WorkspaceID: workspaceID, ID: id})
	if err != nil {
		return deploy.Request{}, db.NotFound(err)
	}
	return toRequest(r), nil
}

// List returns matching deploy requests newest first.
func (s *Store) List(ctx context.Context, workspaceID ids.ID, f deploy.ListFilter) ([]deploy.Request, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.q(ctx).ListDeployRequests(ctx, sqlcgen.ListDeployRequestsParams{
		WorkspaceID:   workspaceID,
		ProjectID:     f.ProjectID,
		EnvironmentID: f.EnvironmentID,
		PlanID:        f.PlanID,
		State:         f.State,
		Limit:         int32(limit), //nolint:gosec // bounded page limit
	})
	if err != nil {
		return nil, err
	}
	return toRequests(rows), nil
}

// ExistsApprovedPlanEnv reports whether an approved deploy already exists for env+plan.
func (s *Store) ExistsApprovedPlanEnv(ctx context.Context, workspaceID, envID ids.ID, planID *ids.ID) (bool, error) {
	return s.q(ctx).ExistsApprovedPlanEnvDeploy(ctx, sqlcgen.ExistsApprovedPlanEnvDeployParams{
		WorkspaceID:   workspaceID,
		EnvironmentID: envID,
		PlanID:        planID,
	})
}

// ExistsActiveForEnv reports whether an environment currently has a queued or running deploy.
func (s *Store) ExistsActiveForEnv(ctx context.Context, workspaceID, envID ids.ID) (bool, error) {
	return s.q(ctx).ExistsActiveDeployForEnv(ctx, sqlcgen.ExistsActiveDeployForEnvParams{
		WorkspaceID:   workspaceID,
		EnvironmentID: envID,
	})
}

// QueuedForHost lists queued or teardown-pending deploys for hostID.
func (s *Store) QueuedForHost(ctx context.Context, workspaceID, hostID ids.ID) ([]deploy.Request, error) {
	rows, err := s.q(ctx).QueuedDeploysForHost(ctx, sqlcgen.QueuedDeploysForHostParams{
		WorkspaceID: workspaceID,
		HostID:      &hostID,
	})
	if err != nil {
		return nil, err
	}
	return toRequests(rows), nil
}

// DueExpire returns active deploys whose TTL expired at or before now.
func (s *Store) DueExpire(ctx context.Context, now time.Time) ([]deploy.Request, error) {
	rows, err := s.q(ctx).DueExpireDeploys(ctx, &now)
	if err != nil {
		return nil, err
	}
	return toRequests(rows), nil
}

// ListAwaitingApproval lists pending human approvals newest first.
func (s *Store) ListAwaitingApproval(ctx context.Context, workspaceID ids.ID) ([]deploy.Request, error) {
	rows, err := s.q(ctx).ListAwaitingApprovalDeploys(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return toRequests(rows), nil
}

// InsertLog appends one run log line.
func (s *Store) InsertLog(ctx context.Context, e deploy.LogEntry) error {
	err := s.q(ctx).InsertDeployRunLog(ctx, sqlcgen.InsertDeployRunLogParams{
		ID:          e.ID,
		WorkspaceID: e.WorkspaceID,
		DeployID:    e.DeployID,
		Seq:         int32(e.Seq), //nolint:gosec // sequential counter
		Stream:      e.Stream,
		Line:        e.Line,
		CreatedAt:   e.CreatedAt,
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

// NextLogSeq returns the next log sequence number for deployID.
func (s *Store) NextLogSeq(ctx context.Context, workspaceID, deployID ids.ID) (int, error) {
	n, err := s.q(ctx).NextDeployLogSeq(ctx, sqlcgen.NextDeployLogSeqParams{
		WorkspaceID: workspaceID,
		DeployID:    deployID,
	})
	return int(n), err
}

// ListLogs lists all append-only log lines for deployID in order.
func (s *Store) ListLogs(ctx context.Context, workspaceID, deployID ids.ID) ([]deploy.LogEntry, error) {
	rows, err := s.q(ctx).ListDeployRunLogs(ctx, sqlcgen.ListDeployRunLogsParams{
		WorkspaceID: workspaceID,
		DeployID:    deployID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]deploy.LogEntry, len(rows))
	for i, r := range rows {
		out[i] = deploy.LogEntry{
			ID:          r.ID,
			WorkspaceID: r.WorkspaceID,
			DeployID:    r.DeployID,
			Seq:         int(r.Seq),
			Stream:      r.Stream,
			Line:        r.Line,
			CreatedAt:   r.CreatedAt,
		}
	}
	return out, nil
}
