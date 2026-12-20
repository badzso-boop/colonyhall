// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/schedule"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

func (s *Service) currentActor(ctx context.Context, actorID ids.ID) (identity.Actor, error) {
	if s.Actors != nil {
		return s.Actors.Current(ctx, actorID)
	}
	a, err := s.Directory.ActorByID(ctx, actorID)
	if err != nil {
		return identity.Actor{}, err
	}
	if a.Halted || a.State != identity.StateActive || a.ArchivedAt != nil {
		return identity.Actor{}, identity.ErrHalted
	}
	return a, nil
}

func humanActor(by identity.Actor) error {
	if by.Kind != identity.KindHuman || by.Halted {
		return ErrForbidden
	}
	return nil
}

func (s *Service) validateAutomationInput(ctx context.Context, by identity.Actor, in AutomationInput, now time.Time) (string, AutomationTrigger, *time.Time, AutomationAction, AutomationOutput, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" || utf8.RuneCountInString(title) > 120 {
		return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, ErrBadAutomationTitle
	}
	tr, next, err := normalizeAutomationTrigger(in.Trigger, now)
	if err != nil {
		return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, err
	}
	ac, err := normalizeAutomationAction(in.Action)
	if err != nil {
		return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, err
	}
	if in.Output.ChannelID == ids.Nil {
		return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, ErrBadAutomationOutput
	}
	if ac.Kind == ActionRunTool {
		// Members may create post_message and ask_agent automations, never run_tool.
		if by.Kind == identity.KindHuman && !by.IsAdmin() {
			return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, ErrAutoRunToolAdminOnly
		}
		c, err := s.connectorBySlug(ctx, by.WorkspaceID, ac.ConnectorSlug)
		if err != nil {
			return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, ErrNotFound
		}
		if _, ok := c.Tool(ac.Tool); !ok {
			return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, ErrUnknownTool
		}
	}
	if s.Channels != nil {
		if ok, err := s.Channels.CanWrite(ctx, by, in.Output.ChannelID); err != nil || !ok {
			if err == nil {
				err = ErrForbidden
			}
			return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, err
		}
		if tr.Kind == TriggerMessage {
			if ok, err := s.Channels.CanRead(ctx, by, tr.Message.ChannelID); err != nil || !ok {
				if err == nil {
					err = ErrForbidden
				}
				return "", AutomationTrigger{}, nil, AutomationAction{}, AutomationOutput{}, err
			}
		}
	}
	return title, tr, next, ac, in.Output, nil
}

func generateWebhookToken() (token string, hash []byte, err error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = hex.EncodeToString(b)
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

func (s *Service) viewAutomation(ctx context.Context, a Automation) AutomationView {
	v := AutomationView{Automation: a}
	if st, err := s.Store.GetRoutineStateByAutomation(ctx, a.WorkspaceID, a.ID); err == nil {
		v.NextRunAt = st.NextRunAt
		v.HasWebhook = len(st.WebhookTokenHash) > 0
	}
	return v
}

// CreateAutomation creates an active automation for a human user and wires its
// RoutineState (cron/at next run, or webhook token returned once).
func (s *Service) CreateAutomation(ctx context.Context, by identity.Actor, in AutomationInput) (AutomationView, error) {
	if err := humanActor(by); err != nil {
		return AutomationView{}, err
	}
	now := s.Clock.Now()
	title, tr, next, ac, out, err := s.validateAutomationInput(ctx, by, in, now)
	if err != nil {
		return AutomationView{}, err
	}
	a := Automation{
		ID:          s.IDs.New(),
		WorkspaceID: by.WorkspaceID,
		CreatedBy:   by.ID,
		Title:       title,
		State:       AutoActive,
		Trigger:     tr,
		Action:      ac,
		Output:      out,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	st := RoutineState{
		ID:           s.IDs.New(),
		WorkspaceID:  a.WorkspaceID,
		AutomationID: a.ID,
		Routine:      "automation",
		NextRunAt:    next,
	}
	var webhookPath string
	if tr.Kind == TriggerWebhook {
		tok, hash, err := generateWebhookToken()
		if err != nil {
			return AutomationView{}, err
		}
		st.WebhookTokenHash = hash
		webhookPath = fmt.Sprintf("/api/v1/hooks/ext/%s/%s/%s", a.WorkspaceID, st.ID, tok)
	}
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertAutomation(ctx, a); err != nil {
			return err
		}
		if err := s.Store.UpsertAutomationRoutineState(ctx, st); err != nil {
			return err
		}
		payload := AutomationChanged{
			AutomationID: a.ID.String(), Title: a.Title, State: a.State,
			TriggerKind: a.Trigger.Kind, ActionKind: a.Action.Kind,
		}
		if next != nil {
			payload.NextRunAt = next.Format(time.RFC3339)
		}
		var err error
		seq, err = s.emit(ctx, by, EventAutomationCreated, "automation", a.ID, payload)
		return err
	})
	if err != nil {
		return AutomationView{}, err
	}
	s.notify(seq)
	return AutomationView{Automation: a, NextRunAt: next, HasWebhook: webhookPath != "", WebhookPath: webhookPath}, nil
}

