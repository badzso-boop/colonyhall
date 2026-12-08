// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testruns

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// Service records test runs and their results.
type Service struct {
	store  Store
	events eventlog.Store
	bus    bus.Bus
	tx     db.TxRunner
	clock  clock.Clock
	ids    ids.Generator
	// Hosts resolves a machine's workspace, so a run cannot name another
	// workspace's machine; nil skips the check (unit tests).
	Hosts HostLookup
}

// HostLookup returns the workspace of a machine, or db.ErrNotFound.
type HostLookup interface {
	HostWorkspace(ctx context.Context, hostID ids.ID) (ids.ID, error)
}

// HostLookupFunc adapts a function to HostLookup.
type HostLookupFunc func(ctx context.Context, hostID ids.ID) (ids.ID, error)

// HostWorkspace calls f.
func (f HostLookupFunc) HostWorkspace(ctx context.Context, hostID ids.ID) (ids.ID, error) {
	return f(ctx, hostID)
}

// checkHost refuses a machine of another workspace as if it did not exist.
func (s *Service) checkHost(ctx context.Context, actor identity.Actor, hostID ids.ID) error {
	if hostID == ids.Nil || s.Hosts == nil {
		return nil
	}
	ws, err := s.Hosts.HostWorkspace(ctx, hostID)
	if errors.Is(err, db.ErrNotFound) || (err == nil && ws != actor.WorkspaceID) {
		return ErrUnknownHost
	}
	return err
}

// NewService creates a Service. events may be nil in tests that do not
// look at events.
func NewService(store Store, events eventlog.Store, b bus.Bus, tx db.TxRunner, clk clock.Clock, gen ids.Generator) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	if gen == nil {
		gen = ids.V7{}
	}
	return &Service{store: store, events: events, bus: b, tx: tx, clock: clk, ids: gen}
}

// RunInput describes a run to start or request.
type RunInput struct {
	ProjectID  ids.ID
	PlanID     ids.ID
	WorkItemID ids.ID
	HostID     ids.ID
	Ref        string
	Commit     string
	Level      Level
	Command    string
	Format     string
}

func (in RunInput) validate() error {
	if !validLevel(in.Level) {
		return ErrInvalidLevel
	}
	if !validFormat(in.Format) {
		return ErrInvalidFormat
	}
	if utf8.RuneCountInString(in.Command) > MaxCommandRunes || utf8.RuneCountInString(in.Ref) > MaxRefRunes ||
		utf8.RuneCountInString(in.Commit) > MaxRefRunes {
		return ErrFieldTooLong
	}
	return nil
}

func (s *Service) newRun(actor identity.Actor, in RunInput, src Source) Run {
	return Run{
		ID: s.ids.New(), WorkspaceID: actor.WorkspaceID,
		ProjectID: in.ProjectID, PlanID: in.PlanID, WorkItemID: in.WorkItemID, HostID: in.HostID,
		Source: src, RequestedBy: actor.ID,
		Ref: strings.TrimSpace(in.Ref), Commit: strings.TrimSpace(in.Commit),
		Level: in.Level, Command: strings.TrimSpace(in.Command), Format: in.Format,
		CreatedAt: s.clock.Now(),
	}
}

// Start records a run the caller (a guard, for an agent or for `colony
// test`) is starting now; the caller then reports its cases and finishes it.
func (s *Service) Start(ctx context.Context, actor identity.Actor, in RunInput) (Run, error) {
	if actor.Halted {
		return Run{}, identity.ErrHalted
	}
	if err := in.validate(); err != nil {
		return Run{}, err
	}
	if err := s.checkHost(ctx, actor, in.HostID); err != nil {
		return Run{}, err
	}
	r := s.newRun(actor, in, SourceGuard)
	now := r.CreatedAt
	r.Status, r.RunnerID, r.StartedAt = StatusRunning, actor.ID, &now
	err := s.write(ctx, actor, r, EventStarted, func(txCtx context.Context) error { return s.store.InsertRun(txCtx, r) })
	return r, err
}

