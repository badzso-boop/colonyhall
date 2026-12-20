// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"colonyhall/internal/modules/approval"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/schedule"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// DescribeAutomationTrigger renders a trigger in plain words matching the web
// builder's rule descriptions (web/src/features/schedules/rule.ts).
func DescribeAutomationTrigger(tr AutomationTrigger, channelName string) string {
	switch tr.Kind {
	case TriggerCron:
		desc := describeCronPlain(tr.Cron)
		if tr.Timezone != "" {
			return fmt.Sprintf("%s (%s)", desc, tr.Timezone)
		}
		return desc
	case TriggerAt:
		if tr.At == nil {
			return "Once"
		}
		zone := tr.Timezone
		if zone == "" {
			zone = schedule.DefaultTimezone
		}
		t := *tr.At
		if loc, err := time.LoadLocation(zone); err == nil {
			t = t.In(loc)
		}
		return fmt.Sprintf("Once: %s (%s)", t.Format("2006-01-02 15:04"), zone)
	case TriggerMessage:
		place := "#" + channelName
		if channelName == "" && tr.Message != nil {
			place = tr.Message.ChannelID.String()
		}
		if tr.Message != nil && tr.Message.Contains != "" {
			return fmt.Sprintf("When a message in %s contains %q", place, tr.Message.Contains)
		}
		return fmt.Sprintf("When a message is posted in %s", place)
	case TriggerWebhook:
		return "When a webhook POST is received"
	default:
		return tr.Kind
	}
}

func describeCronPlain(expr string) string {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return fmt.Sprintf("Custom timing (%s)", expr)
	}
	minN, errM := strconv.Atoi(fields[0])
	hourN, errH := strconv.Atoi(fields[1])
	if errM != nil || errH != nil || minN < 0 || minN > 59 || hourN < 0 || hourN > 23 {
		return fmt.Sprintf("Custom timing (%s)", expr)
	}
	hhmm := fmt.Sprintf("%02d:%02d", hourN, minN)
	dom, mon, dow := fields[2], fields[3], fields[4]
	if dom == "*" && mon == "*" && dow == "*" {
		return fmt.Sprintf("Every day at %s", hhmm)
	}
	if dom == "*" && mon == "*" && dow == "1-5" {
		return fmt.Sprintf("Every weekday at %s", hhmm)
	}
	if dom == "*" && mon == "*" {
		names := map[string]string{"0": "Sun", "7": "Sun", "1": "Mon", "2": "Tue", "3": "Wed", "4": "Thu", "5": "Fri", "6": "Sat"}
		var days []string
		ok := true
		for _, part := range strings.Split(dow, ",") {
			if n, found := names[part]; found {
				days = append(days, n)
			} else {
				ok = false
				break
			}
		}
		if ok && len(days) > 0 {
			return fmt.Sprintf("Weekly on %s at %s", strings.Join(days, ", "), hhmm)
		}
	}
	if mon == "*" && dow == "*" {
		if d, err := strconv.Atoi(dom); err == nil && d >= 1 && d <= 31 {
			return fmt.Sprintf("On day %d of every month at %s", d, hhmm)
		}
	}
	return fmt.Sprintf("Custom timing (%s)", expr)
}

