// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/server"
)

// newBlockAfter inserts a block at the end of chapter n of a plan file
// (the server judges the result).
func newBlockAfter(t *testing.T, file string, n int, b planfile.Block) string {
	t.Helper()
	d, _ := planfile.Parse(file)
	at := len(d.Blocks)
	for i, x := range d.Blocks {
		if x.Kind == planfile.KindChapter && x.Chapter > n {
			at = i
			break
		}
	}
	d.Blocks = slices.Insert(d.Blocks, at, b)
	return planfile.Render(d)
}

func newID() string { return ids.V7{}.New().String() }

// The Focus plan, part 3 (docs/27 4.1, 5, F1a): an architect agent starts a
// plan in a human's thread, commits the template and fills it; the server
// checks every submitted version against the append-only rule; a delete
// needs a human's message and a human's approval; the human says "Mehet",
// after which chapters 1-8 take no new blocks.
func TestPlanAppendOnlyWalkthrough(t *testing.T) {
	e := focusEnv(t)
	owner, agent := server.DevAdminToken, server.DevAgentToken
	general := e.generalID()
	ask, _ := e.send(owner, general, map[string]any{"body": "Let's plan the quiz results page."})

	// The agent starts the plan in the human's thread and gets the template.
	text, isErr := e.mcpCall(agent, "plan_create", map[string]any{"title": "Quiz results", "message": ask.ID})
	if isErr || !strings.Contains(text, "Created P-1. File: docs/plans/p1-quiz-results.md, branch: docs/plan-p1-quiz-results.") {
		t.Fatalf("plan_create: %v %s", isErr, text)
	}
	file := text[strings.Index(text, "# P-1: Quiz results"):]
	var list apispec.FocusPlanList
	if st := e.do("GET", "/api/v1/plans", owner, nil, &list); st != http.StatusOK || len(list.Plans) != 1 {
		t.Fatalf("list: %d %+v", st, list)
	}
	p := list.Plans[0]
	if p.Ref != "P-1" || p.State != "draft" || p.ThreadRootId.String() != ask.ID || p.ArchitectId == nil || p.ArchitectId.String() != e.agentID() {
		t.Fatalf("the plan: %+v", p)
	}
	base := "/api/v1/plans/" + p.Id.String()
	var det apispec.FocusPlanDetail
	if e.do("GET", base, owner, nil, &det); len(det.NotReady) != 1 || !strings.Contains(det.NotReady[0], "no version") {
		t.Fatalf("not ready before the first version: %+v", det.NotReady)
	}

	// The template, then chapters 1-6 filled.
	if text, isErr = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "a1b2c3d", "content": file}); isErr || !strings.Contains(text, "revision 1 accepted") {
		t.Fatalf("submit the template: %v %s", isErr, text)
	}
	k1, e1, para := newID(), newID(), newID()
	filled := file
	for n, b := range map[int]planfile.Block{
		1: {ID: newID(), Kind: planfile.KindParagraph, Text: "Students see their quiz results."},
		2: {ID: newID(), Kind: planfile.KindList, Text: "- quiz-app: results module"},
		3: {ID: k1, Kind: planfile.KindRequirement, Ref: "K1", Text: "**K1.** The system saves the result when the student finishes the quiz."},
		4: {ID: para, Kind: planfile.KindParagraph, Text: "A results table."},
		5: {ID: newID(), Kind: planfile.KindParagraph, Text: "No statistics yet."},
		6: {ID: e1, Kind: planfile.KindAcceptance, Ref: "E1", Text: "- requirement: K1\n- steps: finish a quiz\n- expected: the result is listed"},
	} {
		filled = newBlockAfter(t, filled, n, b)
	}
	if text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "1", "commit": "b2c3d4e", "content": filled}); !strings.Contains(text, "revision 2 accepted") {
		t.Fatalf("submit the filled plan: %s", text)
	}
	// The same commit again stores nothing.
	if text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "b2c3d4e", "content": filled}); !strings.Contains(text, "nothing new") {
		t.Fatalf("a duplicate submit: %s", text)
	}

	// Rewriting a block is refused; the plan keeps reading revision 2.
	rewritten := strings.Replace(filled, "A results table.", "A results view.", 1)
	text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "c3d4e5f", "content": rewritten})
	if !strings.Contains(text, "revision 3 breaks the plan's rules") || !strings.Contains(text, "can only be extended at its end") {
		t.Fatalf("a rewrite: %s", text)
	}
	var doc apispec.FocusPlanDocument
	if st := e.do("GET", base+"/document", owner, nil, &doc); st != http.StatusOK || doc.Revision.Revision != 2 {
		t.Fatalf("document after an invalid revision: %d %+v", st, doc.Revision)
	}
	var rev apispec.FocusPlanRevision
	if e.do("GET", base+"/revisions/3", owner, nil, &rev); rev.Valid || len(rev.Problems) != 1 || rev.Problems[0].Code != "changed" || rev.Content == nil {
		t.Fatalf("revision 3: %+v", rev)
	}
	if text, isErr = e.mcpCall(agent, "plan_propose_ready", map[string]any{"plan": "P-1"}); !isErr || !strings.Contains(text, "revision 3 breaks the plan's rules") {
		t.Fatalf("propose Ready after an invalid revision: %v %s", isErr, text)
	}
	// The fix: the old text stays, the new one supersedes it.
	view := newID()
	fixed := newBlockAfter(t, strings.Replace(filled, "<!-- §id="+para+" kind=paragraph -->", "<!-- §id="+para+" kind=paragraph superseded_by="+view+" -->", 1),
		4, planfile.Block{ID: view, Kind: planfile.KindParagraph, Text: "A results view."})
	if text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "d4e5f6a", "content": fixed}); !strings.Contains(text, "revision 4 accepted") {
		t.Fatalf("the supersede: %s", text)
	}

	// A delete needs a human's message in the thread, and a human's approval.
	own, _ := e.send(agent, general, map[string]any{"body": "I will drop 4.2.", "thread_root_id": ask.ID})
	if text, isErr = e.mcpCall(agent, "plan_request_delete", map[string]any{"plan": "P-1", "blocks": []string{"4.2"}, "reason": "duplicate",
		"message": own.ID}); !isErr {
		t.Fatalf("a delete citing the agent's own message: %s", text)
	}
	please, _ := e.send(owner, general, map[string]any{"body": "Please delete §4.1, it is outdated.", "thread_root_id": ask.ID})
	text, isErr = e.mcpCall(agent, "plan_request_delete", map[string]any{"plan": "P-1", "blocks": []string{"4.1"}, "reason": "outdated", "message": please.ID})
	if isErr || !strings.Contains(text, "waits for a human") {
		t.Fatalf("plan_request_delete: %v %s", isErr, text)
	}
	reqID := regexp.MustCompile(`deleted=([0-9a-f-]{36})`).FindStringSubmatch(text)[1]
	if st := e.do("POST", base+"/ready", owner, nil, nil); st != http.StatusConflict {
		t.Fatalf("Ready with a pending delete request: %d, want 409", st)
	}
	if st := e.do("POST", base+"/delete-requests/"+reqID+"/decision", agent, map[string]any{"decision": "approve"}, nil); st != http.StatusForbidden {
		t.Fatalf("an agent deciding: %d, want 403", st)
	}
	var dr apispec.FocusPlanDeleteRequest
	if st := e.do("POST", base+"/delete-requests/"+reqID+"/decision", owner, map[string]any{"decision": "approve"}, &dr); st != http.StatusOK ||
		dr.State != "approved" || len(dr.BlockIds) != 1 || dr.BlockIds[0] != para {
		t.Fatalf("approve: %d %+v", st, dr)
	}
	if st := e.do("POST", base+"/delete-requests/"+reqID+"/decision", owner, map[string]any{"decision": "reject"}, nil); st != http.StatusConflict {
		t.Fatalf("deciding twice: %d, want 409", st)
	}
	// Only the approved block may carry the mark.
	wrong := strings.Replace(fixed, "<!-- §id="+k1+" kind=requirement ref=K1 -->", "<!-- §id="+k1+" kind=requirement ref=K1 deleted="+reqID+" -->", 1)
	if text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "e5f6a7b", "content": wrong}); !strings.Contains(text, "approved delete request that lists this block") {
		t.Fatalf("a delete of another block: %s", text)
	}
	deleted := strings.Replace(fixed, "superseded_by="+view+" -->", "superseded_by="+view+" deleted="+reqID+" -->", 1)
	if text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "f6a7b8c", "content": deleted}); !strings.Contains(text, "revision 6 accepted") {
		t.Fatalf("the approved delete: %s", text)
	}

	// What changed since revision 2.
	var since apispec.FocusPlanDocument
	if e.do("GET", base+"/document?since=2", owner, nil, &since); since.Changes == nil || len(*since.Changes) != 2 {
		t.Fatalf("changes since 2: %+v", since.Changes)
	}
	kinds := []string{string((*since.Changes)[0].Kind), string((*since.Changes)[1].Kind)}
	if !slices.Contains(kinds, "added") || !slices.Contains(kinds, "deleted") {
		t.Fatalf("changes since 2: %v", kinds)
	}
	read, _ := e.mcpCall(agent, "plan_read", map[string]any{"plan": "P-1", "sections": []string{"3", "E1"}})
	if !strings.Contains(read, "§3.1 (requirement") || !strings.Contains(read, "K1") || !strings.Contains(read, "§6.1 (acceptance") || strings.Contains(read, "A results view") {
		t.Fatalf("plan_read chapters 3 and E1: %s", read)
	}

	// "Mehet": only a human; then chapters 1-8 are frozen.
	if text, isErr = e.mcpCall(agent, "plan_propose_ready", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("propose Ready: %s", text)
	}
	if st := e.do("POST", base+"/ready", agent, nil, nil); st != http.StatusForbidden {
		t.Fatalf("an agent saying Mehet: %d, want 403", st)
	}
	var ready apispec.FocusPlan
	if st := e.do("POST", base+"/ready", owner, nil, &ready); st != http.StatusOK || ready.State != "ready" || ready.ReadyAt == nil || ready.ReadyProposedAt == nil {
		t.Fatalf("Mehet: %d %+v", st, ready)
	}
	late := newBlockAfter(t, deleted, 4, planfile.Block{ID: newID(), Kind: planfile.KindParagraph, Text: "Also a chart."})
	if text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "0a1b2c3", "content": late}); !strings.Contains(text, "after Ready new blocks go only to chapters 9-11") {
		t.Fatalf("a new block in chapter 4 after Ready: %s", text)
	}
	addition := newBlockAfter(t, deleted, 10, planfile.Block{ID: newID(), Kind: planfile.KindParagraph, Text: "Also a chart, asked on Monday."})
	if text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "1b2c3d4", "content": addition}); !strings.Contains(text, "accepted") {
		t.Fatalf("an addition in chapter 10: %s", text)
	}

	// The human's state changes.
	for _, step := range []struct{ action, want string }{{"pause", "paused"}, {"resume", "ready"}, {"draft", "draft"}, {"cancel", "cancelled"}} {
		var got apispec.FocusPlan
		if st := e.do("POST", base+"/"+step.action, owner, nil, &got); st != http.StatusOK || string(got.State) != step.want {
			t.Fatalf("%s: %d %+v", step.action, st, got)
		}
	}
	if st := e.do("POST", base+"/resume", owner, nil, nil); st != http.StatusConflict {
		t.Fatalf("resume a cancelled plan: %d, want 409", st)
	}
	if text, isErr = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "2c3d4e5", "content": addition}); !isErr {
		t.Fatalf("submit to a cancelled plan: %s", text)
	}
}

