// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/fakeagent"
	"colonyhall/internal/modules/approval"
	"colonyhall/internal/modules/compaction"
	"colonyhall/internal/modules/delegation"
	"colonyhall/internal/modules/files"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/planner"
	"colonyhall/internal/modules/preview"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/server"
	"colonyhall/internal/storetest"
)

// The cross-tenant suite (round 45, docs/23-elkulonites.md): workspace beta
// calls every REST operation of api/openapi.yaml, every MCP tool and the
// WebSocket channels against workspace acme's objects, on its own
// subdomain and on acme's. Nothing may succeed on an acme object, no
// response may carry acme data, and acme's data must be intact afterwards.
// The operations and tools are read from the contract and the server, so a
// new one is covered without touching this file; a new kind of path
// parameter must be mapped to an acme object below (the suite fails until
// it is).

// acmeData marks every piece of acme content (bodies, titles, display
// names, notes); it must never appear in a response to beta. Names that
// beta sends as references (channel and resource names, handles) use
// acmeRef instead, since an error may echo them.
const (
	acmeData = "acmeprivatedata"
	acmeRef  = "acmeref"
	// acmeEmoji is the emoji only acme's owner uses (round 55, part C):
	// an emoji cannot carry acmeData.
	acmeEmoji = "🦩"
)

// ctSuite holds the two workspaces and acme's objects.
type ctSuite struct {
	t          *testing.T
	acme, beta *env
	betaOwner  ids.ID
	betaWS     ids.ID
	betaAgent  string            // beta's agent token
	betaHost   string            // beta's host token
	acmeAgent  string            // acme's agent token
	acmeHost   string            // acme's host token
	obj        map[string]string // acme object ids by kind
	acmeIDs    []string          // every acme id beta must never see unless it sent it
	dial       func(e *env, path, token string) (*websocket.Conn, map[string]any)
	statuses   map[int]int // beta's answers on acme objects, for the log
}

func TestCrossTenantSuite(t *testing.T) { runCrossTenant(t, nil) }

func TestFocusCrossTenantSuite(t *testing.T) {
	runCrossTenant(t, func(o *server.Options) { o.FeatureFocus = true })
}

// TestPostgresCrossTenantSuite runs the suite against Postgres with
// row-level security (make test-pg), as the application role.
func TestPostgresCrossTenantSuite(t *testing.T) {
	url := os.Getenv("COLONY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("COLONY_TEST_DATABASE_URL not set")
	}
	app := storetest.AppRoleDatabase(t, url)
	runCrossTenant(t, func(o *server.Options) {
		o.Store, o.DatabaseURL, o.IDs, o.FilesDir, o.FeatureFocus = "postgres", app, ids.V7{}, t.TempDir(), true
	})
}

func runCrossTenant(t *testing.T, change func(*server.Options)) {
	// The Focus switch is on so its routes (test runs) are covered too.
	acme, beta := mtEnv(t, func(o *server.Options) {
		o.FeatureFocus = true
		if change != nil {
			change(o)
		}
	})
	s := &ctSuite{t: t, acme: acme, beta: beta, obj: map[string]string{}, statuses: map[int]int{}}
	s.seed()
	restOps := s.rest()
	s.betaStillWorks()
	tools := s.mcpTools()
	s.webSockets()
	s.crossCredentials()
	s.intact()
	t.Logf("cross-tenant coverage: %d REST operations, %d MCP tools, WebSocket /ws/ui (people and agents) and /ws/host; beta's answers on acme objects: %v", restOps, tools, s.statuses)
}

// --- acme's data