func (s *Service) formatDraftApprovalCard(ctx context.Context, op, title string, targetID ids.ID, tr AutomationTrigger, ac AutomationAction, out AutomationOutput, now time.Time) string {
	var b strings.Builder
	switch op {
	case DraftOpCreate:
		b.WriteString("Draft automation: ")
	case DraftOpUpdate:
		fmt.Fprintf(&b, "Propose change to automation %s: ", targetID)
	case DraftOpDelete:
		fmt.Fprintf(&b, "Propose deleting automation %s: ", targetID)
	}
	b.WriteString(title)
	b.WriteString("\n")

	triggerChannelName := ""
	if tr.Message != nil && s.Channels != nil {
		if ch, err := s.Channels.ChannelByID(ctx, tr.Message.ChannelID); err == nil {
			triggerChannelName = ch.Name
		}
	}
	fmt.Fprintf(&b, "When: %s\n", DescribeAutomationTrigger(tr, triggerChannelName))

	// Show the next 3 runs for scheduled triggers.
	switch tr.Kind {
	case TriggerCron:
		if runs, err := schedule.NextRuns(tr.Cron, tr.Timezone, now, DraftPreviewRuns); err == nil && len(runs) > 0 {
			loc, err := time.LoadLocation(tr.Timezone)
			b.WriteString("Next 3 runs:\n")
			for _, r := range runs {
				if err == nil {
					r = r.In(loc)
				}
				fmt.Fprintf(&b, "- %s\n", r.Format("2006-01-02 15:04 MST"))
			}
		}
	case TriggerAt:
		if tr.At != nil {
			t := *tr.At
			if loc, err := time.LoadLocation(tr.Timezone); err == nil {
				t = t.In(loc)
			}
			fmt.Fprintf(&b, "Next run:\n- %s\n", t.Format("2006-01-02 15:04 MST"))
		}
	}

	switch ac.Kind {
	case ActionPostMessage:
		fmt.Fprintf(&b, "Action: Post message — %s\n", textutil.Clip(ac.Body, 400))
	case ActionAskAgent:
		fmt.Fprintf(&b, "Action: Ask @%s — %s\n", ac.Agent, textutil.Clip(ac.Prompt, 400))
	case ActionRunTool:
		fmt.Fprintf(&b, "Action: Run tool %s__%s with %s\n", ac.ConnectorSlug, ac.Tool, textutil.Clip(string(ac.Input), 400))
	}

	outName := out.ChannelID.String()
	if s.Channels != nil {
		if ch, err := s.Channels.ChannelByID(ctx, out.ChannelID); err == nil {
			outName = "#" + ch.Name
		}
	}
	fmt.Fprintf(&b, "Where: %s", outName)
	if out.ThreadRootID != ids.Nil {
		fmt.Fprintf(&b, " (thread %s)", out.ThreadRootID)
	}
	return b.String()
}