// ListAutomations returns the automations visible to by (admins all, members own).
func (s *Service) ListAutomations(ctx context.Context, by identity.Actor) ([]AutomationView, error) {
	if by.Kind != identity.KindHuman {
		return nil, ErrForbidden
	}
	all, err := s.Store.ListAutomations(ctx, by.WorkspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]AutomationView, 0, len(all))
	for _, a := range all {
		if !by.IsAdmin() && a.CreatedBy != by.ID {
			continue
		}
		out = append(out, s.viewAutomation(ctx, a))
	}
	return out, nil
}

func (s *Service) loadManageableAutomation(ctx context.Context, by identity.Actor, id ids.ID) (Automation, error) {
	if err := humanActor(by); err != nil {
		return Automation{}, err
	}
	a, err := s.Store.GetAutomation(ctx, by.WorkspaceID, id)
	if err != nil {
		return Automation{}, notFound(err)
	}
	if a.CreatedBy != by.ID && !by.IsAdmin() {
		return Automation{}, ErrForbidden
	}
	return a, nil
}

// GetAutomation returns one automation (creator or admin).
func (s *Service) GetAutomation(ctx context.Context, by identity.Actor, id ids.ID) (AutomationView, error) {
	a, err := s.loadManageableAutomation(ctx, by, id)
	if err != nil {
		return AutomationView{}, err
	}
	return s.viewAutomation(ctx, a), nil
}

// UpdateAutomation edits an active or paused automation and recalculates next_run_at.
func (s *Service) UpdateAutomation(ctx context.Context, by identity.Actor, id ids.ID, in AutomationInput) (AutomationView, error) {
	a, err := s.loadManageableAutomation(ctx, by, id)
	if err != nil {
		return AutomationView{}, err
	}
	if a.State != AutoActive && a.State != AutoPaused {
		return AutomationView{}, ErrAutoNotEditable
	}
	now := s.Clock.Now()
	title, tr, next, ac, out, err := s.validateAutomationInput(ctx, by, in, now)
	if err != nil {
		return AutomationView{}, err
	}
	a.Title = title
	a.Trigger = tr
	a.Action = ac
	a.Output = out
	a.UpdatedAt = now
	stateNext := next
	if a.State == AutoPaused {
		stateNext = nil
	}
	var webhookPath string
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.UpdateAutomation(ctx, a); err != nil {
			return notFound(err)
		}
		st, stErr := s.Store.GetRoutineStateByAutomation(ctx, a.WorkspaceID, a.ID)
		if stErr != nil {
			st = RoutineState{ID: s.IDs.New(), WorkspaceID: a.WorkspaceID, AutomationID: a.ID, Routine: "automation"}
		}
		st.NextRunAt = stateNext
		if tr.Kind == TriggerWebhook && len(st.WebhookTokenHash) == 0 {
			tok, hash, err := generateWebhookToken()
			if err != nil {
				return err
			}
			st.WebhookTokenHash = hash
			webhookPath = fmt.Sprintf("/api/v1/hooks/ext/%s/%s/%s", a.WorkspaceID, st.ID, tok)
		}
		if err := s.Store.UpsertAutomationRoutineState(ctx, st); err != nil {
			return err
		}
		if tr.Kind != TriggerWebhook && len(st.WebhookTokenHash) > 0 {
			if err := s.Store.SetRoutineWebhook(ctx, a.WorkspaceID, st.ID, nil); err != nil {
				return err
			}
		}
		payload := AutomationChanged{
			AutomationID: a.ID.String(), Title: a.Title, State: a.State,
			TriggerKind: a.Trigger.Kind, ActionKind: a.Action.Kind,
		}
		if stateNext != nil {
			payload.NextRunAt = stateNext.Format(time.RFC3339)
		}
		var err error
		seq, err = s.emit(ctx, by, EventAutomationUpdated, "automation", a.ID, payload)
		return err
	})
	if err != nil {
		return AutomationView{}, err
	}
	s.notify(seq)
	v := s.viewAutomation(ctx, a)
	v.WebhookPath = webhookPath
	return v, nil
}

