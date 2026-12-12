// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package question

import (
	"context"
	"fmt"
	"strings"
	"time"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

// Question routing inside a Focus plan (docs/27 7.4): a worker's question
// goes to the orchestrator, who answers from the plan with verbatim quotes,
// escalates to a human, or merges it into an earlier question.

// checkRefs verifies the plan references of an answer. The orchestrator's
// answer to a plan question must cite the plan (ErrNoPlanRef otherwise):
// an answer that does not is no answer from the plan, the orchestrator
// escalates instead (7.4/2-3).
func (s *Service) checkRefs(ctx context.Context, by identity.Actor, q Question, refs []Ref) ([]Ref, bool, error) {
	orchestrator := q.PlanID != nil && by.Kind == identity.KindAgent && q.ToActorID != nil && *q.ToActorID == by.ID
	if len(refs) == 0 {
		if orchestrator {
			return nil, false, ErrNoPlanRef
		}
		return nil, false, nil
	}
	if q.PlanID == nil || s.Plans == nil {
		return nil, false, ErrNotPlanQuestion
	}
	if len(refs) > MaxRefs {
		return nil, false, fmt.Errorf("at most %d refs", MaxRefs)
	}
	out := make([]Ref, 0, len(refs))
	for _, r := range refs {
		quote := strings.TrimSpace(r.Quote)
		if quote == "" || strings.TrimSpace(r.Block) == "" {
			return nil, false, ErrNoPlanRef
		}
		if len(quote) > MaxQuote {
			return nil, false, fmt.Errorf("a quote is at most %d bytes", MaxQuote)
		}
		id, number, err := s.Plans.QuoteBlock(ctx, by, *q.PlanID, strings.TrimSpace(r.Block), quote)
		if err != nil {
			return nil, false, err
		}
		out = append(out, Ref{Block: id, Number: number, Quote: quote})
	}
	return out, orchestrator, nil
}

// refLines formats the refs under the answer in the thread.
func refLines(refs []Ref) string {
	var b strings.Builder
	for _, r := range refs {
		fmt.Fprintf(&b, "\n§%s: “%s”", r.Number, r.Quote)
	}
	return b.String()
}

// answerMerged gives the answer of q to the questions merged into it
// (7.4/5): each asker gets it in its own thread.
func (s *Service) answerMerged(ctx context.Context, by identity.Actor, q Question, ans string, refs []Ref, fromPlan bool) {
	merged, err := s.Store.MergedInto(ctx, q.ID)
	if err != nil {
		return
	}
	now := s.Clock.Now()
	for _, m := range merged {
		var msgID string
		res, err := s.Conversation.SendMessage(ctx, by, conversation.SendInput{
			ChannelID:      m.ChannelID,
			ThreadRootID:   m.ThreadRootID,
			Body:           fmt.Sprintf("%s answer (via %s): %s", m.FormattedNumber(), q.FormattedNumber(), ans) + refLines(refs),
			ClientMsgID:    fmt.Sprintf("q-merged-%s", m.ID),
			Elaborate:      true,
			NoThreadFollow: true,
		})
		if err == nil && res.Message != nil {
			msgID = res.Message.ID.String()
		}
		ev := Event{
			QuestionID: m.ID.String(), Number: m.Number, FormattedNumber: m.FormattedNumber(),
			AskedBy: m.AskedBy.String(), ChannelID: m.ChannelID.String(), ThreadRootID: m.ThreadRootID.String(),
			State: StateAnswered, Answer: ans, AnsweredBy: by.ID.String(), AnswerMessageID: msgID,
			Refs: refs, FromPlan: fromPlan, MergedInto: q.ID.String(),
		}.withPlan(m)
		_ = s.record(ctx, m.WorkspaceID, by.ID, EventAnswered, m.ID, ev, func(ctx context.Context) error {
			if _, ok, err := s.Store.Answer(ctx, m.ID, ans, &by.ID, now); err != nil || !ok {
				return err
			}
			if len(refs) > 0 {
				return s.Store.SetRefs(ctx, m.ID, refs, fromPlan)
			}
			return nil
		})
	}
}

// EscalateInput is the orchestrator's escalation to a human (7.4/3): a
// short question, 2-4 options and its suggested default.
type EscalateInput struct {
	Note          string
	Options       []string
	DefaultOption string
}

// Escalate sends a plan question to humans with the orchestrator's summary
// and suggestion. Only the orchestrator the question went to (or an admin)
// may escalate it.
func (s *Service) Escalate(ctx context.Context, by identity.Actor, questionRef string, in EscalateInput) (Question, error) {
	if by.Halted {
		return Question{}, ErrForbidden
	}
	q, err := s.resolve(ctx, by.WorkspaceID, questionRef)
	if err != nil {
		return Question{}, err
	}
	if q.PlanID == nil {
		return Question{}, ErrNotPlanQuestion
	}
	if q.State != StateOpen {
		return Question{}, ErrQuestionNotOpen
	}
	if !handles(by, q) {
		return Question{}, ErrForbidden
	}
	note := strings.TrimSpace(in.Note)
	if note == "" {
		return Question{}, ErrEmptyText
	}
	opts := []string{}
	for _, o := range in.Options {
		if o = strings.TrimSpace(o); o != "" {
			opts = append(opts, o)
		}
	}
	if len(opts) == 1 || len(opts) > 4 {
		return Question{}, fmt.Errorf("give 2-4 options, or none")
	}
	var def *string
	if d := strings.TrimSpace(in.DefaultOption); d != "" {
		if len(opts) > 0 && !contains(opts, d) {
			return Question{}, ErrInvalidOption
		}
		def = &d
	}
	if len(opts) == 0 {
		opts = q.Options
	}
	body := fmt.Sprintf("%s%s escalated by @%s: %s", s.adminMentions(ctx, q.WorkspaceID), q.FormattedNumber(), by.Handle, note)
	body += choiceLines(opts, def)
	return s.escalate(ctx, by, q, note, opts, def, body)
}

// escalateTimedOut sends a plan question to humans when the orchestrator
// did not answer within OrchestratorAnswerTimeout (7.4/6).
func (s *Service) escalateTimedOut(ctx context.Context, q Question, now time.Time) bool {
	asker, err := s.Directory.ActorByID(ctx, q.AskedBy)
	if err != nil {
		return false
	}
	note := fmt.Sprintf("the orchestrator did not answer within %d minutes", int(OrchestratorAnswerTimeout/time.Minute))
	body := fmt.Sprintf("%s%s: %s; escalated to humans.", s.adminMentions(ctx, q.WorkspaceID), q.FormattedNumber(), note)
	_, err = s.escalate(ctx, asker, q, note, q.Options, q.DefaultOption, body)
	return err == nil
}

func (s *Service) escalate(ctx context.Context, by identity.Actor, q Question, note string, opts []string, def *string, body string) (Question, error) {
	now := s.Clock.Now()
	var updated Question
	ev := Event{
		QuestionID: q.ID.String(), Number: q.Number, FormattedNumber: q.FormattedNumber(),
		AskedBy: q.AskedBy.String(), ToHuman: true, ChannelID: q.ChannelID.String(), ThreadRootID: q.ThreadRootID.String(),
		Text: q.Text, Options: opts, State: StateEscalated, EscalationNote: note,
	}.withPlan(q)
	if def != nil {
		ev.DefaultOption = *def
	}
	err := s.record(ctx, q.WorkspaceID, by.ID, EventEscalated, q.ID, ev, func(ctx context.Context) error {
		u, ok, err := s.Store.EscalateToHumans(ctx, q.ID, note, opts, def, now)
		if err != nil {
			return err
		}
		if !ok {
			return ErrQuestionNotOpen
		}
		updated = u
		return nil
	})
	if err != nil {
		return Question{}, err
	}
	_, _ = s.Conversation.SendMessage(ctx, by, conversation.SendInput{
		ChannelID:    q.ChannelID,
		ThreadRootID: q.ThreadRootID,
		Body:         body,
		ClientMsgID:  fmt.Sprintf("q-esc-%s", q.ID),
		Elaborate:    true,
	})
	return updated, nil
}

// Merge ties a plan question to an earlier open question of the same plan
// (7.4/5): humans see one card, and its answer reaches both askers.
func (s *Service) Merge(ctx context.Context, by identity.Actor, questionRef, intoRef string) (Question, error) {
	if by.Halted {
		return Question{}, ErrForbidden
	}
	q, err := s.resolve(ctx, by.WorkspaceID, questionRef)
	if err != nil {
		return Question{}, err
	}
	into, err := s.resolve(ctx, by.WorkspaceID, intoRef)
	if err != nil {
		return Question{}, err
	}
	if q.PlanID == nil || into.PlanID == nil || *q.PlanID != *into.PlanID || q.ID == into.ID || q.Closed() || into.Closed() {
		return Question{}, ErrMergeMismatch
	}
	if !handles(by, q) {
		return Question{}, ErrForbidden
	}
	now := s.Clock.Now()
	var updated Question
	ev := Event{
		QuestionID: q.ID.String(), Number: q.Number, FormattedNumber: q.FormattedNumber(),
		AskedBy: q.AskedBy.String(), ChannelID: q.ChannelID.String(), ThreadRootID: q.ThreadRootID.String(),
		State: StateMerged, MergedInto: into.ID.String(),
	}.withPlan(q)
	err = s.record(ctx, q.WorkspaceID, by.ID, EventMerged, q.ID, ev, func(ctx context.Context) error {
		u, ok, err := s.Store.Merge(ctx, q.ID, into.ID, now)
		if err != nil {
			return err
		}
		if !ok {
			return ErrQuestionNotOpen
		}
		updated = u
		return nil
	})
	if err != nil {
		return Question{}, err
	}
	_, _ = s.Conversation.SendMessage(ctx, by, conversation.SendInput{
		ChannelID:      q.ChannelID,
		ThreadRootID:   q.ThreadRootID,
		Body:           fmt.Sprintf("%s is the same question as %s; its answer will reach you too.", q.FormattedNumber(), into.FormattedNumber()),
		ClientMsgID:    fmt.Sprintf("q-merge-%s", q.ID),
		Elaborate:      true,
		NoThreadFollow: true,
	})
	return updated, nil
}

// handles reports whether by may escalate or merge q: the orchestrator the
// question went to, or a human admin.
func handles(by identity.Actor, q Question) bool {
	if by.Kind == identity.KindHuman && by.IsAdmin() {
		return true
	}
	return q.ToActorID != nil && *q.ToActorID == by.ID
}

func (s *Service) adminMentions(ctx context.Context, workspaceID ids.ID) string {
	admins, _ := s.Directory.Admins(ctx, workspaceID)
	var b strings.Builder
	for _, a := range admins {
		b.WriteString("@" + a.Handle + " ")
	}
	return b.String()
}

func choiceLines(opts []string, def *string) string {
	out := ""
	if len(opts) > 0 {
		out += "\nOptions: " + strings.Join(opts, ", ")
	}
	if def != nil {
		out += "\nSuggested: " + *def
	}
	return out
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ListByPlan lists the questions of a Focus plan for its Questions tab
// (docs/27 12.3). Everyone in the workspace reads the plans.
func (s *Service) ListByPlan(ctx context.Context, by identity.Actor, planID ids.ID) ([]Question, error) {
	return s.Store.ListByPlan(ctx, by.WorkspaceID, planID)
}

// PlanAnswersSince lists the answers given from a plan at or after since,
// across the workspace's plans, for the daily digest card (7.4/8). Only a
// person reads the digest.
func (s *Service) PlanAnswersSince(ctx context.Context, by identity.Actor, since time.Time) ([]Question, error) {
	if by.Kind == identity.KindAgent {
		return nil, nil
	}
	return s.Store.ListPlanAnswersSince(ctx, by.WorkspaceID, since)
}

// Flag marks an orchestrator's answer from the plan wrong (7.4/8): a human
// does it from the daily digest or the Questions tab. The orchestrator gets
// it back in the question's thread to rethink the affected task; the mark
// is the "orchestrator accuracy" metric of the 16.0 gate.
func (s *Service) Flag(ctx context.Context, by identity.Actor, questionRef, note string) (Question, error) {
	if by.Halted || by.Kind == identity.KindAgent {
		return Question{}, ErrForbidden
	}
	q, err := s.resolve(ctx, by.WorkspaceID, questionRef)
	if err != nil {
		return Question{}, err
	}
	if q.PlanID == nil {
		return Question{}, ErrNotPlanQuestion
	}
	note = strings.TrimSpace(note)
	if len(note) > MaxFlagNote {
		return Question{}, fmt.Errorf("the note is at most %d bytes", MaxFlagNote)
	}
	if q.State != StateAnswered || !q.FromPlan || q.FlaggedAt != nil {
		return Question{}, ErrNotFlaggable
	}
	now := s.Clock.Now()
	var out Question
	ev := Event{
		QuestionID: q.ID.String(), Number: q.Number, FormattedNumber: q.FormattedNumber(),
		AskedBy: q.AskedBy.String(), ChannelID: q.ChannelID.String(), ThreadRootID: q.ThreadRootID.String(),
		State: q.State, FromPlan: true, FlaggedBy: by.ID.String(), FlagNote: note,
	}.withPlan(q)
	err = s.record(ctx, q.WorkspaceID, by.ID, EventFlagged, q.ID, ev, func(ctx context.Context) error {
		updated, ok, err := s.Store.Flag(ctx, q.ID, by.ID, note, now)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFlaggable
		}
		out = updated
		return nil
	})
	if err != nil {
		return Question{}, err
	}
	s.notifyFlag(ctx, by, out)
	return out, nil
}

// notifyFlag tells the orchestrator who answered in the question's thread
// (the task's thread) that the answer was marked wrong.
func (s *Service) notifyFlag(ctx context.Context, by identity.Actor, q Question) {
	mention := ""
	if q.AnsweredBy != nil {
		if orch, err := s.Directory.ActorByID(ctx, *q.AnsweredBy); err == nil && orch.Handle != "" {
			mention = "@" + orch.Handle + " "
		}
	}
	body := fmt.Sprintf("%s@%s marked the answer to %s wrong. Please rethink the affected task and answer again or escalate.", mention, by.Handle, q.FormattedNumber())
	if q.FlagNote != "" {
		body += "\nNote: " + q.FlagNote
	}
	_, _ = s.Conversation.SendMessage(ctx, by, conversation.SendInput{
		ChannelID:      q.ChannelID,
		ThreadRootID:   q.ThreadRootID,
		Body:           body,
		ClientMsgID:    fmt.Sprintf("q-flag-%s", q.ID),
		Elaborate:      true,
		NoThreadFollow: true,
	})
}
