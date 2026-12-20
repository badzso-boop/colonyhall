// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// A Focus plan's texts follow the workspace language: the template's chapter
// titles and the word for the human's go-ahead in the orchestrator's note
// (live test, 2026-12-16: an English workspace got Hungarian chapter titles
// and `("Mehet" by @tom)`).
func TestPlanTextsFollowTheWorkspaceLanguage(t *testing.T) {
	for _, tc := range []struct {
		lang, chapter1, chapter11, goWord, notWord string
	}{
		{"hu", "## 1. Cél és háttér", "## 11. Átvételi jegyzőkönyv", `("Mehet" by @norbi)`, "Goal and background"},
		{"en", "## 1. Goal and background", "## 11. Acceptance record", `("Go" by @norbi)`, "Cél és háttér"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			e := focusEnv(t)
			owner := server.DevAdminToken
			if tc.lang != "hu" {
				if st := e.do("PUT", "/api/v1/settings/language", owner, map[string]any{"language": tc.lang}, nil); st != http.StatusOK {
					t.Fatalf("set language: %d", st)
				}
			}

			// The template, from plan_create (the architect's copy).
			planID, _ := readyPlan(t, e)
			orch := e.newRoleAgent(t, "orch", "orchestrator")
			w1 := e.newRoleAgent(t, "coder-1", "worker")
			if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id,
				"worker_ids": []string{w1.id}, "parallelism": 1, "approve_breakdown": false}, nil); st != http.StatusCreated {
				t.Fatalf("go: %d", st)
			}
			if err := e.app.Drain(context.Background()); err != nil {
				t.Fatal(err)
			}
			var in apispec.Inbox
			if st := e.do("GET", "/api/v1/agent/inbox", orch.token, nil, &in); st != http.StatusOK {
				t.Fatalf("orchestrator inbox: %d", st)
			}
			found := false
			for _, it := range in.Items {
				if strings.Contains(it.Body, "is ready (") {
					found = true
					if !strings.Contains(it.Body, tc.goWord) {
						t.Fatalf("the orchestrator's note: %q, want %s", it.Body, tc.goWord)
					}
				}
			}
			if !found {
				t.Fatalf("no ready note in the orchestrator's inbox: %+v", in.Items)
			}

			// The template of a plan a human starts in the PWA.
			var c apispec.FocusPlanCreated
			if st := e.do("POST", "/api/v1/plans", owner, map[string]any{"title": "Post notifications", "channel_id": e.generalID()},
				&c); st != http.StatusCreated {
				t.Fatalf("create: %d", st)
			}
			if !strings.Contains(c.File, tc.chapter1) || !strings.Contains(c.File, tc.chapter11) || strings.Contains(c.File, tc.notWord) {
				t.Fatalf("template in %s:\n%s", tc.lang, c.File)
			}
		})
	}
}
