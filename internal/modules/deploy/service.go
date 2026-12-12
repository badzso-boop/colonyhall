// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package deploy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

const (
	defaultListLimit = 100
	maxListLimit     = 500
	defaultLeaseTTL  = 60
	maxLeaseTTL      = 240
)

// Service orchestrates deployment requests, approvals, leases, TTL expiry,
// and host guard execution.
type Service struct {
	Store    Store
	Projects ProjectLookup
	Leases   LeaseManager
	Hosts    HostLookup
	Waker    HostWaker
	Plans    PlanLookup
	Events   eventlog.Store
	Bus      bus.Bus
	Tx       db.TxRunner
	IDs      ids.Generator
	Clock    clock.Clock
}

func active(by identity.Actor) error {
	if by.Halted || by.ArchivedAt != nil || by.State == identity.StatePaused || by.State == identity.StateStopped {
		return identity.ErrHalted
	}
	return nil
}

func human(by identity.Actor) error {
	if err := active(by); err != nil {
		return err
	}
	if by.Kind != identity.KindHuman {
		return ErrForbidden
	}
	return nil
}

func canAgentDeploy(by identity.Actor) bool {
	if by.Kind != identity.KindAgent {
		return false
	}
	return by.AgentRole == "" || by.AgentRole == "general" || by.AgentRole == "tester"
}

func (s *Service) clockNow() time.Time {
	if s.Clock != nil {
		return s.Clock.Now()
	}
	return time.Now().UTC()
}

func (s *Service) newID() ids.ID {
	if s.IDs != nil {
		return s.IDs.New()
	}
	return ids.V7{}.New()
}

func (s *Service) inTx(ctx context.Context, fn func(context.Context) (*eventlog.Event, error)) error {
	var ev *eventlog.Event
	run := func(txCtx context.Context) error {
		var err error
		ev, err = fn(txCtx)
		if err != nil {
			return err
		}
		if ev != nil && s.Events != nil {
			return s.Events.Append(txCtx, ev)
		}
		return nil
	}
	var err error
	if s.Tx != nil {
		err = s.Tx.InTx(ctx, run)
	} else {
		err = run(ctx)
	}
	if err != nil {
		return err
	}
	if ev != nil && ev.Seq > 0 && s.Bus != nil {
		s.Bus.Notify(ev.Seq)
	}
	return nil
}