func (s *ctSuite) seed() {
	t, a := s.t, s.acme
	owner := server.DevAdminToken
	must := func(st, want int, what string) {
		t.Helper()
		if st != want {
			t.Fatalf("seed %s: %d", what, st)
		}
	}
	var created struct {
		ID    string `json:"id"`
		Slug  string `json:"slug"`
		Token string `json:"token"`
		Actor struct {
			ID string `json:"id"`
		} `json:"actor"`
	}
	// A person and an API-key agent.
	must(a.do("POST", "/api/v1/actors", owner, map[string]any{"kind": "human", "handle": acmeRef + "user", "display_name": acmeData + " user"}, &created), http.StatusCreated, "person")
	s.obj["actor"] = created.Actor.ID
	must(a.do("POST", "/api/v1/agents", owner, map[string]any{"handle": acmeRef + "-bot", "display_name": acmeData + " bot", "api_key": true}, &created), http.StatusCreated, "agent")
	s.obj["agent"], s.acmeAgent = created.Actor.ID, created.Token
	// A channel with the agent in it, a message, a reply, a reaction, a file.
	must(a.do("POST", "/api/v1/channels", owner, map[string]any{"name": acmeRef + "-room", "description": acmeData + " room", "member_ids": []string{s.obj["agent"]}}, &created), http.StatusCreated, "channel")
	s.obj["channel"] = created.ID
	m, st := a.send(owner, s.obj["channel"], map[string]any{"body": acmeData + " message"})
	must(st, http.StatusCreated, "message")
	s.obj["message"] = m.ID
	r, st := a.send(owner, s.obj["channel"], map[string]any{"body": acmeData + " reply", "thread_root_id": m.ID})
	must(st, http.StatusCreated, "reply")
	s.obj["reply"] = r.ID
	must(a.do("PUT", "/api/v1/messages/"+m.ID+"/reactions/%F0%9F%91%8D", owner, nil, nil), http.StatusNoContent, "reaction")
	s.obj["file"] = s.upload(a, owner, s.obj["channel"], acmeData+" file")
	// Wiki, task, schedule, sidebar section, token, git mapping.
	must(a.do("POST", "/api/v1/wiki", owner, map[string]any{"title": acmeData + " page", "body": acmeData + " wiki body"}, &created), http.StatusCreated, "wiki")
	s.obj["wiki"] = created.Slug
	must(a.do("POST", "/api/v1/planner/tasks", owner, map[string]any{"title": acmeData + " task"}, &created), http.StatusCreated, "task")
	s.obj["task"] = created.ID
	must(a.do("POST", "/api/v1/schedules", owner, map[string]any{"channel_id": s.obj["channel"], "body": acmeData + " schedule",
		"at": a.clock.Now().Add(48 * time.Hour).Format(time.RFC3339)}, &created), http.StatusCreated, "schedule")
	s.obj["schedule"] = created.ID
	must(a.do("POST", "/api/v1/automations", owner, map[string]any{
		"title":   acmeData + " automation",
		"trigger": map[string]any{"kind": "cron", "cron": "0 9 * * *", "timezone": "Europe/Budapest"},
		"action":  map[string]any{"kind": "post_message", "body": acmeData + " auto body"},
		"output":  map[string]any{"channel_id": s.obj["channel"]},
	}, &created), http.StatusCreated, "automation")
	s.obj["automation"] = created.ID
	must(a.do("POST", "/api/v1/sidebar/sections", owner, map[string]any{"name": acmeData + " section"}, &created), http.StatusCreated, "section")
	s.obj["section"] = created.ID
	must(a.do("PUT", "/api/v1/sidebar/preferences", owner, map[string]any{"hidden_pages": []string{acmeData}}, nil), http.StatusOK, "sidebar preferences")
	// Round 55: a saved message with a reminder, and a draft.
	must(a.do("POST", "/api/v1/me/saved", owner, map[string]any{"message_id": s.obj["message"], "note": acmeData + " reminder",
		"remind_at": a.clock.Now().Add(48 * time.Hour).Format(time.RFC3339)}, &created), http.StatusOK, "saved")
	s.obj["saved"] = created.ID
	must(a.do("PUT", "/api/v1/me/drafts", owner, map[string]any{"channel_id": s.obj["channel"], "body": acmeData + " draft"}, nil), http.StatusOK, "draft")
	must(a.do("POST", "/api/v1/me/emoji", owner, map[string]any{"emoji": acmeEmoji}, nil), http.StatusNoContent, "emoji use")
	must(a.do("POST", "/api/v1/actors/"+s.obj["actor"]+"/tokens", owner, map[string]any{"label": acmeData}, &created), http.StatusCreated, "token")
	var toks struct{ Tokens []struct{ ID string } }
	a.do("GET", "/api/v1/actors/"+s.obj["actor"]+"/tokens", owner, nil, &toks)
	s.obj["token"] = toks.Tokens[0].ID
	must(a.do("POST", "/api/v1/git/mappings", owner, map[string]any{"repo": acmeRef + "/repo", "channel_id": s.obj["channel"]}, nil), http.StatusOK, "git mapping")
	// A machine.
	s.obj["host"], s.acmeHost = a.enroll(acmeRef + "-pc")
	// What only agents make: an error report, a lease, a decision, a note, a question.
	var ref struct{ ID string }
	must(a.do("POST", "/api/v1/agent/errors", s.acmeAgent, map[string]any{"channel_id": s.obj["channel"], "summary": acmeData + " error"}, &ref), http.StatusCreated, "error")
	s.obj["error"] = ref.ID
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"lease_acquire", map[string]any{"resource": acmeRef + "-res", "note": acmeData + " lease"}},
		{"decision_add", map[string]any{"text": acmeData + " decision", "rationale": acmeData, "thread": m.ID}},
		{"note_set", map[string]any{"text": acmeData + " note", "thread": m.ID}},
		{"ask", map[string]any{"question": acmeData + " question", "thread": m.ID, "channel": "#" + acmeRef + "-room"}},
	} {
		if out, isErr := a.mcpOn(s.acmeAgent, c.tool, c.args); isErr {
			t.Fatalf("seed %s: %s", c.tool, out)
		}
	}
	// Focus: a test run with a failed case (docs/27 §10.5).
	must(a.do("POST", "/api/v1/test-runs", s.acmeAgent, map[string]any{"level": "unit", "host_id": s.obj["host"],
		"command": acmeData + " go test", "ref": acmeRef}, &created), http.StatusCreated, "test run")
	s.obj["testRun"] = created.ID
	// Its screenshot (Q-59 option A): an artifact read through the run only.
	st, body := s.multipart(a, s.acmeAgent, "/api/v1/test-runs/"+created.ID+"/attachments", acmeData+" screenshot")
	must(st, http.StatusCreated, "test run attachment")
	var att struct {
		FileID string `json:"file_id"`
	}
	_ = json.Unmarshal([]byte(body), &att)
	s.obj["testRunFile"] = att.FileID
	must(a.do("POST", "/api/v1/test-runs/"+created.ID+"/cases", s.acmeAgent, map[string]any{"cases": []map[string]any{
		{"file": acmeData + "_test.go", "name": acmeData + " case", "status": "failed", "message": acmeData + " failure",
			"attachments": []map[string]any{{"name": "screenshot", "content_type": "text/plain", "file_id": att.FileID}}}}}, nil),
		http.StatusCreated, "test case")
	if err := a.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var leases struct{ Leases []struct{ ID string } }
	a.do("GET", "/api/v1/leases", owner, nil, &leases)
	var qs struct{ Questions []struct{ ID string } }
	a.do("GET", "/api/v1/questions", owner, nil, &qs)
	if len(leases.Leases) == 0 || len(qs.Questions) == 0 {
		t.Fatalf("seed: lease %d, question %d", len(leases.Leases), len(qs.Questions))
	}
	s.obj["lease"], s.obj["question"] = leases.Leases[0].ID, qs.Questions[0].ID

	acmeWS := acmeWorkspace(t, a)
	s.seedShortLived(acmeWS)
	// Round 51b: an operator's break-glass access to acme (its row and its
	// operator actor are acme's).
	bg, _, err := a.app.Identity.OpenBreakGlass(context.Background(), identity.OpenBreakGlassInput{WorkspaceID: acmeWS,
		OperatorID: ids.V7{}.New(), OperatorHandle: "ops", Reason: acmeData + " break-glass reason", ExpiresAt: a.clock.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("seed break-glass: %v", err)
	}
	s.obj["breakglass"] = bg.ID.String()
	// Round 56a: a Workshop connector (an HTTP one: no tool fetch, no
	// network) and a grant of it to acme's agent.
	must(a.do("POST", "/api/v1/workshop/connectors", owner, map[string]any{"slug": "acmeconn", "title": acmeData + " connector",
		"kind": "http", "base_url": "https://api.example.com/" + acmeData}, &created), http.StatusCreated, "connector")
	s.obj["connector"] = created.ID
	must(a.do("POST", "/api/v1/workshop/grants", owner, map[string]any{"agent_id": s.obj["agent"], "target_kind": "connector",
		"target_id": s.obj["connector"]}, &created), http.StatusOK, "tool grant")
	s.obj["toolGrant"] = created.ID
	// Round 56b: an extension with an approved http tool on that connector.
	must(a.do("POST", "/api/v1/workshop/extensions", owner, map[string]any{"slug": "acmeext", "title": acmeData + " extension",
		"bot_handle": acmeRef + "-extbot"}, &created), http.StatusCreated, "extension")
	s.obj["extension"] = created.ID
	must(a.do("POST", "/api/v1/workshop/extensions/"+created.ID+"/versions", owner, map[string]any{"manifest": map[string]any{
		"description": acmeData + " manifest", "connectors": []string{"acmeconn"}, "store": []string{"notes"},
		"tools": []map[string]any{{"name": "search", "kind": "http", "risk": "read", "description": acmeData + " tool",
			"request": map[string]any{"connector": "acmeconn", "method": "GET", "path": "/x"}}},
		"routines": []map[string]any{{"name": "hook", "trigger": map[string]any{"webhook": true}, "tool": "search",
			"output": acmeRef + "-room"}}}}, nil), http.StatusCreated, "extension version")
	must(a.do("POST", "/api/v1/workshop/extensions/"+created.ID+"/versions/1/approve", owner, nil, nil), http.StatusOK, "extension approval")
	// Round 56c: its webhook routine's secret address.
	var hook struct {
		Path string `json:"path"`
	}
	must(a.do("POST", "/api/v1/workshop/extensions/"+created.ID+"/routines/hook/webhook", owner, nil, &hook), http.StatusOK, "routine webhook")
	parts := strings.Split(hook.Path, "/")
	s.obj["routineState"], s.obj["webhookToken"] = parts[len(parts)-2], parts[len(parts)-1]
	// The Focus plan, part 1: a project with rules, an environment and a
	// test suite (COLONY_FEATURE_FOCUS is on in mtEnv).
	must(a.do("POST", "/api/v1/projects", owner, map[string]any{"name": acmeRef + "-project", "description": acmeData + " project",
		"repos": []map[string]any{{"url": "https://git.example.com/" + acmeData, "provider": "gitea"}}}, &created), http.StatusCreated, "project")
	s.obj["project"] = created.ID
	must(a.do("POST", "/api/v1/projects/"+created.ID+"/rules", owner, map[string]any{"sections": []map[string]any{
		{"key": "migrations", "title": "Migrations", "body": acmeData + " rules"}}}, nil), http.StatusCreated, "project rules")
	// Part 15: an open rules proposal by acme's agent.
	if out, isErr := a.mcpOn(s.acmeAgent, "project_rules_propose", map[string]any{"project": created.ID, "section": "testing",
		"body": acmeData + " proposal", "summary": acmeData + " why"}); isErr {
		t.Fatalf("seed project_rules_propose: %s", out)
	}
	var proposals struct {
		Proposals []struct {
			ID string `json:"id"`
		} `json:"proposals"`
	}
	must(a.do("GET", "/api/v1/projects/"+created.ID+"/rules/proposals", owner, nil, &proposals), http.StatusOK, "rules proposals")
	if len(proposals.Proposals) != 1 {
		t.Fatalf("seed: rules proposals %+v", proposals)
	}
	s.obj["rulesProposal"] = proposals.Proposals[0].ID
	must(a.do("POST", "/api/v1/projects/"+created.ID+"/environments", owner, map[string]any{"name": "staging", "kind": "script",
		"host_id": s.obj["host"], "ref": "scripts/deploy.sh", "approval": "always",
		"url": "https://staging.example.com/" + acmeData}, &created), http.StatusCreated, "project environment")
	s.obj["environment"] = created.ID
	must(a.do("POST", "/api/v1/deploys", s.acmeAgent, map[string]any{"project_id": s.obj["project"],
		"environment_id": s.obj["environment"], "git_ref": acmeData + "-branch"}, &created), http.StatusCreated, "deploy request")
	s.obj["deploy"] = created.ID
	must(a.do("POST", "/api/v1/host/deploys/"+created.ID+"/logs", s.acmeHost, map[string]any{"entries": []map[string]any{
		{"stream": "stdout", "line": acmeData + " deploy log"}}}, nil), http.StatusNoContent, "deploy log")
	must(a.do("POST", "/api/v1/projects/"+s.obj["project"]+"/test-suites", owner, map[string]any{"kind": "api",
		"path": acmeData + "/bruno"}, &created), http.StatusCreated, "project test suite")
	s.obj["testSuite"] = created.ID
	// Part 3: a plan in acme's thread with a valid revision and a pending
	// delete request.
	var plan struct {
		Plan struct {
			ID string `json:"id"`
		} `json:"plan"`
		File string `json:"file"`
	}
	must(a.do("POST", "/api/v1/plans", owner, map[string]any{"title": acmeData + " plan", "channel_id": s.obj["channel"],
		"thread_root_id": s.obj["message"]}, &plan), http.StatusCreated, "plan")
	s.obj["focusPlan"] = plan.Plan.ID
	block := ids.V7{}.New().String()
	second := strings.Index(plan.File[strings.Index(plan.File, "<!-- §")+1:], "<!-- §") + strings.Index(plan.File, "<!-- §") + 1
	content := plan.File[:second] + "<!-- §id=" + block + " kind=paragraph -->\n" + acmeData + " goal\n\n" + plan.File[second:]
	must(a.do("POST", "/api/v1/plans/"+plan.Plan.ID+"/revisions", owner, map[string]any{"commit": "abc1234", "content": content}, nil),
		http.StatusOK, "plan revision")
	must(a.do("POST", "/api/v1/plans/"+plan.Plan.ID+"/delete-requests", owner, map[string]any{"blocks": []string{block},
		"reason": acmeData + " delete", "message_id": s.obj["message"]}, &created), http.StatusCreated, "plan delete request")
	s.obj["planDelete"] = created.ID
	// Part 5: a second plan after "Mehet" (acme's agent orchestrates, a
	// second agent works) with a work item.
	m2, st := a.send(owner, s.obj["channel"], map[string]any{"body": acmeData + " second plan"})
	must(st, http.StatusCreated, "second plan message")
	must(a.do("POST", "/api/v1/plans", owner, map[string]any{"title": acmeData + " plan two", "channel_id": s.obj["channel"],
		"thread_root_id": m2.ID}, &plan), http.StatusCreated, "plan two")
	s.obj["workPlan"] = plan.Plan.ID
	must(a.do("POST", "/api/v1/plans/"+plan.Plan.ID+"/revisions", owner, map[string]any{"commit": "abc1234",
		"content": fillPlan(t, plan.File)}, nil), http.StatusOK, "plan two revision")
	must(a.do("POST", "/api/v1/agents", owner, map[string]any{"handle": acmeRef + "-coder", "display_name": acmeData + " coder",
		"api_key": true}, &created), http.StatusCreated, "worker agent")
	for _, id := range []string{s.obj["agent"], created.Actor.ID} {
		if st := a.do("POST", "/api/v1/channels/"+s.obj["channel"]+"/members", owner, map[string]any{"actor_id": id}, nil); st >= 300 {
			t.Fatalf("seed: add a plan agent to the channel: %d", st)
		}
	}
	must(a.do("POST", "/api/v1/plans/"+plan.Plan.ID+"/go", owner, map[string]any{"orchestrator_id": s.obj["agent"],
		"worker_ids": []string{created.Actor.ID}}, nil), http.StatusCreated, "Mehet")
	must(a.do("POST", "/api/v1/work", owner, map[string]any{"plan_id": plan.Plan.ID, "title": acmeData + " item", "size": "S",
		"refs": []string{"E1"}}, &created), http.StatusCreated, "work item")
	s.obj["workItem"] = created.ID
	// Part 4: custom role rules for architect on acme.
	must(a.do("PUT", "/api/v1/agent-rules/roles/architect", owner, map[string]any{"text": acmeData + " architect rule"}, nil),
		http.StatusOK, "architect role rules")
	// Part 18: budget pacing override on acme (must stay invisible to beta).
	must(a.do("POST", "/api/v1/focus/budget/overrides", owner, map[string]any{
		"plan_id": plan.Plan.ID, "kind": "today_extra", "extra_pct": 5, "reason": acmeData + " budget",
	}, nil), http.StatusCreated, "budget override")
	// Part 16: A/B benchmark snapshot on acme (must stay invisible to beta).
	must(a.do("POST", "/api/v1/focus/ab-baselines", owner, map[string]any{
		"title": acmeData + " baseline", "size": "M", "runs_count": 4,
	}, nil), http.StatusCreated, "ab baseline")

	for _, id := range s.obj {
		if _, err := ids.Parse(id); err == nil {
			s.acmeIDs = append(s.acmeIDs, id)
		}
	}
	s.acmeIDs = append(s.acmeIDs, acmeWS.String())
	s.obj["workspace"] = acmeWS.String()

	// beta: its owner, an agent and a machine of its own.
	b := s.beta
	s.betaWS = betaWorkspace(t, b)
	var me struct{ ID string }
	b.do("GET", "/api/v1/me", betaOwnerToken, nil, &me)
	s.betaOwner, _ = ids.Parse(me.ID)
	must(b.do("POST", "/api/v1/agents", betaOwnerToken, map[string]any{"handle": "beta-bot", "api_key": true}, &created), http.StatusCreated, "beta agent")
	s.betaAgent = created.Token
	var pc struct{ Code string }
	b.do("POST", "/api/v1/hosts/pairing-codes", betaOwnerToken, nil, &pc)
	var enrolled struct {
		Token string `json:"token"`
	}
	must(b.do("POST", "/api/v1/hosts/enroll", "", map[string]any{"code": pc.Code, "name": "beta-pc"}, &enrolled), http.StatusCreated, "beta host")
	s.betaHost = enrolled.Token
	b.reportReady(s.betaHost)
}

