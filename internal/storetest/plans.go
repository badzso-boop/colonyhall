// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/db"
)

// testPlans covers the plans store (the Focus plan, part 3): numbers unique
// in the workspace, the state columns, append-only revisions with the last
// and the last valid one, and delete requests decided once.
func testPlans(t *testing.T, b Backend) {
	f := setup(t, b)
	ctx := db.WithWorkspace(context.Background(), f.ws.ID)
	st := b.Plans
	root := conversation.Message{ID: gen.New(), WorkspaceID: f.ws.ID, ChannelID: f.channel.ID, AuthorID: f.human.ID, Kind: "text", Body: "plan", CreatedAt: t0}
	must(t, b.Conversation.InsertMessage(ctx, root))

	n, err := st.NextNumber(ctx, f.ws.ID)
	if err != nil || n != 1 {
		t.Fatalf("first number: %d %v", n, err)
	}
	p := plans.Plan{ID: gen.New(), WorkspaceID: f.ws.ID, Number: 1, Title: "Quiz results", Slug: "quiz-results", State: plans.StateDraft,
		ArchitectID: &f.agent.ID, ChannelID: f.channel.ID, ThreadRootID: root.ID, FilePath: plans.FilePathFor(1, "quiz-results"),
		PlanBranch: plans.BranchFor(1, "quiz-results"), CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.Insert(ctx, p))
	dup := p
	dup.ID = gen.New()
	if err := st.Insert(ctx, dup); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("the same number twice: %v, want ErrConflict", err)
	}
	if n, _ := st.NextNumber(ctx, f.ws.ID); n != 2 {
		t.Fatalf("next number: %d", n)
	}
	got, err := st.Get(ctx, f.ws.ID, p.ID)
	if err != nil || got.Number != 1 || got.ArchitectID == nil || *got.ArchitectID != f.agent.ID || got.ProjectID != nil ||
		got.FilePath != "docs/plans/p1-quiz-results.md" || got.PlanBranch != "docs/plan-p1-quiz-results" || got.PausedFrom != "" {
		t.Fatalf("Get: %+v %v", got, err)
	}
	if byNum, err := st.GetByNumber(ctx, f.ws.ID, 1); err != nil || byNum.ID != p.ID {
		t.Fatalf("GetByNumber: %+v %v", byNum, err)
	}
	if taken, err := st.ThreadTaken(ctx, f.ws.ID, p.ThreadRootID); err != nil || !taken {
		t.Fatalf("ThreadTaken of the plan's thread: %v %v", taken, err)
	}
	if taken, err := st.ThreadTaken(ctx, f.ws.ID, gen.New()); err != nil || taken {
		t.Fatalf("ThreadTaken of another thread: %v %v", taken, err)
	}
	if taken, err := st.ThreadTaken(ctx, gen.New(), p.ThreadRootID); err != nil || taken {
		t.Fatalf("ThreadTaken in another workspace: %v %v", taken, err)
	}
	if _, err := st.Get(ctx, gen.New(), p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Get in another workspace: %v", err)
	}

	at := t0.Add(time.Hour)
	got.State, got.PausedFrom, got.ReadyAt, got.ReadyBy, got.UpdatedAt = plans.StatePaused, plans.StateReady, &at, &f.human.ID, at
	must(t, st.UpdateState(ctx, got))
	again, _ := st.Get(ctx, f.ws.ID, p.ID)
	if again.State != plans.StatePaused || again.PausedFrom != plans.StateReady || again.ReadyAt == nil || !again.ReadyAt.Equal(at) ||
		again.ReadyBy == nil || *again.ReadyBy != f.human.ID {
		t.Fatalf("UpdateState: %+v", again)
	}
	proj := projects.Project{ID: gen.New(), WorkspaceID: f.ws.ID, Name: "planned-app", CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0}
	must(t, b.Projects.Insert(ctx, proj))
	later := at.Add(time.Minute)
	set := again
	set.ProjectID, set.UpdatedAt, set.State = &proj.ID, later, plans.StateDraft // State: SetProject writes only the project
	must(t, st.SetProject(ctx, set))
	if again, _ = st.Get(ctx, f.ws.ID, p.ID); again.ProjectID == nil || *again.ProjectID != proj.ID || !again.UpdatedAt.Equal(later) ||
		again.State != plans.StatePaused {
		t.Fatalf("SetProject: %+v", again)
	}
	missing := set
	missing.WorkspaceID = gen.New()
	if err := st.SetProject(ctx, missing); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("SetProject in another workspace: %v", err)
	}
	if list, err := st.List(ctx, f.ws.ID, plans.StatePaused, 10); err != nil || len(list) != 1 {
		t.Fatalf("List paused: %v %v", list, err)
	}
	if list, _ := st.List(ctx, f.ws.ID, plans.StateDraft, 10); len(list) != 0 {
		t.Fatalf("List draft: %v", list)
	}

	if _, err := st.LatestRevision(ctx, f.ws.ID, p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("no revision yet: %v", err)
	}
	r1 := plans.Revision{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, Revision: 1, CommitSHA: "abc1234", Content: "# P-1: x",
		Valid: true, Problems: []planfile.Problem{}, SubmittedBy: f.agent.ID, CreatedAt: t0}
	r2 := plans.Revision{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, Revision: 2, Content: "# P-1: y", Valid: false,
		Problems: []planfile.Problem{{Block: "b", Line: 3, Code: planfile.CodeChanged, Text: "changed"}}, SubmittedBy: f.human.ID, CreatedAt: at}
	must(t, st.InsertRevision(ctx, r1))
	must(t, st.InsertRevision(ctx, r2))
	if err := st.InsertRevision(ctx, plans.Revision{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, Revision: 2, Content: "z",
		Problems: []planfile.Problem{}, SubmittedBy: f.human.ID, CreatedAt: at}); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("revision 2 twice: %v", err)
	}
	if last, err := st.LatestRevision(ctx, f.ws.ID, p.ID); err != nil || last.Revision != 2 || last.Valid || len(last.Problems) != 1 || last.Problems[0].Line != 3 {
		t.Fatalf("LatestRevision: %+v %v", last, err)
	}
	if valid, err := st.LatestValidRevision(ctx, f.ws.ID, p.ID); err != nil || valid.Revision != 1 || valid.CommitSHA != "abc1234" || valid.Content != "# P-1: x" {
		t.Fatalf("LatestValidRevision: %+v %v", valid, err)
	}
	if one, err := st.GetRevision(ctx, f.ws.ID, p.ID, 2); err != nil || one.Content != "# P-1: y" {
		t.Fatalf("GetRevision: %+v %v", one, err)
	}
	if _, err := st.GetRevision(ctx, f.ws.ID, p.ID, 9); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("a missing revision: %v", err)
	}
	if list, err := st.ListRevisions(ctx, f.ws.ID, p.ID, 10); err != nil || len(list) != 2 || list[0].Revision != 2 || list[0].Content != "" || len(list[0].Problems) != 1 {
		t.Fatalf("ListRevisions: %+v %v", list, err)
	}

	q := plans.DeleteRequest{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, BlockIDs: []string{"a", "b"}, Reason: "not needed",
		RequestMessageID: root.ID, RequestedBy: f.agent.ID, State: plans.RequestPending, CreatedAt: t0}
	must(t, st.InsertDeleteRequest(ctx, q))
	if list, err := st.ListPendingDeleteRequests(ctx, f.ws.ID); err != nil || len(list) != 1 || list[0].ID != q.ID {
		t.Fatalf("pending: %v %v", list, err)
	}
	if list, err := st.ListPendingDeleteRequests(ctx, gen.New()); err != nil || len(list) != 0 {
		t.Fatalf("another workspace's pending requests: %v %v", list, err)
	}
	q.State, q.DecidedBy, q.DecidedAt = plans.RequestApproved, &f.human.ID, &at
	must(t, st.DecideDeleteRequest(ctx, q))
	q.State = plans.RequestRejected
	if err := st.DecideDeleteRequest(ctx, q); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("deciding twice: %v, want ErrConflict", err)
	}
	if got, err := st.GetDeleteRequest(ctx, f.ws.ID, q.ID); err != nil || got.State != plans.RequestApproved || len(got.BlockIDs) != 2 ||
		got.DecidedBy == nil || *got.DecidedBy != f.human.ID {
		t.Fatalf("GetDeleteRequest: %+v %v", got, err)
	}
	if list, err := st.ListDeleteRequests(ctx, f.ws.ID, p.ID); err != nil || len(list) != 1 {
		t.Fatalf("ListDeleteRequests: %v %v", list, err)
	}
	if list, err := st.ListPendingDeleteRequests(ctx, f.ws.ID); err != nil || len(list) != 0 {
		t.Fatalf("a decided request is not pending: %v %v", list, err)
	}
	if _, err := st.GetDeleteRequest(ctx, gen.New(), q.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("a request of another workspace: %v", err)
	}
}