func (s *Service) deployEvent(wsID, actorID ids.ID, eventType string, r Request, now time.Time) (*eventlog.Event, error) {
	ev, err := eventlog.NewEvent(s.newID(), wsID, eventType, actorID, ids.Nil, "deploy_request", r.ID, ChangedPayload{
		DeployID:        r.ID.String(),
		ProjectID:       r.ProjectID.String(),
		EnvironmentID:   r.EnvironmentID.String(),
		EnvironmentName: r.EnvironmentName,
		Kind:            r.Kind,
		Production:      r.Production,
		GitRef:          r.GitRef,
		State:           r.State,
		Reason:          r.DecisionReason,
		ExitCode:        r.ExitCode,
		At:              now,
	}, now)
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

// Request creates a deployment request from either a human (REST) or a tester/general agent (REST/MCP).
func (s *Service) Request(ctx context.Context, by identity.Actor, in RequestInput) (Request, error) {
	if err := active(by); err != nil {
		return Request{}, err
	}
	if by.Kind == identity.KindAgent && !canAgentDeploy(by) {
		return Request{}, ErrForbidden
	}
	if s.Projects == nil {
		return Request{}, ErrProjectNotFound
	}
	env, err := s.Projects.ResolveEnv(ctx, by, in.ProjectID, in.EnvironmentID, in.EnvironmentName)
	if err != nil {
		return Request{}, err
	}

	// Production and human_only environments are strictly human-only (§10.3, §17.10).
	if by.Kind != identity.KindHuman && (env.Production || env.Approval == ApprovalHumanOnly) {
		return Request{}, ErrProductionHumanOnly
	}
	if env.HostID == nil || *env.HostID == ids.Nil {
		return Request{}, ErrHostRequired
	}
	if s.Hosts != nil {
		ws, err := s.Hosts.HostWorkspace(ctx, *env.HostID)
		if err != nil || ws != by.WorkspaceID {
			return Request{}, ErrHostRequired
		}
	}

	ref := strings.TrimSpace(in.GitRef)
	if ref == "" {
		ref = env.DefaultBranch
	}
	if ref == "" {
		ref = "main"
	}
	cleanGitRef, ok := cleanRef(ref)
	if !ok {
		return Request{}, ErrInvalidRef
	}
	commitSHA := textutil.Fit(strings.TrimSpace(in.CommitSHA), 64)
	if strings.HasPrefix(commitSHA, "-") {
		return Request{}, ErrInvalidInput
	}

	now := s.clockNow()
	needApproval, err := s.needsApproval(ctx, by, env, in.PlanID)
	if err != nil {
		return Request{}, err
	}

	req := Request{
		ID:              s.newID(),
		WorkspaceID:     by.WorkspaceID,
		ProjectID:       env.ProjectID,
		ProjectName:     env.ProjectName,
		EnvironmentID:   env.EnvironmentID,
		EnvironmentName: env.Name,
		Kind:            env.Kind,
		Production:      env.Production,
		HostID:          env.HostID,
		CommandPath:     env.CommandPath,
		URL:             env.URL,
		LeaseName:       env.Lease,
		TTLMinutes:      env.TTLMinutes,
		SecretNames:     append([]string(nil), env.SecretNames...),
		PlanID:          in.PlanID,
		WorkItemID:      in.WorkItemID,
		GitRef:          cleanGitRef,
		CommitSHA:       commitSHA,
		RequestedBy:     by.ID,
		ApprovalMode:    env.Approval,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if req.SecretNames == nil {
		req.SecretNames = []string{}
	}

	if needApproval {
		req.State = StateAwaitingApproval
	} else {
		if by.Kind == identity.KindHuman {
			id := by.ID
			req.ApprovedBy = &id
			req.ApprovedAt = &now
		}
		if err := s.acquireQueueLock(ctx, by, &req); err != nil {
			return Request{}, err
		}
		req.State = StateQueued
	}

	if err := s.inTx(ctx, func(txCtx context.Context) (*eventlog.Event, error) {
		if err := s.Store.Insert(txCtx, req); err != nil {
			return nil, err
		}
		return s.deployEvent(by.WorkspaceID, by.ID, EventRequested, req, now)
	}); err != nil {
		if req.LeaseName != "" {
			s.releaseLeaseBestEffort(ctx, by, req)
		}
		return Request{}, err
	}

	if req.State == StateQueued && s.Waker != nil && req.HostID != nil {
		s.Waker.WakeDeploy(*req.HostID, req.ID)
	}
	return req, nil
}

func (s *Service) needsApproval(ctx context.Context, by identity.Actor, env ProjectEnv, planID *ids.ID) (bool, error) {
	if by.Kind == identity.KindHuman {
		// Human requester directly approves & queues.
		return false, nil
	}
	switch env.Approval {
	case ApprovalNone:
		return false, nil
	case ApprovalFirst:
		approved, err := s.Store.ExistsApprovedPlanEnv(ctx, by.WorkspaceID, env.EnvironmentID, planID)
		if err != nil {
			return false, err
		}
		return !approved, nil
	case ApprovalAlways, "":
		return true, nil
	default:
		return true, nil
	}
}

func (s *Service) acquireQueueLock(ctx context.Context, holder identity.Actor, r *Request) error {
	activeConflict, err := s.Store.ExistsActiveForEnv(ctx, holder.WorkspaceID, r.EnvironmentID)
	if err != nil {
		return err
	}
	if activeConflict {
		return fmt.Errorf("%w: environment %s already has a queued or running deploy", ErrLeaseTaken, r.EnvironmentName)
	}
	if r.LeaseName == "" || s.Leases == nil {
		return nil
	}
	ttl := r.TTLMinutes
	if ttl <= 0 {
		ttl = defaultLeaseTTL
	}
	if ttl > maxLeaseTTL {
		ttl = maxLeaseTTL
	}
	res, err := s.Leases.Acquire(ctx, holder, r.LeaseName, ttl, "deploy "+r.EnvironmentName)
	if err != nil {
		return err
	}
	if res.Taken {
		return fmt.Errorf("%w: %s", ErrLeaseTaken, res.Message)
	}
	id := res.LeaseID
	r.LeaseID = &id
	return nil
}

func (s *Service) releaseLeaseBestEffort(ctx context.Context, by identity.Actor, r Request) {
	if s.Leases == nil || (r.LeaseID == nil && r.LeaseName == "") {
		return
	}
	_ = s.Leases.Release(ctx, by, r.RequestedBy, r.LeaseID, r.LeaseName)
}

// Get returns a deploy request inside the caller's workspace.
func (s *Service) Get(ctx context.Context, by identity.Actor, id ids.ID) (Request, error) {
	r, err := s.Store.Get(ctx, by.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		return Request{}, ErrNotFound
	}
	return r, err
}

// List returns matching deploy requests newest first.
func (s *Service) List(ctx context.Context, by identity.Actor, f ListFilter) ([]Request, error) {
	if f.State != "" && !validState(f.State) {
		return nil, ErrInvalidInput
	}
	if f.Limit <= 0 || f.Limit > maxListLimit {
		f.Limit = defaultListLimit
	}
	return s.Store.List(ctx, by.WorkspaceID, f)
}

// ListAwaitingApproval returns pending human-approval deploys in the workspace.
func (s *Service) ListAwaitingApproval(ctx context.Context, by identity.Actor) ([]Request, error) {
	if by.WorkspaceID == ids.Nil {
		return nil, nil
	}
	return s.Store.ListAwaitingApproval(ctx, by.WorkspaceID)
}

// Logs returns the append-only log lines for a deploy request.
func (s *Service) Logs(ctx context.Context, by identity.Actor, deployID ids.ID) ([]LogEntry, error) {
	if _, err := s.Get(ctx, by, deployID); err != nil {
		return nil, err
	}
	return s.Store.ListLogs(ctx, by.WorkspaceID, deployID)
}

// Approve lets a human approve an awaiting_approval deploy request, acquire its lease, and queue it.
func (s *Service) Approve(ctx context.Context, by identity.Actor, id ids.ID, reason string) (Request, error) {
	if err := human(by); err != nil {
		return Request{}, err
	}
	var updated Request
	now := s.clockNow()
	// Check current state and acquire any mandatory lease before transaction update.
	cur, err := s.Store.Get(ctx, by.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		return Request{}, ErrNotFound
	}
	if err != nil {
		return Request{}, err
	}
	if cur.State != StateAwaitingApproval {
		return Request{}, ErrNotAwaitingApproval
	}
	if err := s.acquireQueueLock(ctx, by, &cur); err != nil {
		return Request{}, err
	}

	if err := s.inTx(ctx, func(txCtx context.Context) (*eventlog.Event, error) {
		locked, err := s.Store.GetForUpdate(txCtx, by.WorkspaceID, id)
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if locked.State != StateAwaitingApproval {
			return nil, ErrNotAwaitingApproval
		}
		approver := by.ID
		locked.State = StateQueued
		locked.ApprovedBy = &approver
		locked.ApprovedAt = &now
		locked.DecisionReason = textutil.Fit(strings.TrimSpace(reason), 500)
		locked.LeaseID = cur.LeaseID
		locked.UpdatedAt = now
		if err := s.Store.Update(txCtx, locked); err != nil {
			return nil, err
		}
		updated = locked
		return s.deployEvent(by.WorkspaceID, by.ID, EventApproved, locked, now)
	}); err != nil {
		if cur.LeaseName != "" {
			s.releaseLeaseBestEffort(ctx, by, cur)
		}
		return Request{}, err
	}
	if s.Waker != nil && updated.HostID != nil {
		s.Waker.WakeDeploy(*updated.HostID, updated.ID)
	}
	return updated, nil
}

// Reject lets a human reject an awaiting_approval deploy request.
func (s *Service) Reject(ctx context.Context, by identity.Actor, id ids.ID, reason string) (Request, error) {
	if err := human(by); err != nil {
		return Request{}, err
	}
	var updated Request
	now := s.clockNow()
	if err := s.inTx(ctx, func(txCtx context.Context) (*eventlog.Event, error) {
		locked, err := s.Store.GetForUpdate(txCtx, by.WorkspaceID, id)
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if locked.State != StateAwaitingApproval {
			return nil, ErrNotAwaitingApproval
		}
		approver := by.ID
		locked.State = StateRejected
		locked.ApprovedBy = &approver
		locked.DecisionReason = textutil.Fit(strings.TrimSpace(reason), 500)
		locked.UpdatedAt = now
		if err := s.Store.Update(txCtx, locked); err != nil {
			return nil, err
		}
		updated = locked
		return s.deployEvent(by.WorkspaceID, by.ID, EventRejected, locked, now)
	}); err != nil {
		return Request{}, err
	}
	return updated, nil
}

// Stop cancels a queued/awaiting deploy or stops a running/TTL-active deploy, triggering host teardown if needed.
func (s *Service) Stop(ctx context.Context, by identity.Actor, id ids.ID, reason string) (Request, error) {
	if err := active(by); err != nil {
		return Request{}, err
	}
	if by.Kind == identity.KindAgent && !canAgentDeploy(by) {
		return Request{}, ErrForbidden
	}
	var updated Request
	now := s.clockNow()
	if err := s.inTx(ctx, func(txCtx context.Context) (*eventlog.Event, error) {
		locked, err := s.Store.GetForUpdate(txCtx, by.WorkspaceID, id)
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if by.Kind != identity.KindHuman && (locked.Production || locked.RequestedBy != by.ID) {
			return nil, ErrForbidden
		}
		switch locked.State {
		case StateAwaitingApproval, StateQueued:
			locked.State = StateCancelled
			locked.StoppedAt = &now
		case StateRunning, StateSucceeded:
			locked.State = StateStopped
			locked.StoppedAt = &now
			if locked.Kind == KindPreview || locked.Kind == KindComposeRemote {
				locked.TeardownPending = true
			}
		default:
			return nil, ErrInvalidState
		}
		if strings.TrimSpace(reason) != "" {
			locked.DecisionReason = textutil.Fit(strings.TrimSpace(reason), 500)
		}
		locked.UpdatedAt = now
		if err := s.Store.Update(txCtx, locked); err != nil {
			return nil, err
		}
		updated = locked
		return s.deployEvent(by.WorkspaceID, by.ID, EventStopped, locked, now)
	}); err != nil {
		return Request{}, err
	}
	s.releaseLeaseBestEffort(ctx, by, updated)
	if updated.TeardownPending && s.Waker != nil && updated.HostID != nil {
		s.Waker.WakeDeploy(*updated.HostID, updated.ID)
	}
	return updated, nil
}

// HostQueued lists deploys assigned to h that are queued or need teardown.
func (s *Service) HostQueued(ctx context.Context, h HostRef) ([]Request, error) {
	return s.Store.QueuedForHost(ctx, h.WorkspaceID, h.ID)
}

// HostClaim marks a queued deploy on host h as running.
func (s *Service) HostClaim(ctx context.Context, h HostRef, id ids.ID) (Request, error) {
	var updated Request
	now := s.clockNow()
	if err := s.inTx(ctx, func(txCtx context.Context) (*eventlog.Event, error) {
		locked, err := s.Store.GetForUpdate(txCtx, h.WorkspaceID, id)
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if locked.HostID == nil || *locked.HostID != h.ID {
			return nil, ErrNotFound
		}
		if locked.State != StateQueued {
			return nil, ErrInvalidState
		}
		locked.State = StateRunning
		locked.StartedAt = &now
		if locked.TTLMinutes > 0 {
			exp := now.Add(time.Duration(locked.TTLMinutes) * time.Minute)
			locked.ExpiresAt = &exp
		}
		locked.UpdatedAt = now
		if err := s.Store.Update(txCtx, locked); err != nil {
			return nil, err
		}
		updated = locked
		return s.deployEvent(h.WorkspaceID, locked.RequestedBy, EventStarted, locked, now)
	}); err != nil {
		return Request{}, err
	}
	return updated, nil
}

// HostAppendLogs records redacted deployment log lines into append-only deploy_run_log.
func (s *Service) HostAppendLogs(ctx context.Context, h HostRef, id ids.ID, entries []LogInput) error {
	return s.inTx(ctx, func(txCtx context.Context) (*eventlog.Event, error) {
		r, err := s.Store.Get(txCtx, h.WorkspaceID, id)
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if r.HostID == nil || *r.HostID != h.ID {
			return nil, ErrNotFound
		}
		if len(entries) == 0 {
			return nil, nil
		}
		seq, err := s.Store.NextLogSeq(txCtx, h.WorkspaceID, id)
		if err != nil {
			return nil, err
		}
		now := s.clockNow()
		for _, in := range entries {
			stream := strings.TrimSpace(in.Stream)
			if stream == "" {
				stream = StreamStdout
			}
			if !validStream(stream) {
				return nil, ErrInvalidInput
			}
			line := textutil.Fit(in.Line, 8000)
			if err := s.Store.InsertLog(txCtx, LogEntry{
				ID:          s.newID(),
				WorkspaceID: h.WorkspaceID,
				DeployID:    id,
				Seq:         seq,
				Stream:      stream,
				Line:        line,
				CreatedAt:   now,
			}); err != nil {
				return nil, err
			}
			seq++
		}
		return nil, nil
	})
}

// HostFinish marks a deploy execution finished or confirms teardown of a stopped deploy.
func (s *Service) HostFinish(ctx context.Context, h HostRef, id ids.ID, in FinishInput) (Request, error) {
	switch in.Status {
	case StateSucceeded, StateFailed, StateError, StateStopped:
	default:
		return Request{}, ErrInvalidInput
	}
	var updated Request
	now := s.clockNow()
	if err := s.inTx(ctx, func(txCtx context.Context) (*eventlog.Event, error) {
		locked, err := s.Store.GetForUpdate(txCtx, h.WorkspaceID, id)
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if locked.HostID == nil || *locked.HostID != h.ID {
			return nil, ErrNotFound
		}
		if in.Status == StateStopped && locked.TeardownPending {
			locked.TeardownPending = false
			if locked.StoppedAt == nil {
				locked.StoppedAt = &now
			}
			locked.UpdatedAt = now
			if err := s.Store.Update(txCtx, locked); err != nil {
				return nil, err
			}
			updated = locked
			return nil, nil
		}
		if locked.State != StateRunning && locked.State != StateQueued {
			return nil, ErrInvalidState
		}
		locked.State = in.Status
		locked.ExitCode = in.ExitCode
		if sCommit := textutil.Fit(strings.TrimSpace(in.CommitSHA), 64); sCommit != "" {
			locked.CommitSHA = sCommit
		}
		locked.ErrorMessage = textutil.Fit(strings.TrimSpace(in.ErrorMessage), 2000)
		if rid := textutil.Fit(strings.TrimSpace(in.RunID), 120); rid != "" {
			locked.RunID = rid
		}
		locked.FinishedAt = &now
		if in.Status == StateStopped {
			locked.StoppedAt = &now
			locked.TeardownPending = false
		} else if in.Status == StateSucceeded && locked.TTLMinutes > 0 {
			exp := now.Add(time.Duration(locked.TTLMinutes) * time.Minute)
			locked.ExpiresAt = &exp
		}
		locked.UpdatedAt = now
		if err := s.Store.Update(txCtx, locked); err != nil {
			return nil, err
		}
		updated = locked
		return s.deployEvent(h.WorkspaceID, locked.RequestedBy, EventFinished, locked, now)
	}); err != nil {
		return Request{}, err
	}
	s.releaseLeaseBestEffort(ctx, identity.Actor{WorkspaceID: h.WorkspaceID, Role: identity.RoleAdmin, Kind: identity.KindHuman}, updated)
	return updated, nil
}

// ExpireDue stops deploys whose TTL has passed and signals their guard host for teardown.
// Background system-mode loop only.
func (s *Service) ExpireDue(ctx context.Context) (int, error) {
	now := s.clockNow()
	due, err := s.Store.DueExpire(ctx, now)
	if err != nil {
		return 0, err
	}
	stopped := 0
	for _, d := range due {
		wsCtx := db.WithWorkspace(ctx, d.WorkspaceID)
		var updated Request
		err := s.inTx(wsCtx, func(txCtx context.Context) (*eventlog.Event, error) {
			locked, err := s.Store.GetForUpdate(txCtx, d.WorkspaceID, d.ID)
			if err != nil {
				return nil, err
			}
			if locked.State != StateRunning && locked.State != StateSucceeded {
				return nil, nil
			}
			if locked.ExpiresAt == nil || locked.ExpiresAt.After(now) {
				return nil, nil
			}
			locked.State = StateStopped
			locked.StoppedAt = &now
			locked.DecisionReason = "TTL expired"
			if locked.Kind == KindPreview || locked.Kind == KindComposeRemote {
				locked.TeardownPending = true
			}
			locked.UpdatedAt = now
			if err := s.Store.Update(txCtx, locked); err != nil {
				return nil, err
			}
			updated = locked
			return s.deployEvent(locked.WorkspaceID, locked.RequestedBy, EventStopped, locked, now)
		})
		if err != nil || updated.ID == ids.Nil {
			continue
		}
		stopped++
		s.releaseLeaseBestEffort(wsCtx, identity.Actor{WorkspaceID: updated.WorkspaceID, Role: identity.RoleAdmin, Kind: identity.KindHuman}, updated)
		if updated.TeardownPending && s.Waker != nil && updated.HostID != nil {
			s.Waker.WakeDeploy(*updated.HostID, updated.ID)
		}
	}
	return stopped, nil
}
