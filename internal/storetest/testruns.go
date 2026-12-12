// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package storetest

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/modules/files"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// testTestRuns covers the testruns store (Focus plan, docs/27 §10.5).
func testTestRuns(t *testing.T, b Backend) {
	ctx := context.Background()
	f := setup(t, b)
	ctx = db.WithWorkspace(ctx, f.ws.ID)
	st := b.TestRuns

	host := hosts.Host{ID: gen.New(), WorkspaceID: f.ws.ID, Name: "laptop", Color: "blue", TokenHash: hosts.Hash("colh_tr"),
		State: hosts.StateApproved, CreatedBy: f.human.ID, CreatedAt: t0,
		Report: hosts.Report{Roots: []string{}, Clients: []hosts.Client{}, Rejected: []hosts.Rejected{}}}
	must(t, b.Hosts.CreateHost(ctx, host))
	// test_run.project_id is a foreign key (migration 00081).
	project := gen.New()
	must(t, b.Projects.Insert(ctx, projects.Project{ID: project, WorkspaceID: f.ws.ID, Name: "tested-app",
		CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0}))

	started := t0.Add(time.Minute)
	run1 := testruns.Run{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: project, Source: testruns.SourceGuard,
		HostID: host.ID, RequestedBy: f.agent.ID, RunnerID: f.agent.ID, Ref: "colony/bot/x", Commit: "abc123",
		Level: testruns.LevelUnit, Command: "go test -json ./...", Format: "go-json", Status: testruns.StatusRunning,
		CreatedAt: t0, StartedAt: &started}
	must(t, st.InsertRun(ctx, run1))
	if err := st.InsertRun(ctx, run1); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("duplicate run: %v, want ErrConflict", err)
	}
	got, err := st.GetRun(ctx, f.ws.ID, run1.ID)
	must(t, err)
	if !reflect.DeepEqual(utcRun(got), utcRun(run1)) {
		t.Fatalf("run round trip:\n got %+v\nwant %+v", got, run1)
	}
	if _, err := st.GetRun(ctx, f.ws.ID, gen.New()); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing run: %v", err)
	}

	cases := []testruns.CaseResult{
		{ID: gen.New(), WorkspaceID: f.ws.ID, RunID: run1.ID, Seq: 1, File: "p", Name: "TestA", Status: testruns.CasePassed, DurationMS: 5, CreatedAt: t0},
		{ID: gen.New(), WorkspaceID: f.ws.ID, RunID: run1.ID, Seq: 2, File: "p", Name: "TestB", Status: testruns.CaseFailed,
			Message: "boom", Location: "a_test.go:3", Retried: true, CreatedAt: t0,
			Attachments: []testruns.Attachment{{Name: "screenshot", ContentType: "image/png", FileID: gen.New()}}},
		{ID: gen.New(), WorkspaceID: f.ws.ID, RunID: run1.ID, Seq: 3, File: "p", Name: "TestC", Status: testruns.CaseSkipped, CreatedAt: t0},
	}
	must(t, st.InsertCases(ctx, cases))
	dup := cases[0]
	dup.ID, dup.Seq = gen.New(), 4
	if err := st.InsertCases(ctx, []testruns.CaseResult{dup}); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("duplicate case: %v, want ErrConflict", err)
	}
	listed, err := st.ListCases(ctx, f.ws.ID, run1.ID)
	must(t, err)
	if !reflect.DeepEqual(utcCases(listed), utcCases(cases)) {
		t.Fatalf("cases round trip:\n got %+v\nwant %+v", listed, cases)
	}
	counts, err := st.CountCases(ctx, f.ws.ID, run1.ID)
	must(t, err)
	if counts != (testruns.Counts{Total: 3, Passed: 1, Failed: 1, Skipped: 1}) {
		t.Fatalf("counts = %+v", counts)
	}

	// Only the state fields change.
	finished := t0.Add(2 * time.Minute)
	exit := 1
	upd := run1
	upd.Status, upd.ExitCode, upd.FinishedAt, upd.DurationMS = testruns.StatusFailed, &exit, &finished, 60000
	upd.Counts = testruns.Counts{Total: 3, Passed: 1, Failed: 1, Skipped: 1, Flaky: 1}
	upd.Command = "ignored"
	must(t, st.UpdateRun(ctx, upd))
	got, err = st.GetRun(ctx, f.ws.ID, run1.ID)
	must(t, err)
	upd.Command = run1.Command
	if !reflect.DeepEqual(utcRun(got), utcRun(upd)) {
		t.Fatalf("updated run:\n got %+v\nwant %+v", got, upd)
	}
	missing := upd
	missing.ID = gen.New()
	if err := st.UpdateRun(ctx, missing); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("update missing run: %v", err)
	}

	// A second run on the same commit where TestB passes and TestA fails:
	// both are flaky; another level or commit does not count.
	run2 := run1
	run2.ID, run2.CreatedAt = gen.New(), t0.Add(time.Hour)
	must(t, st.InsertRun(ctx, run2))
	must(t, st.InsertCases(ctx, []testruns.CaseResult{
		{ID: gen.New(), WorkspaceID: f.ws.ID, RunID: run2.ID, Seq: 1, File: "p", Name: "TestA", Status: testruns.CaseFailed, CreatedAt: t0},
		{ID: gen.New(), WorkspaceID: f.ws.ID, RunID: run2.ID, Seq: 2, File: "p", Name: "TestB", Status: testruns.CasePassed, CreatedAt: t0},
	}))
	run3 := run1
	run3.ID, run3.Level, run3.CreatedAt = gen.New(), testruns.LevelE2E, t0.Add(2*time.Hour)
	must(t, st.InsertRun(ctx, run3))
	must(t, st.InsertCases(ctx, []testruns.CaseResult{
		{ID: gen.New(), WorkspaceID: f.ws.ID, RunID: run3.ID, Seq: 1, File: "p", Name: "TestC", Status: testruns.CaseFailed, CreatedAt: t0},
	}))
	flaky, err := st.FlakyCases(ctx, f.ws.ID, project, testruns.LevelUnit, "abc123")
	must(t, err)
	if want := []testruns.CaseKey{{File: "p", Name: "TestA"}, {File: "p", Name: "TestB"}}; !reflect.DeepEqual(flaky, want) {
		t.Fatalf("flaky = %+v, want %+v", flaky, want)
	}
	if flaky, err := st.FlakyCases(ctx, f.ws.ID, project, testruns.LevelUnit, "other"); err != nil || len(flaky) != 0 {
		t.Fatalf("flaky on another commit = %+v, %v", flaky, err)
	}

	// A queued run without a project, for the host.
	queued := testruns.Run{ID: gen.New(), WorkspaceID: f.ws.ID, Source: testruns.SourceHuman, HostID: host.ID,
		RequestedBy: f.human.ID, Level: testruns.LevelE2E, Status: testruns.StatusQueued, CreatedAt: t0.Add(3 * time.Hour)}
	must(t, st.InsertRun(ctx, queued))
	q, err := st.QueuedForHost(ctx, f.ws.ID, host.ID)
	must(t, err)
	if len(q) != 1 || q[0].ID != queued.ID || q[0].ProjectID != ids.Nil || q[0].RunnerID != ids.Nil {
		t.Fatalf("queued = %+v", q)
	}

	all, err := st.ListRuns(ctx, f.ws.ID, testruns.ListFilter{})
	must(t, err)
	if len(all) != 4 || all[0].ID != queued.ID || all[3].ID != run1.ID {
		t.Fatalf("list order = %+v", all)
	}
	for _, tc := range []struct {
		f    testruns.ListFilter
		want int
	}{
		{testruns.ListFilter{ProjectID: project}, 3},
		{testruns.ListFilter{HostID: host.ID, Status: testruns.StatusQueued}, 1},
		{testruns.ListFilter{Commit: "abc123", Limit: 2}, 2},
		{testruns.ListFilter{PlanID: gen.New()}, 0},
	} {
		got, err := st.ListRuns(ctx, f.ws.ID, tc.f)
		must(t, err)
		if len(got) != tc.want {
			t.Fatalf("ListRuns(%+v) = %d runs, want %d", tc.f, len(got), tc.want)
		}
	}

	// Attachments (Q-59 option A): an artifact (no channel, an expiry)
	// linked to its run once.
	exp := t0.Add(14 * 24 * time.Hour)
	art := files.File{ID: gen.New(), WorkspaceID: f.ws.ID, UploadedBy: f.agent.ID, Name: "shot.png", Mime: "image/png",
		Size: 9, SHA256: strings.Repeat("c", 64), CreatedAt: t0, Kind: files.KindArtifact, ExpiresAt: &exp}
	must(t, b.Files.Insert(ctx, art))
	gotArt, err := b.Files.ByID(ctx, art.ID)
	must(t, err)
	if gotArt.Kind != files.KindArtifact || gotArt.ChannelID != ids.Nil || gotArt.ExpiresAt == nil || !gotArt.ExpiresAt.Equal(exp) {
		t.Fatalf("artifact round trip = %+v", gotArt)
	}
	sys := b.System(context.Background())
	if due, err := b.Files.ExpiredArtifacts(sys, exp.Add(-time.Second), 10); err != nil || len(due) != 0 {
		t.Fatalf("expired before its time = %+v, %v", due, err)
	}
	due, err := b.Files.ExpiredArtifacts(sys, exp, 10)
	if err != nil || len(due) != 1 || due[0].ID != art.ID {
		t.Fatalf("expired at its time = %+v, %v", due, err)
	}
	must(t, st.InsertAttachment(ctx, testruns.RunAttachment{WorkspaceID: f.ws.ID, RunID: run1.ID, FileID: art.ID, CreatedAt: t0}))
	if err := st.InsertAttachment(ctx, testruns.RunAttachment{WorkspaceID: f.ws.ID, RunID: run1.ID, FileID: art.ID, CreatedAt: t0}); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("attachment linked twice: %v, want ErrConflict", err)
	}
	linked, err := st.AttachmentFileIDs(ctx, f.ws.ID, run1.ID)
	must(t, err)
	if len(linked) != 1 || linked[0] != art.ID {
		t.Fatalf("attachments = %v", linked)
	}
	if none, err := st.AttachmentFileIDs(ctx, f.ws.ID, gen.New()); err != nil || len(none) != 0 {
		t.Fatalf("another run's attachments = %v, %v", none, err)
	}

	// Another workspace sees nothing.
	other := gen.New()
	if _, err := st.GetRun(db.WithWorkspace(context.Background(), other), other, run1.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("cross-workspace get: %v", err)
	}
	if got, err := st.AttachmentFileIDs(db.WithWorkspace(context.Background(), other), other, run1.ID); err != nil || len(got) != 0 {
		t.Fatalf("cross-workspace attachments = %v, %v", got, err)
	}
}

// utcRun puts a run's times in UTC: Postgres returns them in the session's
// location, which DeepEqual tells apart from time.UTC.
func utcRun(r testruns.Run) testruns.Run {
	r.CreatedAt = r.CreatedAt.UTC()
	for _, p := range []**time.Time{&r.StartedAt, &r.FinishedAt} {
		if *p != nil {
			v := (**p).UTC()
			*p = &v
		}
	}
	return r
}

func utcCases(cs []testruns.CaseResult) []testruns.CaseResult {
	out := make([]testruns.CaseResult, len(cs))
	for i, c := range cs {
		c.CreatedAt = c.CreatedAt.UTC()
		out[i] = c
	}
	return out
}