// Request queues a run on a machine ("run again", docs/27 §10.5); the
// machine's guard claims it. Only a person may request one.
func (s *Service) Request(ctx context.Context, actor identity.Actor, in RunInput) (Run, error) {
	if actor.Halted {
		return Run{}, identity.ErrHalted
	}
	if actor.Kind != identity.KindHuman {
		return Run{}, ErrForbidden
	}
	if in.HostID == ids.Nil {
		return Run{}, ErrHostRequired
	}
	if err := in.validate(); err != nil {
		return Run{}, err
	}
	if err := s.checkHost(ctx, actor, in.HostID); err != nil {
		return Run{}, err
	}
	r := s.newRun(actor, in, SourceHuman)
	r.Status = StatusQueued
	err := s.write(ctx, actor, r, EventRequested, func(txCtx context.Context) error { return s.store.InsertRun(txCtx, r) })
	return r, err
}

// Claim marks a queued run as running by the caller (the guard of the
// run's machine) and returns it.
func (s *Service) Claim(ctx context.Context, actor identity.Actor, runID ids.ID) (Run, error) {
	if actor.Halted {
		return Run{}, identity.ErrHalted
	}
	var r Run
	err := s.update(ctx, actor, runID, EventStarted, func(_ context.Context, cur Run) (Run, error) {
		if cur.Status != StatusQueued {
			return Run{}, ErrFinished
		}
		now := s.clock.Now()
		cur.Status, cur.RunnerID, cur.StartedAt = StatusRunning, actor.ID, &now
		r = cur
		return cur, nil
	})
	return r, err
}

// QueuedFor returns the runs queued on a machine, for its guard.
func (s *Service) QueuedFor(ctx context.Context, actor identity.Actor, hostID ids.ID) ([]Run, error) {
	if actor.Halted {
		return nil, identity.ErrHalted
	}
	return s.store.QueuedForHost(ctx, actor.WorkspaceID, hostID)
}

// CaseInput is one finished case reported by the runner.
type CaseInput struct {
	File        string
	Name        string
	Status      CaseStatus
	DurationMS  int64
	Message     string
	Location    string
	Retried     bool
	Attachments []Attachment
}

// ReportCases appends a batch of finished cases to a running run. Only the
// runner (or an admin) may report.
func (s *Service) ReportCases(ctx context.Context, actor identity.Actor, runID ids.ID, in []CaseInput) ([]CaseResult, error) {
	if actor.Halted {
		return nil, identity.ErrHalted
	}
	if len(in) > MaxCasesPerBatch {
		return nil, ErrTooManyCases
	}
	for _, c := range in {
		if strings.TrimSpace(c.Name) == "" || !validCaseStatus(c.Status) || len(c.Attachments) > MaxAttachments {
			return nil, ErrInvalidCase
		}
	}
	var out []CaseResult
	var seq int64
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		r, err := s.store.GetRunForUpdate(txCtx, actor.WorkspaceID, runID)
		if err != nil {
			return mapNotFound(err)
		}
		if err := canReport(actor, r); err != nil {
			return err
		}
		counts, err := s.store.CountCases(txCtx, actor.WorkspaceID, runID)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		brief := make([]CaseBrief, 0, len(in))
		out = make([]CaseResult, 0, len(in))
		for i, c := range in {
			cr := CaseResult{
				ID: s.ids.New(), WorkspaceID: actor.WorkspaceID, RunID: runID, Seq: counts.Total + i + 1,
				File: textutil.Clip(strings.TrimSpace(c.File), MaxNameRunes), Name: textutil.Clip(strings.TrimSpace(c.Name), MaxNameRunes),
				Status: c.Status, DurationMS: max(c.DurationMS, 0),
				Message: textutil.Clip(c.Message, MaxMessageRunes), Location: textutil.Clip(c.Location, MaxNameRunes),
				Retried: c.Retried, Attachments: c.Attachments, CreatedAt: now,
			}
			out = append(out, cr)
			brief = append(brief, CaseBrief{Seq: cr.Seq, File: cr.File, Name: cr.Name, Status: string(cr.Status), DurationMS: cr.DurationMS, Location: cr.Location})
		}
		if err := s.store.InsertCases(txCtx, out); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return ErrDuplicateCase
			}
			return err
		}
		seq, err = s.appendEvent(txCtx, actor, r.ID, EventCases, CasesEvent{RunID: r.ID.String(), Cases: brief})
		return err
	})
	if err != nil {
		return nil, err
	}
	s.notify(seq)
	return out, nil
}