// PauseAutomation pauses an active automation and clears its scheduled next_run_at.
func (s *Service) PauseAutomation(ctx context.Context, by identity.Actor, id ids.ID) (AutomationView, error) {
	a, err := s.loadManageableAutomation(ctx, by, id)
	if err != nil {
		return AutomationView{}, err
	}
	if a.State != AutoActive {
		return AutomationView{}, ErrAutoNotActive
	}
	now := s.Clock.Now()
	a.State = AutoPaused
	a.UpdatedAt = now
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.SetAutomationState(ctx, a.WorkspaceID, a.ID, AutoPaused, now); err != nil {
			return notFound(err)
		}
		if st, err := s.Store.GetRoutineStateByAutomation(ctx, a.WorkspaceID, a.ID); err == nil {
			if err := s.Store.SetRoutineNext(ctx, a.WorkspaceID, st.ID, nil, st.LastRunAt); err != nil {
				return err
			}
		}
		var err error
		seq, err = s.emit(ctx, by, EventAutomationPaused, "automation", a.ID, AutomationChanged{
			AutomationID: a.ID.String(), Title: a.Title, State: AutoPaused,
		})
		return err
	})
	if err != nil {
		return AutomationView{}, err
	}
	s.notify(seq)
	return s.viewAutomation(ctx, a), nil
}

// ResumeAutomation resumes a paused automation, calculating next_run_at from now
// (missed runs while paused are not made up; expired one-offs return an error).
func (s *Service) ResumeAutomation(ctx context.Context, by identity.Actor, id ids.ID) (AutomationView, error) {
	a, err := s.loadManageableAutomation(ctx, by, id)
	if err != nil {
		return AutomationView{}, err
	}
	if a.State != AutoPaused {
		return AutomationView{}, ErrAutoNotPaused
	}
	now := s.Clock.Now()
	var next *time.Time
	switch a.Trigger.Kind {
	case TriggerCron:
		n, err := schedule.Next(a.Trigger.Cron, a.Trigger.Timezone, now)
		if err != nil {
			return AutomationView{}, err
		}
		next = &n
	case TriggerAt:
		if a.Trigger.At == nil || !a.Trigger.At.After(now) {
			return AutomationView{}, ErrAutoOneOffExpired
		}
		t := a.Trigger.At.UTC()
		next = &t
	}
	a.State = AutoActive
	a.UpdatedAt = now
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.SetAutomationState(ctx, a.WorkspaceID, a.ID, AutoActive, now); err != nil {
			return notFound(err)
		}
		st, stErr := s.Store.GetRoutineStateByAutomation(ctx, a.WorkspaceID, a.ID)
		if stErr == nil {
			if err := s.Store.SetRoutineNext(ctx, a.WorkspaceID, st.ID, next, st.LastRunAt); err != nil {
				return err
			}
		} else {
			if err := s.Store.UpsertAutomationRoutineState(ctx, RoutineState{
				ID: s.IDs.New(), WorkspaceID: a.WorkspaceID, AutomationID: a.ID, Routine: "automation", NextRunAt: next,
			}); err != nil {
				return err
			}
		}
		payload := AutomationChanged{AutomationID: a.ID.String(), Title: a.Title, State: AutoActive}
		if next != nil {
			payload.NextRunAt = next.Format(time.RFC3339)
		}
		var err error
		seq, err = s.emit(ctx, by, EventAutomationResumed, "automation", a.ID, payload)
		return err
	})
	if err != nil {
		return AutomationView{}, err
	}
	s.notify(seq)
	return s.viewAutomation(ctx, a), nil
}

