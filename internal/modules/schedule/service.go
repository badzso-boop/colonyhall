// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package schedule

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Conversation is what the scheduler needs from the conversation module.
type Conversation interface {
	CanWrite(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error)
	SendMessage(ctx context.Context, by identity.Actor, in conversation.SendInput) (conversation.SendResult, error)
}

// Actors loads an actor with its current state (paused, stopped,
// emergency stop), because a schedule must not post for someone who may
// no longer write.
type Actors interface {
	Current(ctx context.Context, actorID ids.ID) (identity.Actor, error)
}

// Service holds the schedule use cases.
type Service struct {
	Store        Store
	Conversation Conversation
	Actors       Actors
	Events       eventlog.Store
	Bus          bus.Bus
	Tx           db.TxRunner
	IDs          ids.Generator
	Clock        clock.Clock
	// Suspended lists the suspended workspaces, whose schedules wait
	// (round 51); nil: none.
	Suspended func(ctx context.Context) ([]ids.ID, error)
}

// CreateInput describes a scheduled message.
type CreateInput struct {
	ChannelID    ids.ID
	ThreadRootID ids.ID
	Body         string
	At           *time.Time // one-off
	Cron         string     // repeating
	Timezone     string
	CatchUp      string
}

func human(by identity.Actor) error {
	if by.Kind != identity.KindHuman || by.Halted {
		return ErrForbidden
	}
	return nil
}

// Create schedules a message in the caller's name. Only humans schedule:
// the message will carry their authority (e.g. a task for a full-access
// agent), so an agent must not be able to create one.
func (s *Service) Create(ctx context.Context, by identity.Actor, in CreateInput) (Schedule, error) {
	if err := human(by); err != nil {
		return Schedule{}, err
	}
	body, err := conversation.ValidateBody(in.Body)
	if err != nil {
		return Schedule{}, ErrEmptyBody
	}
	if in.Timezone == "" {
		in.Timezone = DefaultTimezone
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return Schedule{}, ErrBadZone
	}
	if in.CatchUp == "" {
		in.CatchUp = CatchUpOnce
	}
	if in.CatchUp != CatchUpOnce && in.CatchUp != CatchUpSkip {
		return Schedule{}, ErrBadCatchUp
	}
	now := s.Clock.Now()
	var next time.Time
	switch {
	case in.At != nil && in.Cron == "":
		if in.At.Before(now.Add(-time.Minute)) {
			return Schedule{}, ErrBadTime
		}
		next = in.At.UTC()
	case in.At == nil && in.Cron != "":
		if next, err = Next(in.Cron, in.Timezone, now); err != nil {
			return Schedule{}, err
		}
	default:
		return Schedule{}, ErrBadTime
	}
	// A schedule posts into the channel: its creator must be able to write there.
	if ok, err := s.Conversation.CanWrite(ctx, by, in.ChannelID); err != nil || !ok {
		if err == nil {
			err = ErrForbidden
		}
		return Schedule{}, err
	}
	sc := Schedule{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, CreatedBy: by.ID, ChannelID: in.ChannelID,
		ThreadRootID: in.ThreadRootID, Body: body, Cron: strings.TrimSpace(in.Cron), Timezone: in.Timezone,
		CatchUp: in.CatchUp, State: StateActive, NextRunAt: next, CreatedAt: now}
	err = s.record(ctx, by.WorkspaceID, by.ID, EventCreated, sc.ID,
		Event{ScheduleID: sc.ID.String(), ChannelID: sc.ChannelID.String(), Cron: sc.Cron, NextRunAt: next.Format(time.RFC3339)},
		func(ctx context.Context) error { return s.Store.Create(ctx, sc) })
	return sc, err
}

// PreviewRuns is how many runs Preview shows.
const PreviewRuns = 5

// Preview returns the next runs of a schedule as Create would make it,
// without storing anything: the schedule builder shows them before saving.
func (s *Service) Preview(_ context.Context, by identity.Actor, in CreateInput) ([]time.Time, CreateInput, error) {
	if err := human(by); err != nil {
		return nil, in, err
	}
	if in.Timezone == "" {
		in.Timezone = DefaultTimezone
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return nil, in, ErrBadZone
	}
	in.Cron = strings.TrimSpace(in.Cron)
	now := s.Clock.Now()
	switch {
	case in.At != nil && in.Cron == "":
		if in.At.Before(now.Add(-time.Minute)) {
			return nil, in, ErrBadTime
		}
		return []time.Time{in.At.UTC()}, in, nil
	case in.At == nil && in.Cron != "":
		runs, err := NextRuns(in.Cron, in.Timezone, now, PreviewRuns)
		return runs, in, err
	default:
		return nil, in, ErrBadTime
	}
}