// DraftAutomation lets an agent draft a new automation and posts an approval
// card in the agent's current conversation. The draft never runs until a human
// approves it; approving makes the approver the owner (created_by) and sets state=active.
func (s *Service) DraftAutomation(ctx context.Context, agent identity.Actor, convChannelID, convThreadID ids.ID, in AutomationInput) (Automation, error) {
	if agent.Kind != identity.KindAgent || agent.Halted {
		return Automation{}, ErrAgentOnly
	}
	if convChannelID == ids.Nil {
		return Automation{}, ErrNoChannel
	}
	now := s.Clock.Now()
	openCount, err := s.Store.CountOpenDraftsByAgent(ctx, agent.WorkspaceID, agent.ID, now)
	if err != nil {
		return Automation{}, err
	}
	if openCount >= MaxOpenDraftsPerAgent {
		return Automation{}, ErrDraftLimitReached
	}
	title, tr, _, ac, out, err := s.validateAutomationInput(ctx, agent, in, now)
	if err != nil {
		return Automation{}, err
	}
	card := s.formatDraftApprovalCard(ctx, DraftOpCreate, title, ids.Nil, tr, ac, out, now)
	req, err := s.Approvals.CreateRequest(ctx, agent, approval.CreateInput{
		ChannelID: convChannelID, ThreadRootID: convThreadID,
		ToolName: "automation_draft", Input: card, Timeout: DraftExpiry,
	})
	if err != nil {
		return Automation{}, err
	}
	exp := now.Add(DraftExpiry)
	draft := Automation{
		ID:          s.IDs.New(),
		WorkspaceID: agent.WorkspaceID,
		CreatedBy:   agent.ID, // replaced by the human approver on approval
		DraftedBy:   agent.ID,
		Title:       title,
		State:       AutoDraft,
		Trigger:     tr,
		Action:      ac,
		Output:      out,
		DraftOp:     DraftOpCreate,
		ApprovalID:  req.ID,
		ExpiresAt:   &exp,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.Store.InsertAutomation(ctx, draft); err != nil {
		return Automation{}, err
	}
	return draft, nil
}

// ProposeAutomationChange creates a draft referencing targetID; approving applies
// the proposed fields to targetID.
func (s *Service) ProposeAutomationChange(ctx context.Context, agent identity.Actor, convChannelID, convThreadID, targetID ids.ID, in AutomationInput) (Automation, error) {
	if agent.Kind != identity.KindAgent || agent.Halted {
		return Automation{}, ErrAgentOnly
	}
	if convChannelID == ids.Nil {
		return Automation{}, ErrNoChannel
	}
	target, err := s.Store.GetAutomation(ctx, agent.WorkspaceID, targetID)
	if err != nil {
		return Automation{}, notFound(err)
	}
	if target.State == AutoDraft || target.State == AutoDeleted {
		return Automation{}, ErrAutoNotEditable
	}
	now := s.Clock.Now()
	openCount, err := s.Store.CountOpenDraftsByAgent(ctx, agent.WorkspaceID, agent.ID, now)
	if err != nil {
		return Automation{}, err
	}
	if openCount >= MaxOpenDraftsPerAgent {
		return Automation{}, ErrDraftLimitReached
	}
	// Fill omitted fields from target so partial change proposals work cleanly.
	if strings.TrimSpace(in.Title) == "" {
		in.Title = target.Title
	}
	if strings.TrimSpace(in.Trigger.Kind) == "" {
		in.Trigger = target.Trigger
	}
	if strings.TrimSpace(in.Action.Kind) == "" {
		in.Action = target.Action
	}
	if in.Output.ChannelID == ids.Nil {
		in.Output = target.Output
	}
	title, tr, _, ac, out, err := s.validateAutomationInput(ctx, agent, in, now)
	if err != nil {
		return Automation{}, err
	}
	card := s.formatDraftApprovalCard(ctx, DraftOpUpdate, title, target.ID, tr, ac, out, now)
	req, err := s.Approvals.CreateRequest(ctx, agent, approval.CreateInput{
		ChannelID: convChannelID, ThreadRootID: convThreadID,
		ToolName: "automation_propose_change", Input: card, Timeout: DraftExpiry,
	})
	if err != nil {
		return Automation{}, err
	}
	exp := now.Add(DraftExpiry)
	draft := Automation{
		ID:                 s.IDs.New(),
		WorkspaceID:        agent.WorkspaceID,
		CreatedBy:          agent.ID,
		DraftedBy:          agent.ID,
		Title:              title,
		State:              AutoDraft,
		Trigger:            tr,
		Action:             ac,
		Output:             out,
		DraftOp:            DraftOpUpdate,
		TargetAutomationID: target.ID,
		ApprovalID:         req.ID,
		ExpiresAt:          &exp,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.Store.InsertAutomation(ctx, draft); err != nil {
		return Automation{}, err
	}
	return draft, nil
}

// ProposeAutomationDelete creates a delete proposal draft referencing targetID;
// approving soft-deletes targetID and revokes its schedule and webhook.
func (s *Service) ProposeAutomationDelete(ctx context.Context, agent identity.Actor, convChannelID, convThreadID, targetID ids.ID) (Automation, error) {
	if agent.Kind != identity.KindAgent || agent.Halted {
		return Automation{}, ErrAgentOnly
	}
	if convChannelID == ids.Nil {
		return Automation{}, ErrNoChannel
	}
	target, err := s.Store.GetAutomation(ctx, agent.WorkspaceID, targetID)
	if err != nil {
		return Automation{}, notFound(err)
	}
	if target.State == AutoDraft || target.State == AutoDeleted {
		return Automation{}, ErrAutoNotEditable
	}
	now := s.Clock.Now()
	openCount, err := s.Store.CountOpenDraftsByAgent(ctx, agent.WorkspaceID, agent.ID, now)
	if err != nil {
		return Automation{}, err
	}
	if openCount >= MaxOpenDraftsPerAgent {
		return Automation{}, ErrDraftLimitReached
	}
	card := s.formatDraftApprovalCard(ctx, DraftOpDelete, target.Title, target.ID, target.Trigger, target.Action, target.Output, now)
	req, err := s.Approvals.CreateRequest(ctx, agent, approval.CreateInput{
		ChannelID: convChannelID, ThreadRootID: convThreadID,
		ToolName: "automation_propose_delete", Input: card, Timeout: DraftExpiry,
	})
	if err != nil {
		return Automation{}, err
	}
	exp := now.Add(DraftExpiry)
	draft := Automation{
		ID:                 s.IDs.New(),
		WorkspaceID:        agent.WorkspaceID,
		CreatedBy:          agent.ID,
		DraftedBy:          agent.ID,
		Title:              target.Title,
		State:              AutoDraft,
		Trigger:            target.Trigger,
		Action:             target.Action,
		Output:             target.Output,
		DraftOp:            DraftOpDelete,
		TargetAutomationID: target.ID,
		ApprovalID:         req.ID,
		ExpiresAt:          &exp,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.Store.InsertAutomation(ctx, draft); err != nil {
		return Automation{}, err
	}
	return draft, nil
}

// ListAgentDraftedAutomations returns every automation drafted by this agent with its state.
func (s *Service) ListAgentDraftedAutomations(ctx context.Context, agent identity.Actor) ([]AutomationView, error) {
	if agent.Kind != identity.KindAgent {
		return nil, ErrAgentOnly
	}
	list, err := s.Store.ListAutomationsByDrafter(ctx, agent.WorkspaceID, agent.ID)
	if err != nil {
		return nil, err
	}
	out := make([]AutomationView, 0, len(list))
	for _, a := range list {
		out = append(out, s.viewAutomation(ctx, a))
	}
	return out, nil
}

// ExpireDraftAutomations marks expired agent drafts as deleted (called from maintenance).
func (s *Service) ExpireDraftAutomations(ctx context.Context) (int64, error) {
	return s.Store.ExpireDraftAutomations(ctx, s.Clock.Now())
}

// onApprovalDecided activates or applies an agent-drafted automation when its
// approval card is decided by a human. Each mutation runs atomically inside
// s.Tx.InTx and notifies subscribers only after the transaction commits.
func (s *Service) onApprovalDecided(ctx context.Context, workspaceID ids.ID, p approval.ApprovalDecided) error {
	appID, err := ids.Parse(p.ApprovalID)
	if err != nil || appID == ids.Nil {
		return nil
	}
	draft, err := s.Store.GetAutomationByApproval(ctx, workspaceID, appID)
	if err != nil || draft.State != AutoDraft {
		return nil
	}
	now := s.Clock.Now()
	if p.State != approval.StateAllowed {
		return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
	}
	if draft.ExpiresAt != nil && !draft.ExpiresAt.After(now) {
		return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
	}
	approverID, err := ids.Parse(p.DecidedBy)
	if err != nil || approverID == ids.Nil {
		return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
	}
	approver, err := s.currentActor(ctx, approverID)
	if err != nil || approver.Kind != identity.KindHuman {
		return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
	}

	switch draft.DraftOp {
	case DraftOpCreate:
		if draft.Action.Kind == ActionRunTool && !approver.IsAdmin() {
			return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
		}
		if s.Channels != nil {
			if ok, err := s.Channels.CanWrite(ctx, approver, draft.Output.ChannelID); err != nil || !ok {
				return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
			}
		}
		_, next, err := normalizeAutomationTrigger(draft.Trigger, now)
		if err != nil {
			return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
		}
		var seq int64
		err = s.Tx.InTx(ctx, func(ctx context.Context) error {
			// For webhook triggers drafted by an agent, create the routine state
			// without a token so no unusable secret is discarded; the approver
			// creates the one-time address from the Schedules page.
			st := RoutineState{
				ID:           s.IDs.New(),
				WorkspaceID:  workspaceID,
				AutomationID: draft.ID,
				Routine:      "automation",
				NextRunAt:    next,
			}
			if err := s.Store.UpsertAutomationRoutineState(ctx, st); err != nil {
				return err
			}
			if err := s.Store.ActivateDraftAutomation(ctx, workspaceID, draft.ID, approver.ID, now); err != nil {
				return err
			}
			payload := AutomationChanged{
				AutomationID: draft.ID.String(), Title: draft.Title, State: AutoActive,
				TriggerKind: draft.Trigger.Kind, ActionKind: draft.Action.Kind,
			}
			if next != nil {
				payload.NextRunAt = next.Format(time.RFC3339)
			}
			var err error
			seq, err = s.emit(ctx, approver, EventAutomationCreated, "automation", draft.ID, payload)
			return err
		})
		if err != nil {
			return err
		}
		s.notify(seq)
		return nil

	case DraftOpUpdate:
		target, err := s.Store.GetAutomation(ctx, workspaceID, draft.TargetAutomationID)
		if err != nil || target.State == AutoDeleted {
			return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
		}
		if target.CreatedBy != approver.ID && !approver.IsAdmin() {
			return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
		}
		if draft.Action.Kind == ActionRunTool && !approver.IsAdmin() {
			return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
		}
		_, next, err := normalizeAutomationTrigger(draft.Trigger, now)
		if err != nil {
			return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
		}
		target.Title = draft.Title
		target.Trigger = draft.Trigger
		target.Action = draft.Action
		target.Output = draft.Output
		target.UpdatedAt = now
		stateNext := next
		if target.State == AutoPaused {
			stateNext = nil
		}
		var seq int64
		err = s.Tx.InTx(ctx, func(ctx context.Context) error {
			st, stErr := s.Store.GetRoutineStateByAutomation(ctx, workspaceID, target.ID)
			if stErr != nil {
				st = RoutineState{ID: s.IDs.New(), WorkspaceID: workspaceID, AutomationID: target.ID, Routine: "automation"}
			}
			st.NextRunAt = stateNext
			if err := s.Store.UpsertAutomationRoutineState(ctx, st); err != nil {
				return err
			}
			if err := s.Store.UpdateAutomation(ctx, target); err != nil {
				return err
			}
			if err := s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now); err != nil {
				return err
			}
			var err error
			seq, err = s.emit(ctx, approver, EventAutomationUpdated, "automation", target.ID, AutomationChanged{
				AutomationID: target.ID.String(), Title: target.Title, State: target.State,
			})
			return err
		})
		if err != nil {
			return err
		}
		s.notify(seq)
		return nil

	case DraftOpDelete:
		target, err := s.Store.GetAutomation(ctx, workspaceID, draft.TargetAutomationID)
		if err != nil || target.State == AutoDeleted {
			return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
		}
		if target.CreatedBy != approver.ID && !approver.IsAdmin() {
			return s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now)
		}
		var seq int64
		err = s.Tx.InTx(ctx, func(ctx context.Context) error {
			if st, err := s.Store.GetRoutineStateByAutomation(ctx, workspaceID, target.ID); err == nil {
				if err := s.Store.SetRoutineNext(ctx, workspaceID, st.ID, nil, st.LastRunAt); err != nil {
					return err
				}
				if len(st.WebhookTokenHash) > 0 {
					if err := s.Store.SetRoutineWebhook(ctx, workspaceID, st.ID, nil); err != nil {
						return err
					}
				}
			}
			if err := s.Store.DeleteAutomation(ctx, workspaceID, target.ID, now); err != nil {
				return err
			}
			if err := s.Store.DeleteAutomation(ctx, workspaceID, draft.ID, now); err != nil {
				return err
			}
			var err error
			seq, err = s.emit(ctx, approver, EventAutomationDeleted, "automation", target.ID, AutomationChanged{
				AutomationID: target.ID.String(), Title: target.Title, State: AutoDeleted,
			})
			return err
		})
		if err != nil {
			return err
		}
		s.notify(seq)
		return nil
	}
	return nil
}

// ResolveChannelID looks up a channel UUID from either a UUID string or "#name" / "name".
func (s *Service) ResolveChannelID(ctx context.Context, by identity.Actor, ref string) (ids.ID, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ids.Nil, nil
	}
	if id, err := ids.Parse(ref); err == nil {
		return id, nil
	}
	if s.Channels == nil {
		return ids.Nil, ErrRoutineTarget
	}
	return s.Channels.ChannelIDByName(ctx, by, strings.TrimPrefix(ref, "#"))
}

// ParseAutomationAt parses RFC 3339 or local YYYY-MM-DD HH:MM in zone.
func ParseAutomationAt(s, zone string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return &t, nil
	}
	if zone == "" {
		zone = schedule.DefaultTimezone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, schedule.ErrBadZone
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006.01.02 15:04", "2006.01.02. 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return &t, nil
		}
	}
	return nil, schedule.ErrBadTime
}

// MarshalJSONObj converts a map into a JSON object raw message.
func MarshalJSONObj(m map[string]any) json.RawMessage {
	if len(m) == 0 {
		return json.RawMessage(`{}`)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}
