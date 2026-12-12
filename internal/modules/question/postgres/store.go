// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"colonyhall/internal/modules/question"
	"colonyhall/internal/modules/question/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements question.Store on Postgres.
type Store struct{ DB *db.Postgres }

var _ question.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

func toModel(r sqlcgen.Question) question.Question {
	var opts []string
	if len(r.Options) > 0 {
		opts = make([]string, len(r.Options))
		copy(opts, r.Options)
	} else {
		opts = []string{}
	}
	return question.Question{
		ID:            r.ID,
		Number:        int(r.Number),
		WorkspaceID:   r.WorkspaceID,
		AskedBy:       r.AskedBy,
		ToActorID:     r.ToActorID,
		ToHuman:       r.ToHuman,
		AllowExpire:   r.AllowExpire,
		ChannelID:     r.ChannelID,
		ThreadRootID:  r.ThreadRootID,
		Text:          r.Text,
		Options:       opts,
		DefaultOption: r.DefaultOption,
		Deadline:      r.Deadline,
		State:         r.State,
		Answer:        r.Answer,
		AnsweredBy:    r.AnsweredBy,
		CreatedAt:     r.CreatedAt,
		AnsweredAt:    r.AnsweredAt,
		EscalatedAt:   r.EscalatedAt,
		WithdrawnAt:   r.WithdrawnAt,
		ExpiredAt:     r.ExpiredAt,

		PlanID:         r.PlanID,
		WorkItemID:     r.WorkItemID,
		Routed:         r.Routed,
		Refs:           refsFrom(r.Refs),
		FromPlan:       r.FromPlan,
		EscalationNote: r.EscalationNote,
		MergedInto:     r.MergedInto,
		MergedAt:       r.MergedAt,
		FlaggedBy:      r.FlaggedBy,
		FlaggedAt:      r.FlaggedAt,
		FlagNote:       r.FlagNote,
	}
}