// FinishInput ends a run.
type FinishInput struct {
	// Status is the runner's verdict; empty derives it from the exit code
	// and the cases. A "passed" run with a failed case becomes "failed".
	Status   Status
	ExitCode *int
	// DurationMS is the run's wall-clock time; 0 uses start → now.
	DurationMS int64
}

// Finish ends a running run: it counts the cases, marks flaky ones and
// sets the final status.
func (s *Service) Finish(ctx context.Context, actor identity.Actor, runID ids.ID, in FinishInput) (Run, error) {
	if actor.Halted {
		return Run{}, identity.ErrHalted
	}
	if in.Status != "" && !in.Status.Final() {
		return Run{}, ErrInvalidStatus
	}
	var r Run
	err := s.update(ctx, actor, runID, EventFinished, func(txCtx context.Context, cur Run) (Run, error) {
		if err := canReport(actor, cur); err != nil {
			return Run{}, err
		}
		counts, err := s.countWithFlaky(txCtx, cur)
		if err != nil {
			return Run{}, err
		}
		now := s.clock.Now()
		cur.Counts, cur.ExitCode, cur.FinishedAt = counts, in.ExitCode, &now
		cur.DurationMS = in.DurationMS
		if cur.DurationMS <= 0 && cur.StartedAt != nil {
			cur.DurationMS = now.Sub(*cur.StartedAt).Milliseconds()
		}
		cur.Status = finalStatus(in, counts)
		r = cur
		return cur, nil
	})
	return r, err
}

func finalStatus(in FinishInput, c Counts) Status {
	failed := c.Failed > 0 || (in.ExitCode != nil && *in.ExitCode != 0)
	switch in.Status {
	case "":
		if failed {
			return StatusFailed
		}
		return StatusPassed
	case StatusPassed:
		if failed {
			return StatusFailed
		}
	}
	return in.Status
}

// countWithFlaky counts a run's cases; a case is flaky when the tool
// retried it or it both failed and passed on the same commit (§10.5).
func (s *Service) countWithFlaky(ctx context.Context, r Run) (Counts, error) {
	cases, err := s.store.ListCases(ctx, r.WorkspaceID, r.ID)
	if err != nil {
		return Counts{}, err
	}
	flaky := map[CaseKey]bool{}
	if r.Commit != "" {
		keys, err := s.store.FlakyCases(ctx, r.WorkspaceID, r.ProjectID, r.Level, r.Commit)
		if err != nil {
			return Counts{}, err
		}
		for _, k := range keys {
			flaky[k] = true
		}
	}
	var c Counts
	for _, cr := range cases {
		c.Total++
		switch cr.Status {
		case CasePassed:
			c.Passed++
		case CaseFailed:
			c.Failed++
		case CaseSkipped:
			c.Skipped++
		}
		if cr.Retried || flaky[CaseKey{File: cr.File, Name: cr.Name}] {
			c.Flaky++
		}
	}
	return c, nil
}

// Get returns a run; any member of the workspace may read test runs.
func (s *Service) Get(ctx context.Context, actor identity.Actor, id ids.ID) (Run, error) {
	if actor.Halted {
		return Run{}, identity.ErrHalted
	}
	r, err := s.store.GetRun(ctx, actor.WorkspaceID, id)
	return r, mapNotFound(err)
}

// List returns runs, newest first.
func (s *Service) List(ctx context.Context, actor identity.Actor, f ListFilter) ([]Run, error) {
	if actor.Halted {
		return nil, identity.ErrHalted
	}
	if f.Limit <= 0 {
		f.Limit = DefaultListLimit
	}
	f.Limit = min(f.Limit, MaxListLimit)
	return s.store.ListRuns(ctx, actor.WorkspaceID, f)
}