// seedShortLived adds the acme objects that take a long flow to make (an
// approval waiting for a person, a delegation grant, a calendar, a
// compaction, a file fetch, a folder grant, a preview) straight through
// their stores (round 40): before, the suite tried these routes only with
// ids that exist nowhere.
func (s *ctSuite) seedShortLived(ws ids.ID) {
	t, a := s.t, s.acme
	ctx := db.WithWorkspace(context.Background(), ws)
	gen, now := ids.V7{}, a.clock.Now()
	ch, msg, agent, host := mustID(s.obj["channel"]), mustID(s.obj["message"]), mustID(s.obj["agent"]), mustID(s.obj["host"])
	owner, err := a.app.Identity.Authenticate(context.Background(), server.DevAdminToken)
	if err != nil {
		t.Fatal(err)
	}
	put := func(kind string, id ids.ID, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("seed %s: %v", kind, err)
		}
		s.obj[kind] = id.String()
	}
	id := gen.New()
	put("approval", id, a.app.Approval.Store.Create(ctx, approval.ApprovalRequest{ID: id, WorkspaceID: ws, AgentID: agent, ChannelID: ch,
		ToolName: "Bash", Input: acmeData + " command", State: approval.StatePending, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	delID := gen.New()
	if err := a.app.Delegation.Store.Insert(ctx, delegation.Delegation{ID: delID, WorkspaceID: ws, MessageID: msg, ChannelID: ch,
		FromAgentID: agent, ToAgentID: mustID(s.obj["actor"]), QuestionID: mustID(s.obj["question"]), State: delegation.StateApproved,
		DecidedBy: &owner.ID, DecidedAt: &now, CreatedAt: now}); err != nil {
		t.Fatalf("seed delegation: %v", err)
	}
	id = gen.New()
	other := mustID(s.obj["actor"])
	ga, gb := agent, other
	if gb.String() < ga.String() {
		ga, gb = gb, ga
	}
	put("delegationGrant", id, a.app.Delegation.Store.InsertGrant(ctx, delegation.Grant{ID: id, WorkspaceID: ws, ChannelID: ch, AgentAID: ga, AgentBID: gb,
		DelegationID: delID, ApprovedBy: owner.ID, ApprovedAt: now, LastUsedAt: now, ExpiresAt: now.Add(time.Hour)}))
	id = gen.New()
	put("calendar", id, a.app.Planner.Store.InsertCalendar(ctx, planner.Calendar{ID: id, WorkspaceID: ws, OwnerID: owner.ID, Name: acmeData + " calendar",
		URL: "https://calendar.example.com/" + acmeRef + ".ics", Colour: "blue", CreatedAt: now}))
	id = gen.New()
	put("compaction", id, a.app.Compaction.Store.InsertCompaction(ctx, compaction.Compaction{ID: id, WorkspaceID: ws, ChannelID: ch,
		Trigger: compaction.TriggerManual, RequestedBy: owner.ID, CompactorAgentID: agent, State: compaction.StatePending, CreatedAt: now}))
	id = gen.New()
	put("fileFetch", id, a.app.Files.Store.InsertFileFetchRequest(ctx, files.FileFetchRequest{ID: id, WorkspaceID: ws, MessageID: msg, ChannelID: ch,
		AgentID: agent, RequestedBy: owner.ID, Path: "/home/alice/" + acmeRef + ".txt", State: files.FileFetchPending, CreatedAt: now}))
	id = gen.New()
	put("grant", id, a.app.Hosts.Store.AddGrant(ctx, hosts.Grant{ID: id, WorkspaceID: ws, AgentID: agent, HostID: host,
		Path: "/home/alice/" + acmeRef, Mode: hosts.ModeRead, CreatedBy: owner.ID, CreatedAt: now}))
	id = gen.New()
	put("preview", id, a.app.Preview.Store.Create(ctx, preview.Preview{ID: id, WorkspaceID: ws, AgentID: agent, HostID: host, ChannelID: ch,
		Name: acmeRef + "-preview", ComposePath: "docker-compose.yaml", State: preview.StateRunning, URL: "http://192.0.2.1:41000",
		ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now}))
	// Seed an agent session and log entry so Focus routes/tools are tested even when FeatureFocus is on.
	sessID := gen.New()
	if existing, err := a.app.Sessions.Store.GetOpenByThreadAndAgent(ctx, ws, msg, agent); err == nil {
		sessID = existing.ID
		existing.Name = "fix-acme-session-bug"
		existing.Goal = acmeData + " session goal"
		put("session", sessID, a.app.Sessions.Store.UpdateSessionSummary(ctx, existing))
	} else {
		put("session", sessID, a.app.Sessions.Store.CreateSession(ctx, sessions.Session{
			ID: sessID, WorkspaceID: ws, ThreadRootID: msg, OwnerAgentID: agent,
			Name: "fix-acme-session-bug", Status: sessions.StatusActive, Goal: acmeData + " session goal",
			CurrentVersion: 1, CreatedAt: now, UpdatedAt: now,
		}))
		_ = a.app.Sessions.Store.InsertStateVersion(ctx, sessions.StateVersion{
			ID: gen.New(), WorkspaceID: ws, SessionID: sessID, Version: 1,
			Goal: acmeData + " session goal", Status: sessions.StatusActive,
			Progress: []string{acmeData + " progress"}, Next: []string{acmeData + " next"},
			UpdatedByID: agent, UpdatedByHandle: acmeRef + "-bot", CreatedAt: now,
		})
	}
	entryID := gen.New()
	nextSeq, _ := a.app.Sessions.Store.NextLogSeq(ctx, ws, sessID)
	put("sessionLog", entryID, a.app.Sessions.Store.InsertLogEntry(ctx, sessions.LogEntry{
		ID: entryID, WorkspaceID: ws, SessionID: sessID, Seq: nextSeq,
		Kind: sessions.LogDecision, Decision: acmeData + " log decision", Rationale: acmeData + " rationale",
		ByActorID: &agent, ByLabel: "@" + acmeRef + "-bot", Promote: true, CreatedAt: now,
	}))
	_ = a.app.Sessions.Store.UpsertLogPromotion(ctx, entryID, ws, sessions.PromotionPending, nil, nil, nil)
}

func (s *ctSuite) upload(e *env, token, channel, content string) string {
	s.t.Helper()
	st, body := s.multipart(e, token, "/api/v1/channels/"+channel+"/files", content)
	if st != http.StatusCreated {
		s.t.Fatalf("upload: %d %s", st, body)
	}
	var f struct{ ID string }
	_ = json.Unmarshal([]byte(body), &f)
	return f.ID
}

func (s *ctSuite) multipart(e *env, token, path, content string) (int, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("file", "notes.txt")
	_, _ = part.Write([]byte(content))
	_ = w.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+path, &buf)
	req.Host = e.host
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return send(s.t, req)
}

func send(t *testing.T, req *http.Request) (int, string) {
	t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// --- REST

// pathParam maps a path parameter to an acme object (or, for kinds acme
// has none of, an id that exists nowhere). A new parameter name must be
// added here.
func (s *ctSuite) pathParam(path, name string) (string, bool) {
	switch name {
	case "channelId":
		return s.obj["channel"], true
	case "messageId":
		return s.obj["message"], true
	case "fileId":
		if strings.Contains(path, "/test-runs/") {
			return s.obj["testRunFile"], true
		}
		return s.obj["file"], true
	case "actorId":
		return s.obj["actor"], true
	case "agentId":
		return s.obj["agent"], true
	case "hostId":
		return s.obj["host"], true
	case "tokenId":
		return s.obj["token"], true
	case "slug":
		return s.obj["wiki"], true
	case "sectionId":
		return s.obj["section"], true
	case "scheduleId":
		return s.obj["schedule"], true
	case "automationId":
		return s.obj["automation"], true
	case "testRunId":
		return s.obj["testRun"], true
	case "errorId":
		return s.obj["error"], true
	case "questionId":
		return s.obj["question"], true
	case "savedId":
		return s.obj["saved"], true
	case "emoji":
		return "%F0%9F%91%8D", false
	case "owner":
		return acmeRef, false
	case "repo":
		return "repo", false
	case "version":
		return "1", false
	case "role":
		return "architect", false
	case "id":
		switch {
		case strings.HasPrefix(path, "/planner/tasks/"):
			return s.obj["task"], true
		case strings.HasPrefix(path, "/agents/"):
			return s.obj["agent"], true
		case strings.HasPrefix(path, "/leases/"):
			return s.obj["lease"], true
		case strings.HasPrefix(path, "/file-fetch/"), strings.HasPrefix(path, "/agent/file-fetch/"):
			return s.obj["fileFetch"], true
		case strings.HasPrefix(path, "/compactions/"), strings.HasPrefix(path, "/agent/compactions/"):
			return s.obj["compaction"], true
		case strings.HasPrefix(path, "/delegation-grants/"):
			return s.obj["delegationGrant"], true
		case strings.HasPrefix(path, "/planner/calendars/"):
			return s.obj["calendar"], true
		}
		s.t.Fatalf("cross-tenant suite: no acme object for {id} in %s; map it in pathParam", path)
		return "", false
	case "approvalId":
		return s.obj["approval"], true
	case "grantId":
		if strings.HasPrefix(path, "/workshop/") {
			return s.obj["toolGrant"], true
		}
		return s.obj["grant"], true
	case "extensionId":
		// Round 56b: acme's extension.
		return s.obj["extension"], true
	case "routine":
		return "hook", false
	case "routineId":
		// Round 56c: acme's webhook routine.
		return s.obj["routineState"], true
	case "token":
		// acme's real webhook token: beta must still get nothing.
		return s.obj["webhookToken"], false
	case "connectorId":
		// Round 56a: acme's Workshop connector.
		return s.obj["connector"], true
	case "tool":
		return "search", false
	case "previewId":
		return s.obj["preview"], true
	case "sessionId":
		return s.obj["session"], true
	case "entryId":
		return s.obj["sessionLog"], true
	case "threadId":
		return s.obj["message"], true
	case "path":
		// Round 57: the rest of a preview proxy path.
		return "index.html", false
	case "workspaceId":
		// Round 51: the operator's routes (admin host only).
		return s.obj["workspace"], true
	case "breakGlassId":
		// Round 51b: an operator's access to acme.
		return s.obj["breakglass"], true
	case "planId":
		// Round 51b: the operator's plans (admin host only) and the Focus
		// plans (part 3) share the name; acme's Focus plan.
		return s.obj["focusPlan"], true
	case "deleteRequestId":
		return s.obj["planDelete"], true
	case "workItemId":
		return s.obj["workItem"], true
	case "revision":
		return "1", false
	case "projectId":
		return s.obj["project"], true
	case "environmentId":
		return s.obj["environment"], true
	case "deployId":
		return s.obj["deploy"], true
	case "testSuiteId":
		return s.obj["testSuite"], true
	case "proposalId":
		return s.obj["rulesProposal"], true
	case "requestId":
		// Relay requests live in memory for seconds: acme has none; an id
		// that exists nowhere still has to be refused cleanly.
		return ids.V7{}.New().String(), false
	}
	s.t.Fatalf("cross-tenant suite: no acme object for path parameter %q (%s); map it in pathParam", name, path)
	return "", false
}

// okOnAcmeObject lists operations that may answer 2xx with an acme object
// in the path, and why that is not a leak. Each is still checked for
// leaked data, and acme's state is checked at the end.
var okOnAcmeObject = map[string]string{}

var paramRe = regexp.MustCompile(`\{(\w+)\}`)

func (s *ctSuite) rest() int {
	t := s.t
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	type op struct {
		method, path string
		o            *openapi3.Operation
	}
	var ops []op
	for path, item := range doc.Paths.Map() {
		for method, o := range item.Operations() {
			ops = append(ops, op{method, path, o})
		}
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].o.OperationID < ops[j].o.OperationID })
	// Destructive operations last, so the others still find beta's own
	// credentials working.
	last := func(o op) bool {
		return strings.Contains(o.path, "logout") || strings.Contains(o.path, "emergency") || o.path == "/me/password" ||
			strings.HasPrefix(o.path, "/actors/{actorId}") && o.method == "DELETE"
	}
	sort.SliceStable(ops, func(i, j int) bool { return !last(ops[i]) && last(ops[j]) })

	for _, o := range ops {
		targetsAcme := false
		p := paramRe.ReplaceAllStringFunc(o.path, func(m string) string {
			v, acme := s.pathParam(o.path, m[1:len(m)-1])
			targetsAcme = targetsAcme || acme
			return v
		})
		path := "/api/v1" + p + s.query(o.o)
		token := s.credential(o.path)
		public := o.o.Security != nil && len(*o.o.Security) == 0
		body, ctype := s.body(o.o)

		// Round 51: the operator's API exists only on admin.<domain>; on a
		// customer's subdomain it is not there, whatever the credential.
		if strings.HasPrefix(o.path, "/operator/") {
			for _, e := range []*env{s.beta, s.acme} {
				st, resp := s.call(e, o.method, path, token, body, ctype)
				s.checkLeak(o.o.OperationID+" on a customer host", path, body, resp)
				if st != http.StatusNotFound && st != http.StatusMethodNotAllowed {
					t.Errorf("%s %s (%s) on %s: %d, want 404 or 405", o.method, o.path, o.o.OperationID, e.host, st)
				}
			}
			continue
		}
		// (a) On beta's own subdomain, with beta's credentials.
		st, resp := s.call(s.beta, o.method, path, token, body, ctype)
		s.checkLeak(o.o.OperationID, path, body, resp)
		if targetsAcme {
			s.statuses[st]++
		}
		if targetsAcme && st >= 200 && st < 300 {
			if why, ok := okOnAcmeObject[o.o.OperationID]; !ok {
				t.Errorf("%s %s (%s): beta got %d on an acme object: %.200s", o.method, o.path, o.o.OperationID, st, resp)
			} else {
				t.Logf("%s: 2xx on an acme object allowed: %s", o.o.OperationID, why)
			}
		}
		// (b) On acme's subdomain with a fresh beta credential: refused
		// before anything runs (the credential is revoked as leaked).
		if public || o.path == "/hooks/gitea" {
			continue
		}
		st, resp = s.call(s.acme, o.method, path, s.freshBetaToken(), body, ctype)
		if st != http.StatusUnauthorized {
			t.Errorf("%s %s (%s) on acme's subdomain with beta's token: %d, want 401", o.method, o.path, o.o.OperationID, st)
		}
		s.checkLeak(o.o.OperationID+" on acme", path, body, resp)
	}
	return len(ops)
}