// RunAutomationNow queues an immediate manual run without altering next_run_at or catch_up.
func (s *Service) RunAutomationNow(ctx context.Context, by identity.Actor, id ids.ID) (AutomationView, error) {
	a, err := s.loadManageableAutomation(ctx, by, id)
	if err != nil {
		return AutomationView{}, err
	}
	if a.State == AutoDeleted || a.State == AutoDraft {
		return AutomationView{}, ErrAutoCannotRun
	}
	now := s.Clock.Now()
	in, _ := json.Marshal(triggerData{Kind: TriggerManual})
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertRoutineRun(ctx, RoutineRun{
			ID: s.IDs.New(), WorkspaceID: a.WorkspaceID, AutomationID: a.ID,
			Routine: a.Title, Trigger: TriggerManual, Input: in,
			DueAt: &now, Manual: true, CreatedAt: now,
		}); err != nil {
			return err
		}
		var err error
		seq, err = s.emit(ctx, by, EventAutomationRunNow, "automation", a.ID, AutomationChanged{
			AutomationID: a.ID.String(), Title: a.Title, State: a.State,
		})
		return err
	})
	if err != nil {
		return AutomationView{}, err
	}
	s.notify(seq)
	return s.viewAutomation(ctx, a), nil
}

// DeleteAutomation soft-deletes an automation and revokes its schedule and webhook.
func (s *Service) DeleteAutomation(ctx context.Context, by identity.Actor, id ids.ID) error {
	a, err := s.loadManageableAutomation(ctx, by, id)
	if err != nil {
		return err
	}
	now := s.Clock.Now()
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.DeleteAutomation(ctx, a.WorkspaceID, a.ID, now); err != nil {
			return notFound(err)
		}
		if st, err := s.Store.GetRoutineStateByAutomation(ctx, a.WorkspaceID, a.ID); err == nil {
			if err := s.Store.SetRoutineNext(ctx, a.WorkspaceID, st.ID, nil, st.LastRunAt); err != nil {
				return err
			}
			if len(st.WebhookTokenHash) > 0 {
				if err := s.Store.SetRoutineWebhook(ctx, a.WorkspaceID, st.ID, nil); err != nil {
					return err
				}
			}
		}
		var err error
		seq, err = s.emit(ctx, by, EventAutomationDeleted, "automation", a.ID, AutomationChanged{
			AutomationID: a.ID.String(), Title: a.Title, State: AutoDeleted,
		})
		return err
	})
	if err == nil {
		s.notify(seq)
	}
	return err
}

// RotateAutomationWebhook issues a fresh webhook URL for a webhook automation (shown once).
func (s *Service) RotateAutomationWebhook(ctx context.Context, by identity.Actor, id ids.ID) (string, error) {
	a, err := s.loadManageableAutomation(ctx, by, id)
	if err != nil {
		return "", err
	}
	if a.Trigger.Kind != TriggerWebhook {
		return "", ErrNotWebhook
	}
	tok, hash, err := generateWebhookToken()
	if err != nil {
		return "", err
	}
	var path string
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		st, stErr := s.Store.GetRoutineStateByAutomation(ctx, a.WorkspaceID, a.ID)
		if stErr != nil {
			st = RoutineState{ID: s.IDs.New(), WorkspaceID: a.WorkspaceID, AutomationID: a.ID, Routine: "automation", WebhookTokenHash: hash}
			if err := s.Store.UpsertAutomationRoutineState(ctx, st); err != nil {
				return err
			}
		} else {
			if err := s.Store.SetRoutineWebhook(ctx, a.WorkspaceID, st.ID, hash); err != nil {
				return err
			}
		}
		path = fmt.Sprintf("/api/v1/hooks/ext/%s/%s/%s", a.WorkspaceID, st.ID, tok)
		var err error
		seq, err = s.emit(ctx, by, EventAutomationWebhookCreated, "automation", a.ID, AutomationChanged{
			AutomationID: a.ID.String(), Title: a.Title,
		})
		return err
	})
	if err != nil {
		return "", err
	}
	s.notify(seq)
	return path, nil
}

// ListAutomationRuns returns up to limit recent runs of an automation, newest first.
func (s *Service) ListAutomationRuns(ctx context.Context, by identity.Actor, id ids.ID, limit int) ([]RoutineRun, error) {
	a, err := s.loadManageableAutomation(ctx, by, id)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = schedule.DefaultRunLimit
	}
	if limit > schedule.MaxRunLimit {
		limit = schedule.MaxRunLimit
	}
	return s.Store.ListAutomationRuns(ctx, a.WorkspaceID, a.ID, limit)
}

