// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/server"
)

type schedOut struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	Cron      string `json:"cron"`
	NextRunAt string `json:"next_run_at"`
	LastError string `json:"last_error"`
	RunCount  int    `json:"run_count"`
}

func (e *env) runDue() int {
	e.t.Helper()
	n, err := e.app.Schedule.RunDue(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// TestScheduledTaskReachesAgentAsHumans: at the given local time the
// message is posted in the creator's name, once, and the agent's inbox
// shows it as coming from a human (so a full-access agent may act on it).
func TestScheduledTaskReachesAgentAsHumans(t *testing.T) {
	e := newEnv(t) // clock: 2026-10-15 09:00 UTC = 11:00 Budapest
	general := e.generalID()
	if s := e.do("POST", "/api/v1/schedules", server.DevAgentToken,
		map[string]any{"channel_id": general, "body": "x", "at": "2026-10-16 01:00"}, nil); s != http.StatusForbidden {
		t.Fatalf("an agent schedules: %d", s)
	}
	var sc schedOut
	if s := e.do("POST", "/api/v1/schedules", server.DevAdminToken, map[string]any{"channel_id": general,
		"body": "@fake-agent read and analyse the logs, then write a detailed report", "at": "2026-10-16 01:00"}, &sc); s != http.StatusCreated {
		t.Fatalf("create: %d", s)
	}
	if sc.NextRunAt != "2026-10-15T23:00:00Z" { // 01:00 Budapest (CEST) = 23:00 UTC
		t.Fatalf("local time not interpreted in Europe/Budapest: %s", sc.NextRunAt)
	}
	if n := e.runDue(); n != 0 {
		t.Fatal("ran too early")
	}
	e.clock.Advance(14*time.Hour + time.Minute)
	if n := e.runDue(); n != 1 {
		t.Fatalf("due run: %d", n)
	}
	if n := e.runDue(); n != 0 {
		t.Fatal("a one-off ran twice")
	}
	msgs := e.messages(general)
	last := msgs[len(msgs)-1]
	if !strings.HasPrefix(last.Body, "⏰ @fake-agent read") {
		t.Fatalf("posted: %+v", last)
	}
	var in struct {
		Items []struct {
			Author     string
			AuthorKind string `json:"author_kind"`
		}
	}
	e.do("GET", "/api/v1/agent/inbox", server.DevAgentToken, nil, &in)
	if len(in.Items) != 1 || in.Items[0].Author != "norbi" || in.Items[0].AuthorKind != "human" {
		t.Fatalf("inbox: %+v", in.Items)
	}
	var list struct{ Schedules []schedOut }
	e.do("GET", "/api/v1/schedules", server.DevAdminToken, nil, &list)
	if len(list.Schedules) != 1 || list.Schedules[0].State != "done" || list.Schedules[0].RunCount != 1 {
		t.Fatalf("after the run: %+v", list.Schedules)
	}
}

// TestRepeatingAndMissedRuns: a daily schedule runs once per day, missed
// runs collapse into one (made up if not too late), and canceling stops it.
func TestRepeatingAndMissedRuns(t *testing.T) {
	e := newEnv(t)
	general := e.generalID()
	var sc schedOut
	if s := e.do("POST", "/api/v1/schedules", server.DevAdminToken,
		map[string]any{"channel_id": general, "body": "daily check", "cron": "0 1 * * *"}, &sc); s != http.StatusCreated {
		t.Fatalf("create: %d", s)
	}
	for _, bad := range []map[string]any{
		{"channel_id": general, "body": "x", "cron": "every day"},
		{"channel_id": general, "body": "x"},
		{"channel_id": general, "body": "x", "at": "2026-10-16 01:00", "cron": "0 1 * * *"},
		{"channel_id": general, "body": "x", "at": "2020-01-01 01:00"},
		{"channel_id": general, "body": "x", "at": "2026-10-16 01:00", "timezone": "Mars/Base"},
	} {
		if s := e.do("POST", "/api/v1/schedules", server.DevAdminToken, bad, nil); s != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, s)
		}
	}
	e.clock.Advance(15 * time.Hour) // past the first 01:00
	if n := e.runDue(); n != 1 {
		t.Fatalf("first day: %d", n)
	}
	e.clock.Advance(3 * 24 * time.Hour) // server "down" for three days
	if n := e.runDue(); n != 0 {
		t.Fatal("a run 3 days late must not be made up")
	}
	var list struct{ Schedules []schedOut }
	e.do("GET", "/api/v1/schedules", server.DevAdminToken, nil, &list)
	if !strings.Contains(list.Schedules[0].LastError, "missed") || list.Schedules[0].State != "active" {
		t.Fatalf("missed run: %+v", list.Schedules[0])
	}
	e.clock.Advance(24 * time.Hour)
	if n := e.runDue(); n != 1 {
		t.Fatalf("next day after the gap: %d", n)
	}
	if s := e.do("DELETE", "/api/v1/schedules/"+sc.ID, server.DevAgentToken, nil, nil); s != http.StatusForbidden {
		t.Fatalf("an agent cancels: %d", s)
	}
	if s := e.do("DELETE", "/api/v1/schedules/"+sc.ID, server.DevAdminToken, nil, nil); s != http.StatusNoContent {
		t.Fatalf("cancel: %d", s)
	}
	e.clock.Advance(24 * time.Hour)
	if n := e.runDue(); n != 0 {
		t.Fatal("a canceled schedule ran")
	}
}