// credential picks beta's credential for an operation: agents call the
// /agent/ routes, guards the /host/ routes, people the rest.
func (s *ctSuite) credential(path string) string {
	switch {
	case strings.HasPrefix(path, "/agent/") || path == "/agent":
		return s.betaAgent
	case strings.HasPrefix(path, "/host/"):
		return s.betaHost
	}
	return betaOwnerToken
}

// freshBetaToken mints a token for beta's owner (each cross-tenant use
// revokes the one used).
func (s *ctSuite) freshBetaToken() string {
	secret, err := identity.NewSecret()
	if err != nil {
		s.t.Fatal(err)
	}
	ctx := db.WithWorkspace(context.Background(), s.betaWS)
	tok := identity.Token{ID: ids.V7{}.New(), ActorID: s.betaOwner, Hash: identity.HashSecret(secret), Label: "suite",
		Prefix: identity.TokenPrefix(secret), CreatedAt: s.beta.clock.Now()}
	if err := s.beta.app.Identity.Store.CreateToken(ctx, tok); err != nil {
		s.t.Fatal(err)
	}
	return secret
}

func (s *ctSuite) call(e *env, method, path, token string, body []byte, ctype string) (int, string) {
	req, _ := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(body))
	req.Host = e.host
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	return send(s.t, req)
}