// Cases returns a run's case results in the order they were reported.
func (s *Service) Cases(ctx context.Context, actor identity.Actor, runID ids.ID) ([]CaseResult, error) {
	if actor.Halted {
		return nil, identity.ErrHalted
	}
	if _, err := s.store.GetRun(ctx, actor.WorkspaceID, runID); err != nil {
		return nil, mapNotFound(err)
	}
	return s.store.ListCases(ctx, actor.WorkspaceID, runID)
}

// Flaky returns the flaky cases of a run's commit.
func (s *Service) Flaky(ctx context.Context, actor identity.Actor, runID ids.ID) ([]CaseKey, error) {
	r, err := s.Get(ctx, actor, runID)
	if err != nil || r.Commit == "" {
		return nil, err
	}
	return s.store.FlakyCases(ctx, actor.WorkspaceID, r.ProjectID, r.Level, r.Commit)
}

// canReport allows the runner of a running run, or an active admin.
func canReport(actor identity.Actor, r Run) error {
	switch {
	case r.Status == StatusQueued:
		return ErrNotStarted
	case r.Status.Final():
		return ErrFinished
	case r.RunnerID != actor.ID && !actor.IsActiveAdmin():
		return ErrForbidden
	}
	return nil
}

// update loads a run under a row lock, applies change and writes it with
// its event in one transaction.
func (s *Service) update(ctx context.Context, actor identity.Actor, runID ids.ID, typ string, change func(context.Context, Run) (Run, error)) error {
	var seq int64
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		cur, err := s.store.GetRunForUpdate(txCtx, actor.WorkspaceID, runID)
		if err != nil {
			return mapNotFound(err)
		}
		next, err := change(txCtx, cur)
		if err != nil {
			return err
		}
		if err := s.store.UpdateRun(txCtx, next); err != nil {
			return err
		}
		seq, err = s.appendEvent(txCtx, actor, next.ID, typ, runEvent(next))
		return err
	})
	if err != nil {
		return err
	}
	s.notify(seq)
	return nil
}

// write stores a new run with its event in one transaction.
func (s *Service) write(ctx context.Context, actor identity.Actor, r Run, typ string, store func(context.Context) error) error {
	var seq int64
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		if err := store(txCtx); err != nil {
			return err
		}
		var err error
		seq, err = s.appendEvent(txCtx, actor, r.ID, typ, runEvent(r))
		return err
	})
	if err != nil {
		return err
	}
	s.notify(seq)
	return nil
}

func (s *Service) appendEvent(ctx context.Context, actor identity.Actor, runID ids.ID, typ string, payload any) (int64, error) {
	if s.events == nil {
		return 0, nil
	}
	ev, err := eventlog.NewEvent(s.ids.New(), actor.WorkspaceID, typ, actor.ID, ids.Nil, "test_run", runID, payload, s.clock.Now())
	if err != nil {
		return 0, err
	}
	if err := s.events.Append(ctx, &ev); err != nil {
		return 0, err
	}
	return ev.Seq, nil
}

func (s *Service) notify(seq int64) {
	if seq != 0 && s.bus != nil {
		s.bus.Notify(seq)
	}
}

func runEvent(r Run) RunEvent {
	return RunEvent{
		RunID: r.ID.String(), ProjectID: idString(r.ProjectID), PlanID: idString(r.PlanID),
		WorkItemID: idString(r.WorkItemID), HostID: idString(r.HostID),
		Source: string(r.Source), Level: string(r.Level), Ref: r.Ref, Commit: r.Commit,
		Status: string(r.Status), ExitCode: r.ExitCode,
		Total: r.Counts.Total, Passed: r.Counts.Passed, Failed: r.Counts.Failed, Skipped: r.Counts.Skipped, Flaky: r.Counts.Flaky,
	}
}

func idString(id ids.ID) string {
	if id == ids.Nil {
		return ""
	}
	return id.String()
}

func mapNotFound(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return ErrNotFound
	}
	return err
}
