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

// The API panel's file access (docs/27 10.2): a directory listing keeps
// files and directories only, a file is read with its blob, an update is
// committed on a new branch with the blob it was made on, and Gitea's
// refusal of a moved file is ErrHeadChanged; a missing path is ErrNotFound.
func TestGiteaFiles(t *testing.T) {
	var updates []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		p := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1/repos/acme/quiz")
		switch {
		case r.Method == "GET" && p == "/contents/bruno" && r.URL.Query().Get("ref") == "plan/p1-quiz":
			_, _ = w.Write([]byte(`[{"path":"bruno/users","type":"dir","size":0},{"path":"bruno/get%20user.bru","type":"file","size":42},{"path":"bruno/link","type":"symlink"}]`))
		case r.Method == "GET" && p == "/contents/bruno/get%2520user.bru":
			_, _ = w.Write([]byte(`{"path":"bruno/get%20user.bru","type":"file","sha":"blob1","encoding":"base64","content":"bWV0YSB7\nfQ=="}`))
		case r.Method == "PUT" && p == "/contents/bruno/get%2520user.bru":
			updates = append(updates, in)
			if in["sha"] != "blob1" {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_, _ = w.Write([]byte(`{"commit":{"sha":"c0ffee"}}`))
		case r.Method == "POST" && p == "/contents/bruno/new.bru":
			updates = append(updates, in)
			if len(updates) > 2 && updates[len(updates)-2]["message"] == "Create" {
				w.WriteHeader(http.StatusUnprocessableEntity) // already there
				return
			}
			_, _ = w.Write([]byte(`{"commit":{"sha":"c1"}}`))
		case r.Method == "DELETE" && p == "/contents/bruno/new.bru":
			updates = append(updates, in)
			if in["sha"] != "blob2" {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_, _ = w.Write([]byte(`{"commit":{"sha":"c2"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g, err := NewGiteaWriter(srv.URL, "write-token")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	list, err := g.ListDir(ctx, "acme", "quiz", "plan/p1-quiz", "bruno")
	if err != nil || len(list) != 2 || !list[0].Dir || list[1].Path != "bruno/get%20user.bru" || list[1].Size != 42 {
		t.Fatalf("ListDir: %+v %v", list, err)
	}
	if _, err := g.ListDir(ctx, "acme", "quiz", "main", "bruno"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing directory: %v", err)
	}
	f, err := g.GetFile(ctx, "acme", "quiz", "plan/p1-quiz", "bruno/get%20user.bru")
	if err != nil || string(f.Content) != "meta {}" || f.SHA != "blob1" {
		t.Fatalf("GetFile: %+v %v", f, err)
	}
	if _, err := g.GetFile(ctx, "acme", "quiz", "main", "nope.bru"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing file: %v", err)
	}
	u := FileUpdate{Path: "bruno/get%20user.bru", Content: "meta {}\n", SHA: "blob1", Message: "Edit", Branch: "plan/p1-quiz", NewBranch: "colony-api/p1-quiz-1"}
	if sha, err := g.UpdateFile(ctx, "acme", "quiz", u); err != nil || sha != "c0ffee" {
		t.Fatalf("UpdateFile: %s %v", sha, err)
	}
	if updates[0]["new_branch"] != "colony-api/p1-quiz-1" || updates[0]["content"] != "bWV0YSB7fQo=" || updates[0]["branch"] != "plan/p1-quiz" {
		t.Fatalf("the update: %+v", updates[0])
	}
	u.SHA = "old"
	if _, err := g.UpdateFile(ctx, "acme", "quiz", u); !errors.Is(err, ErrHeadChanged) {
		t.Fatalf("a moved file: %v", err)
	}
	// A new file (no SHA) is a POST; a second one is refused.
	c := FileUpdate{Path: "bruno/new.bru", Content: "meta {}\n", Message: "Create", Branch: "plan/p1-quiz"}
	if sha, err := g.UpdateFile(ctx, "acme", "quiz", c); err != nil || sha != "c1" {
		t.Fatalf("create: %s %v", sha, err)
	}
	if _, has := updates[2]["sha"]; has || updates[2]["content"] != "bWV0YSB7fQo=" {
		t.Fatalf("the create: %+v", updates[2])
	}
	if _, err := g.UpdateFile(ctx, "acme", "quiz", c); !errors.Is(err, ErrHeadChanged) {
		t.Fatalf("a file already there: %v", err)
	}
	// A removal is a DELETE with the blob.
	d := FileUpdate{Path: "bruno/new.bru", SHA: "blob2", Message: "Remove", Branch: "plan/p1-quiz", Delete: true}
	if sha, err := g.UpdateFile(ctx, "acme", "quiz", d); err != nil || sha != "c2" {
		t.Fatalf("delete: %s %v", sha, err)
	}
	if _, has := updates[4]["content"]; has || updates[4]["sha"] != "blob2" {
		t.Fatalf("the delete: %+v", updates[4])
	}
	d.SHA = "old"
	if _, err := g.UpdateFile(ctx, "acme", "quiz", d); !errors.Is(err, ErrHeadChanged) {
		t.Fatalf("deleting a moved file: %v", err)
	}
}