// checkLeak fails when a response carries acme content, or an acme id that
// beta did not send itself.
func (s *ctSuite) checkLeak(what, path string, body []byte, resp string) {
	s.t.Helper()
	if strings.Contains(strings.ToLower(resp), acmeData) {
		s.t.Errorf("%s: acme data in the response: %.300s", what, resp)
	}
	for _, id := range s.acmeIDs {
		if strings.Contains(resp, id) && !strings.Contains(path, id) && !bytes.Contains(body, []byte(id)) {
			s.t.Errorf("%s: an acme id (%s) beta did not send is in the response: %.300s", what, id, resp)
		}
	}
}

// query fills the required query parameters, and id-like optional ones
// with acme's objects.
func (s *ctSuite) query(o *openapi3.Operation) string {
	v := url.Values{}
	for _, pr := range o.Parameters {
		p := pr.Value
		if p == nil || p.In != "query" {
			continue
		}
		val, ok := s.value(p.Name, p.Schema)
		if !ok && !p.Required {
			continue
		}
		v.Set(p.Name, fmt.Sprint(val))
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

// body builds a request body from the operation's schema: the required
// fields, and every field that names an object filled with acme's.
func (s *ctSuite) body(o *openapi3.Operation) ([]byte, string) {
	if o.RequestBody == nil || o.RequestBody.Value == nil {
		return nil, ""
	}
	c := o.RequestBody.Value.Content
	if mt := c.Get("application/json"); mt != nil {
		v := s.object(mt.Schema)
		b, _ := json.Marshal(v)
		return b, "application/json"
	}
	if c.Get("multipart/form-data") != nil {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, _ := w.CreateFormFile("file", "beta.txt")
		_, _ = part.Write([]byte("beta upload"))
		_ = w.Close()
		return buf.Bytes(), w.FormDataContentType()
	}
	return []byte("beta bytes"), "application/octet-stream"
}

func (s *ctSuite) object(ref *openapi3.SchemaRef) map[string]any {
	out := map[string]any{}
	if ref == nil || ref.Value == nil {
		return out
	}
	sc := ref.Value
	for _, all := range sc.AllOf {
		for k, v := range s.object(all) {
			out[k] = v
		}
	}
	for name, prop := range sc.Properties {
		val, targets := s.value(name, prop)
		if targets || slices.Contains(sc.Required, name) {
			out[name] = val
		}
	}
	return out
}

// value is a plausible value for a field; targets is true when it names an
// acme object.
func (s *ctSuite) value(name string, ref *openapi3.SchemaRef) (any, bool) {
	byName := map[string]string{
		"channel_id": "channel", "thread_root_id": "message", "message_id": "message", "answers_message_id": "message",
		"reply_message_id": "message", "before_id": "message", "after_id": "message", "actor_id": "actor", "owner_id": "actor",
		"partner_id": "agent", "compactor_agent_id": "agent", "host_id": "host", "file_id": "file", "error_id": "error",
		"section_id": "section", "agent_id": "agent", "to_agent_id": "agent", "thread": "message",
		"project_id": "project", "environment_id": "environment", "deploy_id": "deploy", "plan_id": "focusPlan", "work_item_id": "workItem",
	}
	listByName := map[string]string{
		"actor_ids": "actor", "member_ids": "actor", "channel_ids": "channel", "file_ids": "file", "section_ids": "section",
		"task_agent_ids": "agent", "cal_agent_ids": "agent", "ids": "message",
	}
	if k, ok := byName[name]; ok {
		return s.obj[k], true
	}
	if k, ok := listByName[name]; ok {
		return []string{s.obj[k]}, true
	}
	if name == "repo" {
		return acmeRef + "/repo", true
	}
	if ref == nil || ref.Value == nil {
		return "x", false
	}
	sc := ref.Value
	if len(sc.Enum) > 0 {
		return sc.Enum[0], false
	}
	switch {
	case sc.Type.Is("object"):
		return s.object(ref), false
	case sc.Type.Is("array"):
		if sc.MinItems > 0 && sc.Items != nil {
			v, _ := s.value(name, sc.Items)
			return []any{v}, false
		}
		return []any{}, false
	case sc.Type.Is("integer"), sc.Type.Is("number"):
		if sc.Min != nil {
			return *sc.Min, false
		}
		return 1, false
	case sc.Type.Is("boolean"):
		return false, false
	}
	switch sc.Format {
	case "uuid":
		return ids.V7{}.New().String(), false
	case "date-time":
		return s.beta.clock.Now().Add(time.Hour).Format(time.RFC3339), false
	case "date":
		return s.beta.clock.Now().Format("2006-01-02"), false
	}
	v := "beta"
	for uint64(len(v)) < sc.MinLength {
		v += "-beta"
	}
	return v, false
}

// --- MCP

func (s *ctSuite) mcpTools() int {
	t := s.t
	ctx := context.Background()
	sess, err := fakeagent.Connect(ctx, s.beta.srv.URL+"/mcp", s.betaAgent, hostHeader{s.beta.host})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	list, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		args := s.toolArgs(tool)
		raw, _ := json.Marshal(args)
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: args})
		if err != nil {
			continue // a protocol error carries no data
		}
		var out strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				out.WriteString(tc.Text)
			}
		}
		if res.StructuredContent != nil {
			b, _ := json.Marshal(res.StructuredContent)
			out.Write(b)
		}
		s.checkLeak("MCP "+tool.Name, "", raw, out.String())
	}
	return len(list.Tools)
}