// CleanupRoutineRuns deletes routine and automation runs older than schedule.RunRetention.
func (s *Service) CleanupRoutineRuns(ctx context.Context) (int64, error) {
	return s.Store.DeleteRoutineRunsBefore(ctx, s.Clock.Now().Add(-schedule.RunRetention))
}

func (s *Service) tickAutomation(ctx context.Context, st RoutineState, dueAt, now time.Time) (bool, error) {
	queued := false
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		a, err := s.Store.GetAutomation(ctx, st.WorkspaceID, st.AutomationID)
		if err != nil || a.State != AutoActive {
			_, err = s.Store.ClaimRoutineState(ctx, st.WorkspaceID, st.ID, dueAt, nil, now)
			return err
		}
		var next *time.Time
		markDone := false
		switch a.Trigger.Kind {
		case TriggerCron:
			t, err := schedule.Next(a.Trigger.Cron, a.Trigger.Timezone, now)
			if err == nil {
				next = &t
			}
		case TriggerAt:
			markDone = true
		default:
			_, err = s.Store.ClaimRoutineState(ctx, st.WorkspaceID, st.ID, dueAt, nil, now)
			return err
		}
		claimed, err := s.Store.ClaimRoutineState(ctx, st.WorkspaceID, st.ID, dueAt, next, now)
		if err != nil || !claimed {
			return err
		}
		if markDone {
			if err := s.Store.SetAutomationState(ctx, a.WorkspaceID, a.ID, AutoDone, now); err != nil {
				return err
			}
		}
		late := now.Sub(dueAt)
		isLate := late > 2*time.Minute
		skipped := late > schedule.MaxLate || (a.Trigger.CatchUp == schedule.CatchUpSkip && isLate)
		in, _ := json.Marshal(triggerData{Kind: a.Trigger.Kind})
		run := RoutineRun{
			ID:           s.IDs.New(),
			WorkspaceID:  a.WorkspaceID,
			AutomationID: a.ID,
			Routine:      a.Title,
			Trigger:      a.Trigger.Kind,
			Input:        in,
			DueAt:        &dueAt,
			CreatedAt:    now,
		}
		if skipped {
			run.State = RunSkipped
			run.Skipped = true
			run.StartedAt = &now
			run.FinishedAt = &now
			run.Error = fmt.Sprintf("missed: due %s, the server was not running", dueAt.Format(time.RFC3339))
			if err := s.Store.InsertRoutineRun(ctx, run); err != nil {
				return err
			}
			return s.Store.RecordAutomationRun(ctx, a.WorkspaceID, a.ID, now, ids.Nil, run.Error)
		}
		if err := s.Store.InsertRoutineRun(ctx, run); err != nil {
			return err
		}
		queued = true
		return nil
	})
	return queued, err
}