// TestScheduleDelayedAndPausedCreator: a run a few hours late is made up
// and marked; a paused creator's schedule does not post.
func TestScheduleDelayedAndPausedCreator(t *testing.T) {
	e := newEnv(t)
	general := e.generalID()
	e.do("POST", "/api/v1/schedules", server.DevAdminToken, map[string]any{"channel_id": general, "body": "late one", "at": "2026-10-15 12:00"}, nil)
	e.clock.Advance(4 * time.Hour) // due 10:00 UTC, now 13:00 UTC
	if n := e.runDue(); n != 1 {
		t.Fatalf("made up: %d", n)
	}
	msgs := e.messages(general)
	if last := msgs[len(msgs)-1]; last.Body != "⏰ (delayed) late one" {
		t.Fatalf("delayed: %q", last.Body)
	}

	_, humanToken := e.createActor("human", "anna", "member")
	var me struct{ ID string }
	e.do("GET", "/api/v1/me", humanToken, nil, &me)
	e.do("POST", "/api/v1/channels/"+general+"/members", server.DevAdminToken, map[string]any{"actor_id": me.ID}, nil)
	if s := e.do("POST", "/api/v1/schedules", humanToken, map[string]any{"channel_id": general, "body": "from anna", "at": "2026-10-15 16:00"}, nil); s != http.StatusCreated {
		t.Fatalf("member schedules: %d", s)
	}
	e.do("PUT", "/api/v1/actors/"+me.ID+"/state", server.DevAdminToken, map[string]any{"state": "paused"}, nil)
	e.clock.Advance(2 * time.Hour)
	if n := e.runDue(); n != 0 {
		t.Fatal("a paused creator's schedule posted")
	}
	var list struct{ Schedules []schedOut }
	e.do("GET", "/api/v1/schedules", server.DevAdminToken, nil, &list)
	found := false
	for _, s := range list.Schedules {
		if s.LastError != "" && s.State == "done" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the failed run must be recorded: %+v", list.Schedules)
	}
}

type schedPreviewOut struct {
	Cron     string   `json:"cron"`
	Timezone string   `json:"timezone"`
	NextRuns []string `json:"next_runs"`
}