func refsFrom(raw []byte) []question.Ref {
	out := []question.Ref{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func (s *Store) Insert(ctx context.Context, q question.Question) error {
	opts := q.Options
	if opts == nil {
		opts = []string{}
	}
	_, err := s.q(ctx).InsertQuestion(ctx, sqlcgen.InsertQuestionParams{
		ID:            q.ID,
		Number:        int32(q.Number),
		WorkspaceID:   q.WorkspaceID,
		AskedBy:       q.AskedBy,
		ToActorID:     q.ToActorID,
		ToHuman:       q.ToHuman,
		ChannelID:     q.ChannelID,
		ThreadRootID:  q.ThreadRootID,
		Text:          q.Text,
		Options:       opts,
		DefaultOption: q.DefaultOption,
		Deadline:      q.Deadline,
		State:         q.State,
		CreatedAt:     q.CreatedAt,
		AllowExpire:   q.AllowExpire,
		PlanID:        q.PlanID,
		WorkItemID:    q.WorkItemID,
		Routed:        q.Routed,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return db.ErrConflict
		}
		return err
	}
	return nil
}

func (s *Store) NextNumber(ctx context.Context, workspaceID ids.ID) (int, error) {
	n, err := s.q(ctx).NextQuestionNumber(ctx, workspaceID)
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

func (s *Store) CountOpenByThreadAsker(ctx context.Context, threadRootID, askedBy ids.ID) (int, error) {
	c, err := s.q(ctx).CountOpenByThreadAsker(ctx, sqlcgen.CountOpenByThreadAskerParams{
		ThreadRootID: threadRootID,
		AskedBy:      askedBy,
	})
	if err != nil {
		return 0, err
	}
	return int(c), nil
}

func (s *Store) GetByID(ctx context.Context, id ids.ID) (question.Question, error) {
	r, err := s.q(ctx).GetQuestionByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return question.Question{}, db.ErrNotFound
	}
	if err != nil {
		return question.Question{}, err
	}
	return toModel(r), nil
}

func (s *Store) GetByNumber(ctx context.Context, workspaceID ids.ID, number int) (question.Question, error) {
	r, err := s.q(ctx).GetQuestionByNumber(ctx, sqlcgen.GetQuestionByNumberParams{
		WorkspaceID: workspaceID,
		Number:      int32(number),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return question.Question{}, db.ErrNotFound
	}
	if err != nil {
		return question.Question{}, err
	}
	return toModel(r), nil
}

func (s *Store) List(ctx context.Context, workspaceID ids.ID, state *string) ([]question.Question, error) {
	rows, err := s.q(ctx).ListQuestions(ctx, sqlcgen.ListQuestionsParams{
		WorkspaceID: workspaceID,
		State:       state,
	})
	if err != nil {
		return nil, err
	}
	out := make([]question.Question, 0, len(rows))
	for _, r := range rows {
		out = append(out, toModel(r))
	}
	return out, nil
}

func (s *Store) Answer(ctx context.Context, id ids.ID, answer string, answeredBy *ids.ID, answeredAt time.Time) (question.Question, bool, error) {
	r, err := s.q(ctx).AnswerQuestion(ctx, sqlcgen.AnswerQuestionParams{
		ID:         id,
		Answer:     &answer,
		AnsweredBy: answeredBy,
		AnsweredAt: &answeredAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return question.Question{}, false, nil
	}
	if err != nil {
		return question.Question{}, false, err
	}
	return toModel(r), true, nil
}

func (s *Store) Withdraw(ctx context.Context, id ids.ID, withdrawnAt time.Time) (question.Question, bool, error) {
	r, err := s.q(ctx).WithdrawQuestion(ctx, sqlcgen.WithdrawQuestionParams{
		ID:          id,
		WithdrawnAt: &withdrawnAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return question.Question{}, false, nil
	}
	if err != nil {
		return question.Question{}, false, err
	}
	return toModel(r), true, nil
}

func (s *Store) Escalate(ctx context.Context, id ids.ID, escalatedAt time.Time) (question.Question, bool, error) {
	r, err := s.q(ctx).EscalateQuestion(ctx, sqlcgen.EscalateQuestionParams{
		ID:          id,
		EscalatedAt: &escalatedAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return question.Question{}, false, nil
	}
	if err != nil {
		return question.Question{}, false, err
	}
	return toModel(r), true, nil
}

func (s *Store) Expire(ctx context.Context, id ids.ID, expiredAt time.Time) (question.Question, bool, error) {
	r, err := s.q(ctx).ExpireQuestion(ctx, sqlcgen.ExpireQuestionParams{
		ID:        id,
		ExpiredAt: &expiredAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return question.Question{}, false, nil
	}
	if err != nil {
		return question.Question{}, false, err
	}
	return toModel(r), true, nil
}

func (s *Store) Reopen(ctx context.Context, id ids.ID) error {
	_, err := s.q(ctx).ReopenQuestion(ctx, id)
	return err
}

func (s *Store) Due(ctx context.Context, escalateBefore, planEscalateBefore, deadlineBefore time.Time, limit int) ([]question.Question, error) {
	rows, err := s.q(ctx).ListDueQuestions(ctx, sqlcgen.ListDueQuestionsParams{
		EscalateBefore:     escalateBefore,
		PlanEscalateBefore: planEscalateBefore,
		DeadlineBefore:     deadlineBefore,
		MaxRows:            int32(limit),
	})
	if err != nil {
		return nil, err
	}
	return toModels(rows), nil
}

func toModels(rows []sqlcgen.Question) []question.Question {
	out := make([]question.Question, 0, len(rows))
	for _, r := range rows {
		out = append(out, toModel(r))
	}
	return out
}

func (s *Store) SetRefs(ctx context.Context, id ids.ID, refs []question.Ref, fromPlan bool) error {
	if refs == nil {
		refs = []question.Ref{}
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	return s.q(ctx).SetQuestionRefs(ctx, sqlcgen.SetQuestionRefsParams{ID: id, Refs: raw, FromPlan: fromPlan})
}

func (s *Store) EscalateToHumans(ctx context.Context, id ids.ID, note string, options []string, defaultOption *string, at time.Time) (question.Question, bool, error) {
	if options == nil {
		options = []string{}
	}
	r, err := s.q(ctx).EscalateQuestionToHumans(ctx, sqlcgen.EscalateQuestionToHumansParams{
		ID: id, EscalationNote: note, Options: options, DefaultOption: defaultOption, EscalatedAt: &at,
	})
	return one(r, err)
}

func (s *Store) Merge(ctx context.Context, id, into ids.ID, at time.Time) (question.Question, bool, error) {
	r, err := s.q(ctx).MergeQuestion(ctx, sqlcgen.MergeQuestionParams{ID: id, MergedInto: &into, MergedAt: &at})
	return one(r, err)
}

func (s *Store) MergedInto(ctx context.Context, id ids.ID) ([]question.Question, error) {
	rows, err := s.q(ctx).ListQuestionsMergedInto(ctx, &id)
	if err != nil {
		return nil, err
	}
	return toModels(rows), nil
}

// one maps a conditional update: no row is (Question{}, false, nil).
func one(r sqlcgen.Question, err error) (question.Question, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return question.Question{}, false, nil
	}
	if err != nil {
		return question.Question{}, false, err
	}
	return toModel(r), true, nil
}

func (s *Store) ListByPlan(ctx context.Context, workspaceID, planID ids.ID) ([]question.Question, error) {
	rows, err := s.q(ctx).ListPlanQuestions(ctx, sqlcgen.ListPlanQuestionsParams{WorkspaceID: workspaceID, PlanID: &planID})
	if err != nil {
		return nil, err
	}
	return toModels(rows), nil
}

func (s *Store) ListPlanAnswersSince(ctx context.Context, workspaceID ids.ID, since time.Time) ([]question.Question, error) {
	rows, err := s.q(ctx).ListPlanAnswersSince(ctx, sqlcgen.ListPlanAnswersSinceParams{WorkspaceID: workspaceID, Since: &since})
	if err != nil {
		return nil, err
	}
	return toModels(rows), nil
}

func (s *Store) Flag(ctx context.Context, id, by ids.ID, note string, at time.Time) (question.Question, bool, error) {
	return one(s.q(ctx).FlagQuestion(ctx, sqlcgen.FlagQuestionParams{ID: id, FlaggedBy: &by, FlaggedAt: &at, FlagNote: note}))
}