// List returns the schedules the caller may see: admins all, others their own.
func (s *Service) List(ctx context.Context, by identity.Actor) ([]Schedule, error) {
	if by.Kind != identity.KindHuman {
		return nil, ErrForbidden
	}
	all, err := s.Store.List(ctx, by.WorkspaceID)
	if err != nil || by.IsAdmin() {
		return all, err
	}
	var own []Schedule
	for _, sc := range all {
		if sc.CreatedBy == by.ID {
			own = append(own, sc)
		}
	}
	return own, nil
}

// UpdateInput describes editable fields of an existing schedule. Nil fields
// keep their current value.
type UpdateInput struct {
	ChannelID    *ids.ID
	ThreadRootID *ids.ID
	ClearThread  bool
	Body         *string
	At           *time.Time
	Cron         *string
	Timezone     *string
	CatchUp      *string
}

func (s *Service) loadManageable(ctx context.Context, by identity.Actor, id ids.ID) (Schedule, error) {
	if err := human(by); err != nil {
		return Schedule{}, err
	}
	sc, err := s.Store.ByID(ctx, id)
	if err != nil {
		return Schedule{}, err
	}
	if sc.WorkspaceID != by.WorkspaceID {
		return Schedule{}, db.ErrNotFound
	}
	if sc.CreatedBy != by.ID && !by.IsAdmin() {
		return Schedule{}, ErrForbidden
	}
	return sc, nil
}

// Update changes a schedule's content, target, or timing and recalculates
// next_run_at from now. Allowed for active or paused schedules.
func (s *Service) Update(ctx context.Context, by identity.Actor, id ids.ID, in UpdateInput) (Schedule, error) {
	sc, err := s.loadManageable(ctx, by, id)
	if err != nil {
		return Schedule{}, err
	}
	if sc.State != StateActive && sc.State != StatePaused {
		return Schedule{}, ErrNotEditable
	}
	if in.Body != nil {
		body, err := conversation.ValidateBody(*in.Body)
		if err != nil {
			return Schedule{}, ErrEmptyBody
		}
		sc.Body = body
	}
	if in.Timezone != nil {
		zone := strings.TrimSpace(*in.Timezone)
		if zone == "" {
			zone = DefaultTimezone
		}
		if _, err := time.LoadLocation(zone); err != nil {
			return Schedule{}, ErrBadZone
		}
		sc.Timezone = zone
	}
	if in.CatchUp != nil {
		cu := strings.TrimSpace(*in.CatchUp)
		if cu == "" {
			cu = CatchUpOnce
		}
		if cu != CatchUpOnce && cu != CatchUpSkip {
			return Schedule{}, ErrBadCatchUp
		}
		sc.CatchUp = cu
	}
	if in.ChannelID != nil && *in.ChannelID != sc.ChannelID {
		sc.ChannelID = *in.ChannelID
		if in.ThreadRootID == nil {
			sc.ThreadRootID = ids.Nil
		}
	}
	if in.ClearThread {
		sc.ThreadRootID = ids.Nil
	} else if in.ThreadRootID != nil {
		sc.ThreadRootID = *in.ThreadRootID
	}

	now := s.Clock.Now()
	cronStr := ""
	if in.Cron != nil {
		cronStr = strings.TrimSpace(*in.Cron)
	}
	switch {
	case in.At != nil && cronStr != "":
		return Schedule{}, ErrBadTime
	case in.At != nil:
		if in.At.Before(now.Add(-time.Minute)) {
			return Schedule{}, ErrBadTime
		}
		sc.Cron = ""
		sc.NextRunAt = in.At.UTC()
	case in.Cron != nil:
		if cronStr == "" {
			return Schedule{}, ErrBadTime
		}
		next, err := Next(cronStr, sc.Timezone, now)
		if err != nil {
			return Schedule{}, err
		}
		sc.Cron = cronStr
		sc.NextRunAt = next
	default:
		if sc.Cron != "" {
			next, err := Next(sc.Cron, sc.Timezone, now)
			if err != nil {
				return Schedule{}, err
			}
			sc.NextRunAt = next
		}
	}

	if ok, err := s.Conversation.CanWrite(ctx, by, sc.ChannelID); err != nil || !ok {
		if err == nil {
			err = ErrForbidden
		}
		return Schedule{}, err
	}

	err = s.record(ctx, by.WorkspaceID, by.ID, EventUpdated, sc.ID,
		Event{ScheduleID: sc.ID.String(), ChannelID: sc.ChannelID.String(), Cron: sc.Cron, NextRunAt: sc.NextRunAt.Format(time.RFC3339)},
		func(ctx context.Context) error { return s.Store.Update(ctx, sc) })
	return sc, err
}