// A plan started over REST opens its own thread; an agent that is not the
// plan's architect cannot submit to it.
func TestPlanCreateOpensAThread(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	var c apispec.FocusPlanCreated
	if st := e.do("POST", "/api/v1/plans", owner, map[string]any{"title": "Árvíztűrő tükörfúrógép", "channel_id": e.generalID()}, &c); st != http.StatusCreated {
		t.Fatalf("create: %d", st)
	}
	if c.Plan.Slug != "arvizturo-tukorfurogep" || c.Plan.ArchitectId != nil || !strings.HasPrefix(c.File, "# P-1: Árvíztűrő tükörfúrógép\n") {
		t.Fatalf("created: %+v", c.Plan)
	}
	msgs := e.messages(e.generalID())
	if !slices.ContainsFunc(msgs, func(m message) bool {
		return m.ID == c.Plan.ThreadRootId.String() && strings.Contains(m.Body, "**P-1**")
	}) {
		t.Fatalf("the plan's thread root is not in the channel")
	}
	if st := e.do("POST", "/api/v1/plans/"+c.Plan.Id.String()+"/revisions", server.DevAgentToken, map[string]any{"content": c.File}, nil); st != http.StatusForbidden {
		t.Fatalf("an agent that is not the architect: %d, want 403", st)
	}
	if st := e.do("POST", "/api/v1/plans", owner, map[string]any{"title": "x", "channel_id": e.generalID(), "project_id": newID()}, nil); st != http.StatusBadRequest {
		t.Fatalf("an unknown project: %d, want 400", st)
	}
}