// TestSchedulePreview: the builder's preview uses the same rules as create,
// shows five runs in the schedule's time zone (DST included), refuses bad
// input, writes nothing, and is for humans only.
func TestSchedulePreview(t *testing.T) {
	e := newEnv(t)
	preview := func(token string, body map[string]any) (schedPreviewOut, int) {
		var out schedPreviewOut
		s := e.do("POST", "/api/v1/schedules/preview", token, body, &out)
		return out, s
	}

	// The clock is 2026-10-15 09:00 UTC (11:00 in Budapest): today's 09:00 is past.
	daily, s := preview(server.DevAdminToken, map[string]any{"cron": "0 9 * * *"})
	if s != http.StatusOK || daily.Timezone != "Europe/Budapest" || daily.Cron != "0 9 * * *" {
		t.Fatalf("daily: %d %+v", s, daily)
	}
	want := []string{"2026-10-16T07:00:00Z", "2026-10-17T07:00:00Z", "2026-10-18T07:00:00Z", "2026-10-19T07:00:00Z", "2026-10-20T07:00:00Z"}
	if strings.Join(daily.NextRuns, ",") != strings.Join(want, ",") {
		t.Fatalf("daily runs: %v", daily.NextRuns)
	}

	weekdays, _ := preview(server.DevAdminToken, map[string]any{"cron": "30 8 * * 1-5"})
	// Thu 15 (08:30 local already past), Fri 16, Mon 19, Tue 20, Wed 21, Thu 22.
	if weekdays.NextRuns[0] != "2026-10-16T06:30:00Z" || weekdays.NextRuns[1] != "2026-10-19T06:30:00Z" || len(weekdays.NextRuns) != 5 {
		t.Fatalf("weekdays: %v", weekdays.NextRuns)
	}

	// Across the end of summer time (Sunday 25 October): 09:00 local stays 09:00.
	e.clock.Advance(8 * 24 * time.Hour) // 2026-10-23 09:00 UTC
	dst, _ := preview(server.DevAdminToken, map[string]any{"cron": "0 9 * * *"})
	if dst.NextRuns[0] != "2026-10-24T07:00:00Z" || dst.NextRuns[1] != "2026-10-25T08:00:00Z" {
		t.Fatalf("DST: %v", dst.NextRuns)
	}

	oneOff, s := preview(server.DevAdminToken, map[string]any{"at": "2026-11-02 09:00"})
	if s != http.StatusOK || oneOff.Cron != "" || len(oneOff.NextRuns) != 1 || oneOff.NextRuns[0] != "2026-11-02T08:00:00Z" {
		t.Fatalf("one-off: %d %+v", s, oneOff)
	}

	for _, bad := range []map[string]any{
		{"cron": "61 * * * *"},
		{"cron": "0 9 * * *", "at": "2026-11-02 09:00"},
		{},
		{"cron": "0 9 * * *", "timezone": "Mars/Olympus"},
		{"at": "2020-01-01 09:00"},
	} {
		if _, s := preview(server.DevAdminToken, bad); s != http.StatusBadRequest {
			t.Fatalf("bad input %v: status %d, want 400", bad, s)
		}
	}
	if _, s := preview(server.DevAgentToken, map[string]any{"cron": "0 9 * * *"}); s != http.StatusForbidden {
		t.Fatalf("agent: status %d, want 403", s)
	}

	var list struct{ Schedules []schedOut }
	e.do("GET", "/api/v1/schedules", server.DevAdminToken, nil, &list)
	if len(list.Schedules) != 0 {
		t.Fatalf("preview stored a schedule: %+v", list.Schedules)
	}
}