// Pause stops an active schedule from running until resumed.
func (s *Service) Pause(ctx context.Context, by identity.Actor, id ids.ID) (Schedule, error) {
	sc, err := s.loadManageable(ctx, by, id)
	if err != nil {
		return Schedule{}, err
	}
	if sc.State != StateActive {
		return Schedule{}, ErrNotActive
	}
	sc.State = StatePaused
	err = s.record(ctx, by.WorkspaceID, by.ID, EventPaused, sc.ID, Event{ScheduleID: sc.ID.String()},
		func(ctx context.Context) error { return s.Store.SetState(ctx, sc.ID, StatePaused) })
	return sc, err
}

// Resume reactivates a paused schedule, recalculating next_run_at from now
// so runs missed while paused are not made up. An expired one-off cannot be resumed.
func (s *Service) Resume(ctx context.Context, by identity.Actor, id ids.ID) (Schedule, error) {
	sc, err := s.loadManageable(ctx, by, id)
	if err != nil {
		return Schedule{}, err
	}
	if sc.State != StatePaused {
		return Schedule{}, ErrNotPaused
	}
	now := s.Clock.Now()
	next := sc.NextRunAt
	if sc.Cron != "" {
		next, err = Next(sc.Cron, sc.Timezone, now)
		if err != nil {
			return Schedule{}, err
		}
	} else if !sc.NextRunAt.After(now) {
		return Schedule{}, ErrOneOffExpired
	}
	sc.State = StateActive
	sc.NextRunAt = next
	err = s.record(ctx, by.WorkspaceID, by.ID, EventResumed, sc.ID,
		Event{ScheduleID: sc.ID.String(), NextRunAt: next.Format(time.RFC3339)},
		func(ctx context.Context) error { return s.Store.Resume(ctx, sc.ID, next) })
	return sc, err
}

// ListRuns returns up to limit recent runs for a schedule (creator or admin).
func (s *Service) ListRuns(ctx context.Context, by identity.Actor, id ids.ID, limit int) ([]Run, error) {
	sc, err := s.loadManageable(ctx, by, id)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultRunLimit
	}
	if limit > MaxRunLimit {
		limit = MaxRunLimit
	}
	return s.Store.ListRuns(ctx, sc.ID, limit)
}

// CleanupRuns deletes schedule run history older than RunRetention.
func (s *Service) CleanupRuns(ctx context.Context) (int64, error) {
	return s.Store.DeleteRunsBefore(ctx, s.Clock.Now().Add(-RunRetention))
}

