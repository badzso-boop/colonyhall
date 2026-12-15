// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// The workspace language: Hungarian by default, only an admin changes it,
// and from then on the server's chat texts, the approval question and the
// guard's config follow it.
func TestWorkspaceLanguage(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	general := e.generalID()
	_, memberTok := e.createUser("anna", "Anna")

	var lang apispec.LanguageSettings
	if s := e.do("GET", "/api/v1/settings/language", memberTok, nil, &lang); s != http.StatusOK || lang.Language != apispec.Hu {
		t.Fatalf("default language: %d %q", s, lang.Language)
	}
	if s := e.do("PUT", "/api/v1/settings/language", memberTok, apispec.SetLanguageRequest{Language: apispec.En}, nil); s != http.StatusForbidden {
		t.Fatalf("member set language: %d, want 403", s)
	}
	if s := e.do("PUT", "/api/v1/settings/language", server.DevAdminToken, map[string]any{"language": "de"}, nil); s != http.StatusBadRequest {
		t.Fatalf("unknown language: %d, want 400", s)
	}

	// Hungarian before the change.
	ops := e.createChannel("ops")
	patch := map[string]any{"description": "Deploys"}
	if s := e.do("PATCH", "/api/v1/channels/"+ops, server.DevAdminToken, patch, nil); s != http.StatusOK {
		t.Fatalf("patch channel: %d", s)
	}
	if notes := e.systemBodies(ops); len(notes) == 0 || !strings.Contains(notes[len(notes)-1], "frissítette a csatorna leírását") {
		t.Fatalf("hungarian note: %q", notes)
	}

	if s := e.do("PUT", "/api/v1/settings/language", server.DevAdminToken, apispec.SetLanguageRequest{Language: apispec.En}, &lang); s != http.StatusOK || lang.Language != apispec.En {
		t.Fatalf("set language: %d %q", s, lang.Language)
	}

	// Channel notes in English from now on.
	patch = map[string]any{"description": "Deploys and incidents"}
	if s := e.do("PATCH", "/api/v1/channels/"+ops, server.DevAdminToken, patch, nil); s != http.StatusOK {
		t.Fatalf("patch channel: %d", s)
	}
	if notes := e.systemBodies(ops); !strings.Contains(notes[len(notes)-1], "updated the channel description") {
		t.Fatalf("english note: %q", notes)
	}

	// The guard gets the language with its config.
	hostID, hostTok := e.enroll("machine-1")
	var cfg apispec.HostConfig
	if s := e.do("GET", "/api/v1/host/config", hostTok, nil, &cfg); s != http.StatusOK || cfg.Language == nil || *cfg.Language != apispec.En {
		t.Fatalf("host config language: %d %v", s, cfg.Language)
	}

	// The approval question and its options are English, and its English
	// approve option approves.
	_, sourceTok := createSandboxedAgent(e, hostID, "projects", "Projects Agent")
	createFullAccessAgent(e, hostID, "agy-homelab", "Homelab Agent")
	var msg apispec.Message
	if s := e.do("POST", "/api/v1/channels/"+general+"/messages", sourceTok, apispec.SendMessageRequest{Body: "@agy-homelab deploy it"}, &msg); s != http.StatusCreated {
		t.Fatalf("send: %d", s)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	var qList apispec.QuestionList
	if s := e.do("GET", "/api/v1/questions?state=open", server.DevAdminToken, nil, &qList); s != http.StatusOK || len(qList.Questions) != 1 {
		t.Fatalf("questions: %d %d", s, len(qList.Questions))
	}
	q := qList.Questions[0]
	if !strings.HasPrefix(q.Text, "@projects would give @agy-homelab a task") {
		t.Fatalf("question text: %q", q.Text)
	}
	if !slices.Equal(q.Options, []string{"Approve", "Deny"}) {
		t.Fatalf("question options: %v", q.Options)
	}
	if s := e.do("POST", "/api/v1/questions/"+q.Id.String()+"/answer", server.DevAdminToken, apispec.AnswerQuestionRequest{Answer: "Approve"}, nil); s != http.StatusOK {
		t.Fatalf("answer: %d", s)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	var dels apispec.DelegationList
	if s := e.do("GET", "/api/v1/delegations?state=approved", server.DevAdminToken, nil, &dels); s != http.StatusOK || len(dels.Delegations) != 1 {
		t.Fatalf("approved delegations: %d %d", s, len(dels.Delegations))
	}
}
