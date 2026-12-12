// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The write side against a Gitea API double: the token goes in the
// header, an open pull request is reused, a merge is bound to the head
// commit, and Gitea's refusals map to ErrNotMergeable / ErrHeadChanged.
func TestGiteaWriter(t *testing.T) {
	var created, merges []map[string]any
	mergeCode := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token write-token" {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		p := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/acme/quiz")
		switch {
		case r.Method == "GET" && p == "/branches/plan/p1-quiz":
			http.NotFound(w, r)
		case r.Method == "GET" && p == "/branches/main":
			_, _ = w.Write([]byte(`{"name":"main"}`))
		case r.Method == "POST" && p == "/branches":
			created = append(created, in)
			w.WriteHeader(http.StatusCreated)
		case r.Method == "GET" && p == "/pulls":
			_, _ = w.Write([]byte(`[{"number":4,"state":"open","html_url":"https://g/acme/quiz/pulls/4","head":{"ref":"colony/a/p1-1","sha":"abc"},"base":{"ref":"plan/p1-quiz"}}]`))
		case r.Method == "POST" && p == "/pulls":
			_, _ = w.Write([]byte(`{"number":5,"state":"open","mergeable":true,"html_url":"https://g/acme/quiz/pulls/5","head":{"ref":"colony/a/p1-2","sha":"def"},"base":{"ref":"plan/p1-quiz"}}`))
		case r.Method == "GET" && p == "/pulls/5":
			_, _ = w.Write([]byte(`{"number":5,"state":"closed","merged":true,"html_url":"https://g/acme/quiz/pulls/5","head":{"ref":"colony/a/p1-2","sha":"def"},"base":{"ref":"plan/p1-quiz"}}`))
		case r.Method == "GET" && p == "/commits/abc/status":
			_, _ = w.Write([]byte(`{"state":"failure","total_count":2,"statuses":[{"status":"success","target_url":"https://ci/1"},{"status":"failure","target_url":"https://ci/2"}]}`))
		case r.Method == "GET" && p == "/commits/def/status":
			_, _ = w.Write([]byte(`{"state":"","total_count":0,"statuses":[]}`))
		case r.Method == "GET" && p == "/commits/fff/status":
			_, _ = w.Write([]byte(`{"state":"pending","total_count":1,"statuses":[{"status":"pending","target_url":"https://ci/3"}]}`))
		case r.Method == "GET" && p == "/pulls/4/files":
			_, _ = w.Write([]byte(`[{"filename":"docs/a.md"},{"filename":"docs/new.md","previous_filename":"README.md"}]`))
		case r.Method == "POST" && p == "/pulls/4/merge":
			merges = append(merges, in)
			w.WriteHeader(mergeCode)
		default:
			http.Error(w, r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	defer srv.Close()
	g, err := NewGiteaWriter(srv.URL, "write-token", "https://g")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if o, r, ok := g.RepoOf("https://g/acme/quiz.git"); !ok || o != "acme" || r != "quiz" {
		t.Fatalf("RepoOf: %s %s %v", o, r, ok)
	}
	if _, _, ok := g.RepoOf("https://elsewhere.example.com/acme/quiz"); ok {
		t.Fatal("another host's repository")
	}
	if ok, err := g.BranchExists(ctx, "acme", "quiz", "plan/p1-quiz"); err != nil || ok {
		t.Fatalf("a missing branch: %v %v", ok, err)
	}
	if ok, err := g.BranchExists(ctx, "acme", "quiz", "main"); err != nil || !ok {
		t.Fatalf("main: %v %v", ok, err)
	}
	if err := g.CreateBranch(ctx, "acme", "quiz", "plan/p1-quiz", "main"); err != nil || len(created) != 1 ||
		created[0]["new_branch_name"] != "plan/p1-quiz" || created[0]["old_branch_name"] != "main" {
		t.Fatalf("create branch: %v %v", err, created)
	}
	p, err := g.OpenPull(ctx, "acme", "quiz", "colony/a/p1-1", "plan/p1-quiz", "t", "b")
	if err != nil || p.Number != 4 || p.HeadSHA != "abc" {
		t.Fatalf("the open pull request is reused: %+v %v", p, err)
	}
	if p, err = g.OpenPull(ctx, "acme", "quiz", "colony/a/p1-2", "plan/p1-quiz", "t", "b"); err != nil || p.Number != 5 || !p.Mergeable {
		t.Fatalf("a new pull request: %+v %v", p, err)
	}
	if p, err = g.GetPull(ctx, "acme", "quiz", 5); err != nil || !p.Merged || p.State != "closed" {
		t.Fatalf("get: %+v %v", p, err)
	}
	for sha, want := range map[string]Checks{"abc": {State: ChecksFailure, URL: "https://ci/2"}, "def": {State: ChecksNone},
		"fff": {State: ChecksPending, URL: "https://ci/3"}} {
		if c, err := g.Checks(ctx, "acme", "quiz", sha); err != nil || c != want {
			t.Fatalf("checks of %s: %+v %v, want %+v", sha, c, err, want)
		}
	}
	if files, err := g.PullFiles(ctx, "acme", "quiz", 4); err != nil || len(files) != 3 || files[2] != "README.md" {
		t.Fatalf("the pull request's files (a rename is both paths): %v %v", files, err)
	}
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{Style: "squash", Title: "P-1/1 · x", Message: "m", HeadSHA: "abc"}); err != nil ||
		merges[0]["Do"] != "squash" || merges[0]["head_commit_id"] != "abc" || merges[0]["MergeTitleField"] != "P-1/1 · x" {
		t.Fatalf("merge: %v %v", err, merges)
	}
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{Style: "rebase!", HeadSHA: "abc"}); err != nil || merges[1]["Do"] != "merge" {
		t.Fatalf("an unknown style merges: %v %v", err, merges)
	}
	mergeCode = http.StatusMethodNotAllowed
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{HeadSHA: "abc"}); !errors.Is(err, ErrNotMergeable) {
		t.Fatalf("a conflict: %v", err)
	}
	mergeCode = http.StatusConflict
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{HeadSHA: "abc"}); !errors.Is(err, ErrHeadChanged) {
		t.Fatalf("a moved head: %v", err)
	}
	mergeCode = http.StatusInternalServerError
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{HeadSHA: "abc"}); !errors.Is(err, ErrWriteFailed) || strings.Contains(err.Error(), "write-token") {
		t.Fatalf("a server error: %v", err)
	}
}