// RunNow posts the scheduled message immediately without altering next_run_at
// or catch_up, increments run_count, and records a manual run history row.
func (s *Service) RunNow(ctx context.Context, by identity.Actor, id ids.ID) (Schedule, error) {
	sc, err := s.loadManageable(ctx, by, id)
	if err != nil {
		return Schedule{}, err
	}
	if sc.State == StateCanceled {
		return Schedule{}, ErrCannotRun
	}
	now := s.Clock.Now()
	var msgID ids.ID
	var runErr string
	creator, err := s.Actors.Current(ctx, sc.CreatedBy)
	if err != nil {
		runErr = "the creator cannot post: " + err.Error()
	} else {
		var rnd [8]byte
		_, _ = rand.Read(rnd[:])
		res, sendErr := s.Conversation.SendMessage(ctx, creator, conversation.SendInput{
			ChannelID: sc.ChannelID, ThreadRootID: sc.ThreadRootID, Body: "⏰ " + sc.Body,
			ClientMsgID: fmt.Sprintf("s-%s-now-%s", sc.ID, hex.EncodeToString(rnd[:])),
		})
		if sendErr != nil {
			runErr = sendErr.Error()
		} else if res.Message != nil {
			msgID = res.Message.ID
		}
	}
	finishedAt := s.Clock.Now()
	runState := RunStateDone
	if runErr != "" {
		runState = RunStateFailed
	}
	run := Run{
		ID: s.IDs.New(), WorkspaceID: sc.WorkspaceID, ScheduleID: sc.ID,
		DueAt: now, StartedAt: now, FinishedAt: &finishedAt,
		State: runState, Manual: true, Error: runErr, MessageID: msgID,
	}
	ev := Event{ScheduleID: sc.ID.String(), ChannelID: sc.ChannelID.String(), Error: runErr}
	if msgID != ids.Nil {
		ev.MessageID = msgID.String()
	}
	var seqs []int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.CreateRun(ctx, run); err != nil {
			return err
		}
		if err := s.Store.RecordManualRun(ctx, sc.ID, now, msgID, runErr); err != nil {
			return err
		}
		seq, err := s.appendEvent(ctx, by.WorkspaceID, by.ID, EventRunNow, sc.ID, ev)
		if err != nil {
			return err
		}
		seqs = append(seqs, seq)
		failSeq, err := s.updateFailureTracking(ctx, sc, runState, runErr)
		if err != nil {
			return err
		}
		if failSeq > 0 {
			seqs = append(seqs, failSeq)
		}
		return nil
	})
	if err != nil {
		return Schedule{}, err
	}
	for _, seq := range seqs {
		s.Bus.Notify(seq)
	}
	sc.LastRunAt = &now
	sc.LastMessageID = msgID
	sc.LastError = runErr
	sc.RunCount++
	return sc, nil
}

// Cancel stops a schedule (its creator or an admin).
func (s *Service) Cancel(ctx context.Context, by identity.Actor, id ids.ID) error {
	sc, err := s.loadManageable(ctx, by, id)
	if err != nil {
		return err
	}
	return s.record(ctx, by.WorkspaceID, by.ID, EventCanceled, sc.ID, Event{ScheduleID: sc.ID.String()},
		func(ctx context.Context) error { return s.Store.SetState(ctx, sc.ID, StateCanceled) })
}

// RunDue posts every due message once and returns how many it posted.
// Each run is first claimed with a conditional update, so two scheduler
// loops (or a retry) never post the same run twice.
func (s *Service) RunDue(ctx context.Context) (int, error) {
	now := s.Clock.Now()
	var skip []ids.ID
	if s.Suspended != nil {
		var err error
		if skip, err = s.Suspended(ctx); err != nil {
			return 0, err
		}
	}
	due, err := s.Store.Due(ctx, now, 50, skip)
	if err != nil {
		return 0, err
	}
	posted := 0
	for _, sc := range due {
		ok, err := s.fire(db.WithWorkspace(ctx, sc.WorkspaceID), sc, now) // the loop runs for every workspace
		if err != nil {
			return posted, err
		}
		if ok {
			posted++
		}
	}
	return posted, nil
}

func (s *Service) fire(ctx context.Context, sc Schedule, now time.Time) (bool, error) {
	state, next := StateDone, sc.NextRunAt
	if sc.Cron != "" {
		n, err := Next(sc.Cron, sc.Timezone, now) // missed runs collapse into this one
		if err != nil {
			return false, err
		}
		state, next = StateActive, n
	}
	late := now.Sub(sc.NextRunAt)
	isLate := late > 2*time.Minute
	skipped := late > MaxLate || (sc.CatchUp == CatchUpSkip && isLate)
	runID := s.IDs.New()
	var claimed bool
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		var err error
		claimed, err = s.Store.Claim(ctx, sc.ID, sc.NextRunAt, next, state, now)
		if err != nil || !claimed {
			return err
		}
		// Insert the run row in the same transaction as the claim so one due time
		// produces exactly one history row even across multiple instances.
		return s.Store.CreateRun(ctx, Run{
			ID: runID, WorkspaceID: sc.WorkspaceID, ScheduleID: sc.ID,
			DueAt: sc.NextRunAt, StartedAt: now, State: RunStateRunning, Late: isLate,
		})
	})
	if err != nil || !claimed {
		return false, err
	}
	if skipped {
		return false, s.outcome(ctx, sc, runID, RunStateSkipped, ids.Nil, fmt.Sprintf("missed: due %s, the server was not running", sc.NextRunAt.Format(time.RFC3339)), late)
	}
	creator, err := s.Actors.Current(ctx, sc.CreatedBy)
	if err != nil {
		return false, s.outcome(ctx, sc, runID, RunStateFailed, ids.Nil, "the creator cannot post: "+err.Error(), late)
	}
	body := "⏰ " + sc.Body
	if isLate {
		body = "⏰ (delayed) " + sc.Body
	}
	res, err := s.Conversation.SendMessage(ctx, creator, conversation.SendInput{
		ChannelID: sc.ChannelID, ThreadRootID: sc.ThreadRootID, Body: body,
		ClientMsgID: fmt.Sprintf("s-%s-%d", sc.ID, sc.NextRunAt.Unix()), // a retried run does not post twice
	})
	if err != nil {
		return false, s.outcome(ctx, sc, runID, RunStateFailed, ids.Nil, err.Error(), late)
	}
	msgID := ids.Nil
	if res.Message != nil {
		msgID = res.Message.ID
	}
	return true, s.outcome(ctx, sc, runID, RunStateDone, msgID, "", late)
}