func (s *Service) onMessageAutomations(ctx context.Context, workspaceID ids.ID, ch conversation.Channel, p conversation.MessageCreated, handle string) error {
	autos, err := s.Store.ListAutomations(ctx, workspaceID)
	if err != nil {
		return err
	}
	now := s.Clock.Now()
	for _, a := range autos {
		if a.State != AutoActive || a.Trigger.Kind != TriggerMessage || a.Trigger.Message == nil {
			continue
		}
		if a.Trigger.Message.ChannelID != ch.ID {
			continue
		}
		if contains := a.Trigger.Message.Contains; contains != "" && !strings.Contains(strings.ToLower(p.Body), strings.ToLower(contains)) {
			continue
		}
		in, _ := json.Marshal(triggerData{
			Kind: TriggerMessage, MessageID: p.MessageID, ThreadRootID: p.ThreadRootID,
			ChannelID: p.ChannelID, Channel: "#" + ch.Name, Author: handle, Text: textutil.Clip(p.Body, 8000),
		})
		if err := s.Store.InsertRoutineRun(ctx, RoutineRun{
			ID: s.IDs.New(), WorkspaceID: workspaceID, AutomationID: a.ID,
			Routine: a.Title, Trigger: TriggerMessage, Input: in, DueAt: &now, CreatedAt: now,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) receiveAutomationWebhook(ctx context.Context, workspaceID, automationID ids.ID, payload json.RawMessage) error {
	a, err := s.Store.GetAutomation(ctx, workspaceID, automationID)
	if err != nil || a.State != AutoActive || a.Trigger.Kind != TriggerWebhook {
		return ErrNotLive
	}
	now := s.Clock.Now()
	in, _ := json.Marshal(triggerData{Kind: TriggerWebhook, Payload: payload})
	return s.Tx.InTx(ctx, func(ctx context.Context) error {
		return s.Store.InsertRoutineRun(ctx, RoutineRun{
			ID: s.IDs.New(), WorkspaceID: workspaceID, AutomationID: a.ID,
			Routine: a.Title, Trigger: TriggerWebhook, Input: in, DueAt: &now, CreatedAt: now,
		})
	})
}

func (s *Service) runAutomation(ctx context.Context, run RoutineRun) {
	msgID, pauseForAccess, err := s.executeAutomationRun(ctx, run)
	state, errMsg := RunDone, ""
	if err != nil {
		state, errMsg = RunFailed, errText(err)
		if s.Logger != nil {
			s.Logger.Info("workshop: automation failed", "automation", run.AutomationID, "err", errMsg)
		}
	}
	finishedAt := s.Clock.Now()
	var notifySeqs []int64
	finishErr := s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.FinishRoutineRun(ctx, run.WorkspaceID, run.ID, state, errMsg, msgID, finishedAt); err != nil {
			return err
		}
		a, getErr := s.Store.GetAutomation(ctx, run.WorkspaceID, run.AutomationID)
		if getErr != nil {
			return nil // deleted concurrently
		}
		if err := s.Store.RecordAutomationRun(ctx, run.WorkspaceID, a.ID, finishedAt, msgID, errMsg); err != nil {
			return err
		}
		if pauseForAccess && a.State == AutoActive {
			if err := s.Store.SetAutomationState(ctx, a.WorkspaceID, a.ID, AutoPaused, finishedAt); err != nil {
				return err
			}
			if st, err := s.Store.GetRoutineStateByAutomation(ctx, a.WorkspaceID, a.ID); err == nil {
				_ = s.Store.SetRoutineNext(ctx, a.WorkspaceID, st.ID, nil, st.LastRunAt)
			}
			creator, _ := s.Directory.ActorByID(ctx, a.CreatedBy)
			if seq, err := s.emit(ctx, creator, EventAutomationPaused, "automation", a.ID, AutomationChanged{
				AutomationID: a.ID.String(), Title: a.Title, State: AutoPaused,
			}); err == nil {
				notifySeqs = append(notifySeqs, seq)
			}
		}
		// Consecutive failure tracking (matches schedules #110).
		switch state {
		case RunDone:
			if a.ConsecutiveFailures != 0 || a.FailureNotified {
				if err := s.Store.SetAutomationFailureState(ctx, a.WorkspaceID, a.ID, 0, false); err != nil {
					return err
				}
			}
		case RunFailed:
			consecutive := a.ConsecutiveFailures + 1
			notified := a.FailureNotified
			if consecutive >= schedule.FailureNotifyThreshold && !notified {
				notified = true
				creator, _ := s.Directory.ActorByID(ctx, a.CreatedBy)
				creator.WorkspaceID = a.WorkspaceID
				if seq, err := s.emit(ctx, creator, EventAutomationFailing, "automation", a.ID, AutomationFailingEvent{
					AutomationID: a.ID.String(), CreatedBy: a.CreatedBy.String(),
					ChannelID: a.Output.ChannelID.String(), ConsecutiveFailures: consecutive, Error: errMsg,
				}); err == nil {
					notifySeqs = append(notifySeqs, seq)
				}
			}
			if err := s.Store.SetAutomationFailureState(ctx, a.WorkspaceID, a.ID, consecutive, notified); err != nil {
				return err
			}
		}
		return nil
	})
	if finishErr != nil && s.Logger != nil {
		s.Logger.Warn("workshop: automation finish", "automation", run.AutomationID, "err", finishErr)
	}
	for _, seq := range notifySeqs {
		s.notify(seq)
	}
}

func (s *Service) executeAutomationRun(ctx context.Context, run RoutineRun) (ids.ID, bool, error) {
	a, err := s.Store.GetAutomation(ctx, run.WorkspaceID, run.AutomationID)
	if err != nil {
		return ids.Nil, false, ErrNotFound
	}
	if a.State == AutoDraft || a.State == AutoDeleted || (a.State == AutoPaused && !run.Manual) {
		return ids.Nil, false, ErrNotLive
	}
	creator, err := s.currentActor(ctx, a.CreatedBy)
	if err != nil || creator.Kind != identity.KindHuman || creator.Halted || creator.State != identity.StateActive || creator.ArchivedAt != nil {
		reason := "creator is no longer active"
		if err != nil {
			reason = "creator cannot run automation: " + err.Error()
		}
		return ids.Nil, true, errors.New(reason)
	}
	if s.Channels == nil {
		return ids.Nil, false, ErrRoutineTarget
	}
	if ok, err := s.Channels.CanWrite(ctx, creator, a.Output.ChannelID); err != nil || !ok {
		return ids.Nil, true, errors.New("creator lost write access to the output channel")
	}
	if a.Trigger.Kind == TriggerMessage && a.Trigger.Message != nil {
		if ok, err := s.Channels.CanRead(ctx, creator, a.Trigger.Message.ChannelID); err != nil || !ok {
			return ids.Nil, true, errors.New("creator lost read access to the trigger channel")
		}
	}

	var trig triggerData
	_ = json.Unmarshal(run.Input, &trig)
	clientMsgID := "a-" + run.ID.String()

	switch a.Action.Kind {
	case ActionPostMessage:
		res, err := s.Channels.SendMessage(ctx, creator, conversation.SendInput{
			ChannelID: a.Output.ChannelID, ThreadRootID: a.Output.ThreadRootID,
			Body: a.Action.Body, ClientMsgID: clientMsgID,
		})
		if err != nil {
			return ids.Nil, false, err
		}
		return msgIDOf(res), false, nil

	case ActionAskAgent:
		body := "@" + a.Action.Agent + " " + strings.TrimSpace(a.Action.Prompt)
		if trig.Kind == TriggerMessage || trig.Kind == TriggerWebhook {
			data, _ := json.MarshalIndent(trig, "", "  ")
			body += "\n\n```json\n" + textutil.Clip(string(data), 3000) + "\n```"
		}
		res, err := s.Channels.SendMessage(ctx, creator, conversation.SendInput{
			ChannelID: a.Output.ChannelID, ThreadRootID: a.Output.ThreadRootID,
			Body: body, ClientMsgID: clientMsgID, Elaborate: true,
		})
		if err != nil {
			return ids.Nil, false, err
		}
		return msgIDOf(res), false, nil

	case ActionRunTool:
		if !creator.IsAdmin() {
			return ids.Nil, true, ErrAutoRunToolAdminOnly
		}
		res, err := s.Call(ctx, CallInput{
			Name:         GatewayName(a.Action.ConnectorSlug, a.Action.Tool),
			Args:         a.Action.Input,
			ChannelID:    a.Output.ChannelID,
			ThreadRootID: a.Output.ThreadRootID,
			Current:      func(cctx context.Context) (identity.Actor, error) { return s.currentActor(cctx, a.CreatedBy) },
			OnApprovalPending: func(_ ids.ID) {
				_ = s.Store.SetRoutineRunState(ctx, run.WorkspaceID, run.ID, RunAwaitingApproval)
			},
		})
		if err != nil {
			return ids.Nil, false, err
		}
		_ = s.Store.SetRoutineRunState(ctx, run.WorkspaceID, run.ID, RunRunning)
		text := strings.TrimSpace(res.Text)
		if text == "" {
			return ids.Nil, false, nil
		}
		if res.IsError {
			text = "⚠ " + textutil.Clip(text, 2000)
		}
		sent, err := s.Channels.SendMessage(ctx, creator, conversation.SendInput{
			ChannelID: a.Output.ChannelID, ThreadRootID: a.Output.ThreadRootID,
			Body: text, ClientMsgID: clientMsgID, Elaborate: true,
		})
		if err != nil {
			return ids.Nil, false, err
		}
		return msgIDOf(sent), false, nil

	default:
		return ids.Nil, false, ErrBadAutomationAction
	}
}

func msgIDOf(res conversation.SendResult) ids.ID {
	if res.Message == nil {
		return ids.Nil
	}
	return res.Message.ID
}