// toolArgs fills a tool's arguments: the required ones, and every one that
// names an object pointed at acme's.
func (s *ctSuite) toolArgs(tool *mcp.Tool) map[string]any {
	raw, _ := json.Marshal(tool.InputSchema)
	var sc struct {
		Properties map[string]struct {
			Type any `json:"type"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	_ = json.Unmarshal(raw, &sc)
	refs := map[string]any{
		"thread": s.obj["message"], "message": s.obj["message"], "message_id": s.obj["message"], "root": s.obj["message"],
		"channel": "#" + acmeRef + "-room", "channel_id": s.obj["channel"], "to": "@" + acmeRef + "user",
		"question": s.obj["question"], "into": s.obj["question"], "resource": acmeRef + "-res", "file": s.obj["file"], "file_id": s.obj["file"],
		"slug": s.obj["wiki"], "page": s.obj["wiki"], "agent": "@" + acmeRef + "-bot", "handle": acmeRef + "-bot",
		"id": s.obj["message"], "ids": []string{s.obj["message"]}, "approval": ids.V7{}.New().String(),
		"session": s.obj["session"],
		"project": s.obj["project"], "plan": s.obj["workPlan"], "task": s.obj["workItem"],
		"deploy_id": s.obj["deploy"], "env": "staging",
	}
	args := map[string]any{}
	for name, p := range sc.Properties {
		if v, ok := refs[name]; ok {
			args[name] = v
			continue
		}
		if !slices.Contains(sc.Required, name) {
			continue
		}
		switch fmt.Sprint(p.Type) {
		case "integer", "number":
			args[name] = 1
		case "boolean":
			args[name] = false
		case "array":
			args[name] = []string{"beta"}
		default:
			args[name] = "beta"
		}
	}
	return args
}

// hostHeader sends requests with a Host header (a subdomain).
type hostHeader struct{ host string }

func (h hostHeader) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = h.host
	return http.DefaultTransport.RoundTrip(r)
}

// --- WebSockets

func (s *ctSuite) webSockets() {
	t := s.t
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dial := func(e *env, path, token string) (*websocket.Conn, map[string]any) {
		ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.srv.URL, "http")+path, &websocket.DialOptions{Host: e.host})
		if res != nil && res.Body != nil {
			_ = res.Body.Close()
		}
		if err != nil {
			return nil, nil
		}
		_ = wsjson.Write(ctx, ws, map[string]any{"type": "hello", "token": token})
		var first map[string]any
		if err := wsjson.Read(ctx, ws, &first); err != nil {
			_ = ws.CloseNow()
			return nil, nil
		}
		return ws, first
	}
	// beta's person and agent listen on beta's subdomain.
	var listeners []*websocket.Conn
	for _, tok := range []string{betaOwnerToken, s.betaAgent} {
		ws, first := dial(s.beta, "/ws/ui", tok)
		if ws == nil || first["type"] != "welcome" {
			t.Fatalf("beta's WebSocket: %v", first)
		}
		listeners = append(listeners, ws)
	}
	// acme is busy: a message mentioning everyone, a reply, a reaction.
	m, _ := s.acme.send(server.DevAdminToken, s.obj["channel"], map[string]any{"body": acmeData + " live @" + acmeRef + "-bot"})
	s.acme.send(server.DevAdminToken, s.obj["channel"], map[string]any{"body": acmeData + " live reply", "thread_root_id": m.ID})
	if err := s.acme.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, ws := range listeners {
		rctx, rcancel := context.WithTimeout(ctx, 500*time.Millisecond)
		for {
			var f map[string]any
			if err := wsjson.Read(rctx, ws, &f); err != nil {
				break
			}
			b, _ := json.Marshal(f)
			s.checkLeak(fmt.Sprintf("WebSocket listener %d", i), "", nil, string(b))
		}
		rcancel()
		_ = ws.CloseNow()
	}
	s.dial = dial
}

// crossCredentials runs last: beta's agent and guard credentials on acme's
// subdomain are refused (and revoked as leaked).
func (s *ctSuite) crossCredentials() {
	t := s.t
	for name, c := range map[string]struct{ path, token string }{
		"person": {"/ws/ui", s.freshBetaToken()}, "agent": {"/ws/ui", s.betaAgent}, "guard": {"/ws/host", s.betaHost},
	} {
		ws, first := s.dial(s.acme, c.path, c.token)
		if ws != nil {
			_ = ws.CloseNow()
		}
		if first["type"] == "welcome" {
			t.Errorf("beta's %s was welcomed on acme's %s", name, c.path)
		}
	}
	ctx := context.Background()
	if sess, err := fakeagent.Connect(ctx, s.acme.srv.URL+"/mcp", s.freshBetaToken(), hostHeader{s.acme.host}); err == nil {
		_ = sess.Close()
		t.Error("a beta credential connected to acme's MCP endpoint")
	}
}

// betaStillWorks makes sure beta's own credentials survived the REST pass,
// so that the refusals above were about acme's objects, not a dead token.
func (s *ctSuite) betaStillWorks() {
	for name, c := range map[string]struct{ path, token string }{
		"owner": {"/api/v1/me", betaOwnerToken}, "agent": {"/api/v1/me", s.betaAgent}, "host": {"/api/v1/host/config", s.betaHost},
	} {
		if st, body := s.beta.raw("GET", c.path, c.token, nil); st != http.StatusOK {
			s.t.Fatalf("beta's %s credential stopped working during the suite: %d %s", name, st, body)
		}
	}
}

// --- acme afterwards

func (s *ctSuite) intact() {
	t, a, owner := s.t, s.acme, server.DevAdminToken
	if err := a.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	check := func(path string, want ...string) {
		t.Helper()
		st, body := a.raw("GET", path, owner, nil)
		if st != http.StatusOK {
			t.Errorf("acme %s after the suite: %d %.200s", path, st, body)
			return
		}
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("acme %s after the suite lacks %q: %.300s", path, w, body)
			}
		}
	}
	check("/api/v1/me")
	check("/api/v1/channels/"+s.obj["channel"], acmeData+" room")
	check("/api/v1/messages/"+s.obj["message"]+"/thread", acmeData+" message", acmeData+" reply", "👍")
	check("/api/v1/wiki/"+s.obj["wiki"], acmeData+" wiki body")
	check("/api/v1/planner/tasks", acmeData+" task")
	check("/api/v1/schedules", acmeData+" schedule")
	check("/api/v1/sidebar/sections", acmeData+" section")
	check("/api/v1/sidebar/preferences", acmeData)
	check("/api/v1/actors/"+s.obj["actor"]+"/tokens", s.obj["token"])
	check("/api/v1/agents/"+s.obj["agent"]+"/overview", acmeRef+"-bot")
	check("/api/v1/hosts", acmeRef+"-pc", `"approved"`)
	check("/api/v1/files/"+s.obj["file"]+"/content", acmeData+" file")
	check("/api/v1/test-runs/"+s.obj["testRun"]+"/attachments/"+s.obj["testRunFile"], acmeData+" screenshot")
	check("/api/v1/leases", acmeData+" lease")
	check("/api/v1/questions", acmeData+" question")
	check("/api/v1/git/mappings", acmeRef+"/repo")
	check("/api/v1/projects", acmeData+" project")
	check("/api/v1/projects/"+s.obj["project"]+"/rules", acmeData+" rules")
	check("/api/v1/projects/"+s.obj["project"]+"/environments", acmeData)
	check("/api/v1/projects/"+s.obj["project"]+"/rules/proposals?status=open", acmeData+" proposal")
	check("/api/v1/projects/"+s.obj["project"]+"/test-suites", acmeData)
	check("/api/v1/deploys", acmeData)
	check("/api/v1/deploys/"+s.obj["deploy"]+"/logs", acmeData+" deploy log")
	check("/api/v1/plans", acmeData+" plan")
	check("/api/v1/plans/"+s.obj["focusPlan"]+"/document", acmeData+" goal")
	check("/api/v1/plans/"+s.obj["focusPlan"]+"/delete-requests", acmeData+" delete")
	check("/api/v1/focus/attention", acmeData+" delete")
	check("/api/v1/work?plan_id="+s.obj["workPlan"], acmeData+" item")
	check("/api/v1/work/"+s.obj["workItem"], acmeData+" item")
	check("/api/v1/work/"+s.obj["workItem"]+"/events", `"kind":"created"`)
	check("/api/v1/agent-rules/roles", acmeData+" architect rule")
	check("/api/v1/focus/budget", acmeData+" budget")
	check("/api/v1/focus/metrics", acmeData+" baseline")
	// Part 1c: beta's guard naming acme's project stores nothing for acme.
	if st, body := s.beta.raw("PUT", "/api/v1/host/project-locations", s.betaHost,
		map[string]any{"locations": []map[string]any{{"project_id": s.obj["project"], "path": "/srv/beta"}}}); st != http.StatusNoContent {
		t.Errorf("beta's location report: %d %.200s", st, body)
	}
	if st, body := a.raw("GET", "/api/v1/projects/"+s.obj["project"]+"/locations", owner, nil); st != http.StatusOK || strings.Contains(body, "/srv/beta") {
		t.Errorf("acme's project locations after beta's report: %d %.200s", st, body)
	}
	check("/api/v1/me/emoji", acmeEmoji)
	if st, body := s.beta.raw("GET", "/api/v1/me/emoji", betaOwnerToken, nil); st != http.StatusOK || strings.Contains(body, acmeEmoji) {
		t.Errorf("beta's emoji usage: %d %.200s", st, body)
	}
	if st, _ := a.raw("GET", "/api/v1/me", s.acmeAgent, nil); st != http.StatusOK {
		t.Errorf("acme's agent token after the suite: %d", st)
	}
	if st, _ := a.raw("GET", "/api/v1/host/config", s.acmeHost, nil); st != http.StatusOK {
		t.Errorf("acme's host token after the suite: %d", st)
	}
	var ws struct {
		EmergencyStop struct {
			Active bool `json:"active"`
		} `json:"emergency_stop"`
	}
	a.do("GET", "/api/v1/admin/status", owner, nil, &ws)
	if ws.EmergencyStop.Active {
		t.Error("beta's emergency stop reached acme")
	}
}

// mcpOn is mcpCall on the env's subdomain.
func (e *env) mcpOn(token, tool string, args map[string]any) (string, bool) {
	e.t.Helper()
	ctx := context.Background()
	sess, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", token, hostHeader{e.host})
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		e.t.Fatal(err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}