// TestScheduleEditPauseResumeRunNow covers edit, pause, resume, run-now,
// rights rules, expired one-offs, and audit events.
func TestScheduleEditPauseResumeRunNow(t *testing.T) {
	e := newEnv(t) // clock: 2026-10-15 09:00 UTC (11:00 Budapest)
	general := e.generalID()

	// Create a repeating daily schedule as anna (member).
	_, annaTok := e.createActor("human", "anna", "member")
	var annaMe struct{ ID string }
	e.do("GET", "/api/v1/me", annaTok, nil, &annaMe)
	e.do("POST", "/api/v1/channels/"+general+"/members", server.DevAdminToken, map[string]any{"actor_id": annaMe.ID}, nil)

	_, bobTok := e.createActor("human", "bob", "member")
	var bobMe struct{ ID string }
	e.do("GET", "/api/v1/me", bobTok, nil, &bobMe)
	e.do("POST", "/api/v1/channels/"+general+"/members", server.DevAdminToken, map[string]any{"actor_id": bobMe.ID}, nil)

	var sc schedOut
	if s := e.do("POST", "/api/v1/schedules", annaTok,
		map[string]any{"channel_id": general, "body": "morning standup", "cron": "0 8 * * *"}, &sc); s != http.StatusCreated {
		t.Fatalf("create: %d", s)
	}
	origNext := sc.NextRunAt // 2026-10-16T06:00:00Z (08:00 Budapest)

	// Rights: another member and an agent cannot edit, pause, resume, or run-now.
	for _, tok := range []string{bobTok, server.DevAgentToken} {
		if s := e.do("PATCH", "/api/v1/schedules/"+sc.ID, tok, map[string]any{"body": "hacked"}, nil); s != http.StatusForbidden {
			t.Fatalf("unauthorized PATCH: %d", s)
		}
		if s := e.do("POST", "/api/v1/schedules/"+sc.ID+"/pause", tok, nil, nil); s != http.StatusForbidden {
			t.Fatalf("unauthorized pause: %d", s)
		}
		if s := e.do("POST", "/api/v1/schedules/"+sc.ID+"/run-now", tok, nil, nil); s != http.StatusForbidden {
			t.Fatalf("unauthorized run-now: %d", s)
		}
	}

	// Edit recalculates next_run_at from now (09:00 UTC = 11:00 Budapest -> 13:00 Budapest = 11:00 UTC).
	var edited schedOut
	if s := e.do("PATCH", "/api/v1/schedules/"+sc.ID, annaTok,
		map[string]any{"body": "updated standup", "cron": "0 13 * * *", "catch_up": "skip"}, &edited); s != http.StatusOK {
		t.Fatalf("edit: %d", s)
	}
	if edited.NextRunAt == origNext || edited.NextRunAt != "2026-10-15T11:00:00Z" || edited.Cron != "0 13 * * *" {
		t.Fatalf("edited next_run_at: got %+v", edited)
	}

	// Run-now posts immediately, increments run_count, leaves next_run_at unchanged.
	var ran schedOut
	if s := e.do("POST", "/api/v1/schedules/"+sc.ID+"/run-now", annaTok, nil, &ran); s != http.StatusOK {
		t.Fatalf("run-now: %d", s)
	}
	if ran.RunCount != 1 || ran.NextRunAt != edited.NextRunAt {
		t.Fatalf("after run-now: got %+v, want run_count=1 and next_run_at=%s", ran, edited.NextRunAt)
	}
	msgs := e.messages(general)
	if len(msgs) == 0 || msgs[len(msgs)-1].Body != "⏰ updated standup" {
		t.Fatalf("run-now did not post: %+v", msgs)
	}

	// Pause: admin can pause anna's schedule; due runs are skipped while paused.
	var paused schedOut
	if s := e.do("POST", "/api/v1/schedules/"+sc.ID+"/pause", server.DevAdminToken, nil, &paused); s != http.StatusOK || paused.State != "paused" {
		t.Fatalf("pause: %d %+v", s, paused)
	}
	e.clock.Advance(50 * time.Hour) // skips 2 days of 13:00 Budapest runs (now 2026-10-17 11:00 UTC = 13:00 Budapest)
	if n := e.runDue(); n != 0 {
		t.Fatalf("paused schedule ran %d times", n)
	}
	// Editing a paused schedule is allowed.
	if s := e.do("PATCH", "/api/v1/schedules/"+sc.ID, annaTok, map[string]any{"body": "still paused"}, &edited); s != http.StatusOK || edited.State != "paused" {
		t.Fatalf("edit while paused: %d %+v", s, edited)
	}

	// Resume recalculates next_run_at from NOW so missed runs while paused are not made up.
	var resumed schedOut
	if s := e.do("POST", "/api/v1/schedules/"+sc.ID+"/resume", annaTok, nil, &resumed); s != http.StatusOK || resumed.State != "active" {
		t.Fatalf("resume: %d %+v", s, resumed)
	}
	if resumed.NextRunAt != "2026-10-18T11:00:00Z" {
		t.Fatalf("resume must calculate from now (next day 11:00Z), got %s", resumed.NextRunAt)
	}
	if n := e.runDue(); n != 0 {
		t.Fatalf("resume must not make up missed runs, ran %d", n)
	}

	// One-off whose time passed while paused cannot be resumed.
	var oneOff schedOut
	if s := e.do("POST", "/api/v1/schedules", annaTok,
		map[string]any{"channel_id": general, "body": "one shot", "at": e.clock.Now().Add(time.Hour).Format(time.RFC3339)}, &oneOff); s != http.StatusCreated {
		t.Fatalf("create one-off: %d", s)
	}
	if s := e.do("POST", "/api/v1/schedules/"+oneOff.ID+"/pause", annaTok, nil, nil); s != http.StatusOK {
		t.Fatalf("pause one-off: %d", s)
	}
	e.clock.Advance(2 * time.Hour)
	if s := e.do("POST", "/api/v1/schedules/"+oneOff.ID+"/resume", annaTok, nil, nil); s != http.StatusConflict {
		t.Fatalf("resuming expired one-off: got %d, want 409", s)
	}

	// Canceled schedule cannot be edited or run-now.
	if s := e.do("DELETE", "/api/v1/schedules/"+sc.ID, annaTok, nil, nil); s != http.StatusNoContent {
		t.Fatalf("cancel: %d", s)
	}
	if s := e.do("PATCH", "/api/v1/schedules/"+sc.ID, annaTok, map[string]any{"body": "nope"}, nil); s != http.StatusConflict {
		t.Fatalf("edit canceled: got %d, want 409", s)
	}
	if s := e.do("POST", "/api/v1/schedules/"+sc.ID+"/run-now", annaTok, nil, nil); s != http.StatusConflict {
		t.Fatalf("run-now canceled: got %d, want 409", s)
	}

	// Verify audit events were recorded for all 4 actions.
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var auditResp struct {
		Entries []struct {
			Action string `json:"action"`
		} `json:"entries"`
	}
	if s := e.do("GET", "/api/v1/admin/audit?limit=100", server.DevAdminToken, nil, &auditResp); s != http.StatusOK {
		t.Fatalf("audit: %d", s)
	}
	seen := map[string]bool{}
	for _, entry := range auditResp.Entries {
		seen[entry.Action] = true
	}
	for _, want := range []string{"schedule.updated", "schedule.paused", "schedule.resumed", "schedule.run_now"} {
		if !seen[want] {
			t.Errorf("missing audit event %q", want)
		}
	}
}