func (s *Service) outcome(ctx context.Context, sc Schedule, runID ids.ID, runState string, msgID ids.ID, runErr string, late time.Duration) error {
	ev := Event{ScheduleID: sc.ID.String(), Late: late > 2*time.Minute, Error: runErr}
	if msgID != ids.Nil {
		ev.MessageID = msgID.String()
	}
	finishedAt := s.Clock.Now()
	var seqs []int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.FinishRun(ctx, runID, runState, finishedAt, msgID, runErr); err != nil {
			return err
		}
		if err := s.Store.Record(ctx, sc.ID, msgID, runErr); err != nil {
			return err
		}
		seq, err := s.appendEvent(ctx, sc.WorkspaceID, sc.CreatedBy, EventFired, sc.ID, ev)
		if err != nil {
			return err
		}
		seqs = append(seqs, seq)
		failSeq, err := s.updateFailureTracking(ctx, sc, runState, runErr)
		if err != nil {
			return err
		}
		if failSeq > 0 {
			seqs = append(seqs, failSeq)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, seq := range seqs {
		s.Bus.Notify(seq)
	}
	return nil
}

// updateFailureTracking resets consecutive failure counters on success, or
// increments them on failure and emits EventFailing once at FailureNotifyThreshold.
func (s *Service) updateFailureTracking(ctx context.Context, sc Schedule, runState, runErr string) (int64, error) {
	switch runState {
	case RunStateDone:
		if sc.ConsecutiveFailures == 0 && !sc.FailureNotified {
			return 0, nil
		}
		return 0, s.Store.SetFailureState(ctx, sc.ID, 0, false)
	case RunStateFailed:
		consecutive := sc.ConsecutiveFailures + 1
		notified := sc.FailureNotified
		var seq int64
		if consecutive >= FailureNotifyThreshold && !notified {
			notified = true
			var err error
			seq, err = s.appendEvent(ctx, sc.WorkspaceID, sc.CreatedBy, EventFailing, sc.ID, FailingEvent{
				ScheduleID: sc.ID.String(), CreatedBy: sc.CreatedBy.String(),
				ChannelID: sc.ChannelID.String(), ConsecutiveFailures: consecutive, Error: runErr,
			})
			if err != nil {
				return 0, err
			}
		}
		return seq, s.Store.SetFailureState(ctx, sc.ID, consecutive, notified)
	default:
		return 0, nil
	}
}

func (s *Service) appendEvent(ctx context.Context, workspaceID, actorID ids.ID, typ string, aggID ids.ID, payload any) (int64, error) {
	ev, err := eventlog.NewEvent(s.IDs.New(), workspaceID, typ, actorID, ids.Nil, "schedule", aggID, payload, s.Clock.Now())
	if err != nil {
		return 0, err
	}
	if err := s.Events.Append(ctx, &ev); err != nil {
		return 0, err
	}
	return ev.Seq, nil
}

func (s *Service) record(ctx context.Context, workspaceID, actorID ids.ID, typ string, aggID ids.ID, payload any, change func(ctx context.Context) error) error {
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := change(ctx); err != nil {
			return err
		}
		var err error
		seq, err = s.appendEvent(ctx, workspaceID, actorID, typ, aggID, payload)
		return err
	})
	if err == nil {
		s.Bus.Notify(seq)
	}
	return err
}

// Loop runs RunDue every interval until ctx ends.
func (s *Service) Loop(ctx context.Context, interval time.Duration, logf func(msg string, args ...any)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n, err := s.RunDue(ctx); err != nil && ctx.Err() == nil {
			logf("scheduler: run failed", "err", err)
		} else if n > 0 {
			logf("scheduler: posted", "messages", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