// A thread holds one plan: a plan started from the thread of another plan
// gets its own thread, and the old thread points to it. Before this, three
// plans could share one thread and their messages mixed.
func TestPlanFromATakenThreadGetsItsOwn(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	var first, second, third apispec.FocusPlanCreated
	if st := e.do("POST", "/api/v1/plans", owner, map[string]any{"title": "First", "channel_id": e.generalID()}, &first); st != http.StatusCreated {
		t.Fatalf("first: %d", st)
	}
	root := first.Plan.ThreadRootId.String()
	if st := e.do("POST", "/api/v1/plans", owner, map[string]any{"title": "Second", "channel_id": e.generalID(), "thread_root_id": root}, &second); st != http.StatusCreated {
		t.Fatalf("second: %d", st)
	}
	if second.Plan.ThreadRootId.String() == root {
		t.Fatalf("the second plan shares the first plan's thread")
	}
	var thread apispec.Thread
	e.do("GET", "/api/v1/messages/"+root+"/thread", owner, nil, &thread)
	if !slices.ContainsFunc(thread.Replies, func(m apispec.Message) bool {
		return strings.Contains(m.Body, "**P-2**") && strings.Contains(m.Body, "own thread")
	}) {
		t.Fatalf("no pointer to P-2 in the first plan's thread: %+v", thread.Replies)
	}
	// A thread with no plan yet is still taken over.
	talk, _ := e.send(owner, e.generalID(), map[string]any{"body": "Let us plan the search filters."})
	if st := e.do("POST", "/api/v1/plans", owner, map[string]any{"title": "Third", "channel_id": e.generalID(), "thread_root_id": talk.ID}, &third); st != http.StatusCreated {
		t.Fatalf("third: %d", st)
	}
	if third.Plan.ThreadRootId.String() != talk.ID {
		t.Fatalf("a plan from a free thread: root %s, want %s", third.Plan.ThreadRootId, talk.ID)
	}
}

func TestPlansNeedTheFocusSwitch(t *testing.T) {
	e := newEnv(t)
	if st, _ := e.raw("GET", "/api/v1/plans", server.DevAdminToken, nil); st != http.StatusNotFound {
		t.Fatalf("GET /plans with the switch off: %d, want 404", st)
	}
	sess, err := fakeagent.Connect(context.Background(), e.srv.URL+"/mcp", server.DevAgentToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if strings.HasPrefix(tool.Name, "plan_") {
			t.Fatalf("%s is offered with the switch off", tool.Name)
		}
	}
}