type schedRunOut struct {
	ID         string  `json:"id"`
	DueAt      string  `json:"due_at"`
	StartedAt  string  `json:"started_at"`
	FinishedAt *string `json:"finished_at"`
	State      string  `json:"state"`
	Late       bool    `json:"late"`
	Manual     bool    `json:"manual"`
	Error      string  `json:"error"`
	MessageID  string  `json:"message_id"`
}

// TestScheduleRunHistoryAndFailureAlerts covers:
// - failed runs stay in history after later successful runs;
// - skipped/late and manual runs are marked accordingly;
// - 3 consecutive failures send ONE schedule_failed activity alert until a success resets the streak;
// - 90-day retention deletes old runs only.
func TestScheduleRunHistoryAndFailureAlerts(t *testing.T) {
	e := newEnv(t) // clock: 2026-10-15 09:00 UTC (11:00 Budapest)
	general := e.generalID()

	// Create a private channel owned by anna so we can archive/unarchive it to trigger clean failures.
	_, annaTok := e.createActor("human", "anna", "member")
	var annaMe struct{ ID string }
	e.do("GET", "/api/v1/me", annaTok, nil, &annaMe)
	e.do("POST", "/api/v1/channels/"+general+"/members", server.DevAdminToken, map[string]any{"actor_id": annaMe.ID}, nil)

	var privCh struct{ ID string }
	if s := e.do("POST", "/api/v1/channels", server.DevAdminToken, map[string]any{
		"name": "sched-hist-ch", "kind": "private", "member_ids": []string{annaMe.ID},
	}, &privCh); s != http.StatusCreated {
		t.Fatalf("create channel: %d", s)
	}

	var sc schedOut
	if s := e.do("POST", "/api/v1/schedules", annaTok,
		map[string]any{"channel_id": privCh.ID, "body": "daily ping", "cron": "0 12 * * *"}, &sc); s != http.StatusCreated {
		t.Fatalf("create: %d", s)
	}

	// 1. Archive channel -> 4 consecutive failures; creator should get ONE schedule_failed activity item.
	if s := e.do("POST", "/api/v1/channels/"+privCh.ID+"/archive", server.DevAdminToken, nil, nil); s != http.StatusOK {
		t.Fatalf("archive: %d", s)
	}
	countAlerts := func() int {
		var feed struct {
			Items []struct {
				Kind string `json:"kind"`
			} `json:"items"`
		}
		if s := e.do("GET", "/api/v1/me/activity?kind=schedule_failed", annaTok, nil, &feed); s != http.StatusOK {
			t.Fatalf("activity: %d", s)
		}
		return len(feed.Items)
	}

	// Failure 1 (first due at 10:00 UTC; advance 2h -> 11:00 UTC) and 2 (+24h): no alert yet.
	e.clock.Advance(2 * time.Hour)
	e.runDue()
	if got := countAlerts(); got != 0 {
		t.Fatalf("after 1 failure: got %d alerts, want 0", got)
	}
	e.clock.Advance(24 * time.Hour)
	e.runDue()
	if got := countAlerts(); got != 0 {
		t.Fatalf("after 2 failures: got %d alerts, want 0", got)
	}
	// Failure 3: ONE alert sent.
	e.clock.Advance(24 * time.Hour)
	e.runDue()
	if got := countAlerts(); got != 1 {
		t.Fatalf("after 3 failures: got %d alerts, want 1", got)
	}
	// Failure 4: STILL only ONE alert (no duplicate while still failing).
	e.clock.Advance(24 * time.Hour)
	e.runDue()
	if got := countAlerts(); got != 1 {
		t.Fatalf("after 4 failures: got %d alerts, want 1 (no duplicate)", got)
	}

	// 2. Unarchive channel -> manual run-now succeeds, and later scheduled run succeeds.
	if s := e.do("POST", "/api/v1/channels/"+privCh.ID+"/unarchive", server.DevAdminToken, nil, nil); s != http.StatusOK {
		t.Fatalf("unarchive: %d", s)
	}
	if s := e.do("POST", "/api/v1/schedules/"+sc.ID+"/run-now", annaTok, nil, nil); s != http.StatusOK {
		t.Fatalf("run-now: %d", s)
	}
	// Next scheduled run is skipped (jump 3 days -> > MaxLate).
	e.clock.Advance(3 * 24 * time.Hour)
	e.runDue()
	// Next day succeeds on time.
	e.clock.Advance(24 * time.Hour)
	e.runDue()

	var runsResp struct {
		Runs []schedRunOut `json:"runs"`
	}
	if s := e.do("GET", "/api/v1/schedules/"+sc.ID+"/runs?limit=10", annaTok, nil, &runsResp); s != http.StatusOK {
		t.Fatalf("list runs: %d", s)
	}
	// Expect 7 runs: 4 failed + 1 manual done + 1 skipped/late + 1 done (newest first).
	if len(runsResp.Runs) != 7 {
		t.Fatalf("want 7 runs, got %d: %+v", len(runsResp.Runs), runsResp.Runs)
	}
	if runsResp.Runs[0].State != "done" || runsResp.Runs[0].MessageID == "" {
		t.Fatalf("newest run should be done with message_id: %+v", runsResp.Runs[0])
	}
	if runsResp.Runs[1].State != "skipped" || !runsResp.Runs[1].Late {
		t.Fatalf("second newest should be skipped+late: %+v", runsResp.Runs[1])
	}
	if runsResp.Runs[2].State != "done" || !runsResp.Runs[2].Manual || runsResp.Runs[2].MessageID == "" {
		t.Fatalf("third newest should be manual done: %+v", runsResp.Runs[2])
	}
	if runsResp.Runs[3].State != "failed" || runsResp.Runs[3].Error == "" {
		t.Fatalf("earlier failed run must still be visible after successes: %+v", runsResp.Runs[3])
	}

	// 3. Retention: advance >90 days, record one fresh manual run, run Maintain -> old 7 deleted, fresh 1 kept!
	e.clock.Advance(91 * 24 * time.Hour)
	if s := e.do("POST", "/api/v1/schedules/"+sc.ID+"/run-now", annaTok, nil, nil); s != http.StatusOK {
		t.Fatalf("fresh run-now: %d", s)
	}
	e.app.Maintain(context.Background())

	var afterRet struct {
		Runs []schedRunOut `json:"runs"`
	}
	if s := e.do("GET", "/api/v1/schedules/"+sc.ID+"/runs?limit=10", annaTok, nil, &afterRet); s != http.StatusOK {
		t.Fatalf("list runs after retention: %d", s)
	}
	if len(afterRet.Runs) != 1 || !afterRet.Runs[0].Manual {
		t.Fatalf("retention should delete old runs only, got %+v", afterRet.Runs)
	}
}
