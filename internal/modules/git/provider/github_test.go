// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// githubDouble is a GitHub REST API double for one repository (acme/quiz).
type githubDouble struct {
	mu        sync.Mutex
	srv       *httptest.Server
	calls     []string         // "METHOD path?query"
	bodies    []map[string]any // the JSON bodies, in order
	mergeCode int
	putCode   int
	refCode   int
	pulls     string // the JSON list GET /pulls answers
	createPR  int    // the status of POST /pulls
}

func newGitHubDouble(t *testing.T) (*githubDouble, *GitHubWriter) {
	t.Helper()
	d := &githubDouble{mergeCode: http.StatusOK, putCode: http.StatusCreated, refCode: http.StatusCreated, pulls: "[]",
		createPR: http.StatusCreated}
	d.srv = httptest.NewServer(http.HandlerFunc(d.serve))
	t.Cleanup(d.srv.Close)
	g, err := NewGitHubWriter("gh-write-token", d.srv.URL+"/api/v3")
	if err != nil {
		t.Fatal(err)
	}
	return d, g
}

func (d *githubDouble) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer gh-write-token" || r.Header.Get("Accept") != "application/vnd.github+json" ||
		r.Header.Get("X-GitHub-Api-Version") == "" || r.Header.Get("User-Agent") != "colonyhall" {
		http.Error(w, "bad headers", http.StatusUnauthorized)
		return
	}
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	d.mu.Lock()
	d.calls = append(d.calls, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v3/repos/acme/quiz")+"?"+r.URL.RawQuery)
	d.bodies = append(d.bodies, in)
	d.mu.Unlock()
	p := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v3/repos/acme/quiz")
	switch {
	case r.Method == "GET" && p == "/branches/plan/p1-quiz":
		http.NotFound(w, r)
	case r.Method == "GET" && (p == "/branches/main" || p == "/branches/colony/a/p1-1"):
		_, _ = w.Write([]byte(`{"name":"main"}`))
	case r.Method == "GET" && p == "/git/ref/heads/main":
		_, _ = w.Write([]byte(`{"ref":"refs/heads/main","object":{"sha":"m41n"}}`))
	case r.Method == "GET" && p == "/git/ref/heads/plan/p1-quiz":
		_, _ = w.Write([]byte(`{"ref":"refs/heads/plan/p1-quiz","object":{"sha":"p1an"}}`))
	case r.Method == "GET" && p == "/git/ref/heads/gone":
		http.NotFound(w, r)
	case r.Method == "POST" && p == "/git/refs":
		w.WriteHeader(d.refCode)
	case r.Method == "GET" && p == "/pulls":
		_, _ = w.Write([]byte(d.pulls))
	case r.Method == "POST" && p == "/pulls":
		w.WriteHeader(d.createPR)
		_, _ = w.Write([]byte(`{"number":5,"state":"open","mergeable":null,"html_url":"https://github.com/acme/quiz/pull/5","head":{"ref":"colony/a/p1-2","sha":"def"},"base":{"ref":"plan/p1-quiz"}}`))
	case r.Method == "GET" && p == "/pulls/5":
		_, _ = w.Write([]byte(`{"number":5,"state":"closed","merged":true,"mergeable":false,"html_url":"https://github.com/acme/quiz/pull/5","head":{"ref":"colony/a/p1-2","sha":"def"},"base":{"ref":"plan/p1-quiz"}}`))
	case r.Method == "GET" && strings.HasPrefix(p, "/commits/") && strings.HasSuffix(p, "/check-runs"):
		_, _ = w.Write([]byte(checkRunsFor(strings.Split(p, "/")[2])))
	case r.Method == "GET" && strings.HasPrefix(p, "/commits/") && strings.HasSuffix(p, "/status"):
		_, _ = w.Write([]byte(statusFor(strings.Split(p, "/")[2])))
	case r.Method == "GET" && p == "/pulls/4/files":
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`[{"filename":"docs/a.md"},{"filename":"docs/new.md","previous_filename":"README.md"}]`))
		} else {
			_, _ = w.Write([]byte(`[]`))
		}
	case r.Method == "PUT" && p == "/pulls/4/merge":
		w.WriteHeader(d.mergeCode)
		_, _ = w.Write([]byte(`{"merged":true}`))
	case r.Method == "GET" && p == "/contents/bruno":
		_, _ = w.Write([]byte(`[{"path":"bruno/a.bru","type":"file","size":12},{"path":"bruno/env","type":"dir"},{"path":"bruno/link","type":"symlink"}]`))
	case r.Method == "GET" && p == "/contents/bruno/a.bru":
		c := base64.StdEncoding.EncodeToString([]byte("meta {\n  name: a\n}\n"))
		_, _ = w.Write([]byte(`{"path":"bruno/a.bru","type":"file","sha":"b10b","encoding":"base64","content":"` + c[:8] + `\n` + c[8:] + `"}`))
	case r.Method == "GET" && (p == "/contents/missing" || p == "/contents/missing.bru"):
		http.NotFound(w, r)
	case (r.Method == "PUT" || r.Method == "DELETE") && strings.HasPrefix(p, "/contents/"):
		w.WriteHeader(d.putCode)
		_, _ = w.Write([]byte(`{"commit":{"sha":"c0mm1t"}}`))
	default:
		http.Error(w, r.Method+" "+r.URL.Path, http.StatusTeapot)
	}
}

func checkRunsFor(sha string) string {
	switch sha {
	case "ok":
		return `{"total_count":2,"check_runs":[{"status":"completed","conclusion":"success","html_url":"https://ci/ok"},{"status":"completed","conclusion":"skipped","html_url":"https://ci/skip"}]}`
	case "red":
		return `{"total_count":2,"check_runs":[{"status":"in_progress","html_url":"https://ci/run"},{"status":"completed","conclusion":"failure","html_url":"https://ci/red"}]}`
	case "run":
		return `{"total_count":1,"check_runs":[{"status":"queued","details_url":"https://ci/queued"}]}`
	case "cancel":
		return `{"total_count":1,"check_runs":[{"status":"completed","conclusion":"cancelled","html_url":"https://ci/cancelled"}]}`
	}
	return `{"total_count":0,"check_runs":[]}`
}

func statusFor(sha string) string {
	switch sha {
	case "ok":
		return `{"state":"success","total_count":1,"statuses":[{"state":"success","target_url":"https://ext/ok"}]}`
	case "ext-red":
		return `{"state":"failure","total_count":2,"statuses":[{"state":"success","target_url":"https://ext/1"},{"state":"error","target_url":"https://ext/2"}]}`
	case "ext-wait":
		return `{"state":"pending","total_count":1,"statuses":[{"state":"pending","target_url":"https://ext/wait"}]}`
	}
	return `{"state":"pending","total_count":0,"statuses":[]}` // GitHub's answer for no status
}

// The write side against a GitHub API double: the token and API headers go
// on every request, an open pull request is reused, a branch is made from
// the head of another, and the merge is bound to the reviewed commit.
func TestGitHubWriterBranchesAndPulls(t *testing.T) {
	d, g := newGitHubDouble(t)
	ctx := context.Background()

	if ok, err := g.BranchExists(ctx, "acme", "quiz", "plan/p1-quiz"); err != nil || ok {
		t.Fatalf("missing branch: %v %v", ok, err)
	}
	if ok, err := g.BranchExists(ctx, "acme", "quiz", "main"); err != nil || !ok {
		t.Fatalf("main: %v %v", ok, err)
	}
	if err := g.CreateBranch(ctx, "acme", "quiz", "plan/p1-quiz", "main"); err != nil {
		t.Fatal(err)
	}
	if in := d.bodies[len(d.bodies)-1]; in["ref"] != "refs/heads/plan/p1-quiz" || in["sha"] != "m41n" {
		t.Fatalf("the new ref: %v", in)
	}
	// Created meanwhile (422 and the branch is there): fine.
	d.refCode = http.StatusUnprocessableEntity
	if err := g.CreateBranch(ctx, "acme", "quiz", "colony/a/p1-1", "main"); err != nil {
		t.Fatalf("created meanwhile: %v", err)
	}
	// 422 and still missing: an error.
	if err := g.CreateBranch(ctx, "acme", "quiz", "plan/p1-quiz", "main"); !errors.Is(err, ErrWriteFailed) {
		t.Fatalf("422 without the branch: %v", err)
	}
	if err := g.CreateBranch(ctx, "acme", "quiz", "x", "gone"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("from a missing branch: %v", err)
	}

	// An open pull request is reused (queried by owner:head and base).
	d.pulls = `[{"number":4,"state":"open","mergeable":true,"html_url":"https://github.com/acme/quiz/pull/4","head":{"ref":"colony/a/p1-1","sha":"abc"},"base":{"ref":"plan/p1-quiz"}}]`
	p, err := g.OpenPull(ctx, "acme", "quiz", "colony/a/p1-1", "plan/p1-quiz", "P-1/1", "body")
	if err != nil || p.Number != 4 || p.HeadSHA != "abc" || !p.Mergeable || p.State != "open" {
		t.Fatalf("reused: %+v %v", p, err)
	}
	if last := d.calls[len(d.calls)-1]; !strings.Contains(last, "head=acme%3Acolony%2Fa%2Fp1-1") || !strings.Contains(last, "base=plan%2Fp1-quiz") {
		t.Fatalf("the query: %s", last)
	}
	// None open: one is created; a null mergeable counts as mergeable.
	d.pulls = "[]"
	p, err = g.OpenPull(ctx, "acme", "quiz", "colony/a/p1-2", "plan/p1-quiz", "P-1/2", "the summary")
	if err != nil || p.Number != 5 || !p.Mergeable || p.URL != "https://github.com/acme/quiz/pull/5" {
		t.Fatalf("created: %+v %v", p, err)
	}
	if in := d.bodies[len(d.bodies)-1]; in["head"] != "colony/a/p1-2" || in["base"] != "plan/p1-quiz" || in["body"] != "the summary" {
		t.Fatalf("the new pull request: %v", in)
	}
	// 422 on create and none open: an error, not a silent empty pull request.
	d.createPR = http.StatusUnprocessableEntity
	if _, err := g.OpenPull(ctx, "acme", "quiz", "colony/a/p1-3", "plan/p1-quiz", "t", "b"); !errors.Is(err, ErrWriteFailed) {
		t.Fatalf("422 opening: %v", err)
	}

	got, err := g.GetPull(ctx, "acme", "quiz", 5)
	if err != nil || !got.Merged || got.State != "closed" || got.Head != "colony/a/p1-2" || got.Base != "plan/p1-quiz" {
		t.Fatalf("GetPull: %+v %v", got, err)
	}

	files, err := g.PullFiles(ctx, "acme", "quiz", 4)
	if err != nil || strings.Join(files, ",") != "docs/a.md,docs/new.md,README.md" {
		t.Fatalf("files: %v %v", files, err)
	}
}

// Merge is bound to the reviewed head; GitHub's 409 (the head moved) is
// ErrHeadChanged and 405 (not mergeable: a conflict, a branch rule) is
// ErrNotMergeable, as on Gitea.
func TestGitHubWriterMerge(t *testing.T) {
	d, g := newGitHubDouble(t)
	ctx := context.Background()
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{Style: "squash", Title: "P-1/1 · Save", Message: "m", HeadSHA: "abc"}); err != nil {
		t.Fatal(err)
	}
	in := d.bodies[len(d.bodies)-1]
	if in["sha"] != "abc" || in["merge_method"] != "squash" || in["commit_title"] != "P-1/1 · Save" {
		t.Fatalf("the merge: %v", in)
	}
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{Style: "rebase", HeadSHA: "abc"}); err != nil ||
		d.bodies[len(d.bodies)-1]["merge_method"] != "merge" {
		t.Fatalf("an unknown style merges: %v %v", err, d.bodies[len(d.bodies)-1])
	}
	d.mergeCode = http.StatusConflict
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{HeadSHA: "abc"}); !errors.Is(err, ErrHeadChanged) {
		t.Fatalf("head moved: %v", err)
	}
	d.mergeCode = http.StatusMethodNotAllowed
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{HeadSHA: "abc"}); !errors.Is(err, ErrNotMergeable) {
		t.Fatalf("conflict: %v", err)
	}
	d.mergeCode = http.StatusInternalServerError
	if err := g.Merge(ctx, "acme", "quiz", 4, MergeOptions{HeadSHA: "abc"}); !errors.Is(err, ErrWriteFailed) || strings.Contains(err.Error(), "gh-write-token") {
		t.Fatalf("a provider failure (and no token in it): %v", err)
	}
}

// Checks combines check runs and commit statuses with the Gitea adapter's
// meaning.
func TestGitHubWriterChecks(t *testing.T) {
	_, g := newGitHubDouble(t)
	ctx := context.Background()
	for _, tc := range []struct{ sha, state, url string }{
		{"none", ChecksNone, ""},
		{"ok", ChecksSuccess, "https://ci/ok"},
		{"red", ChecksFailure, "https://ci/red"}, // a failure wins over a running job
		{"run", ChecksPending, "https://ci/queued"},
		{"cancel", ChecksFailure, "https://ci/cancelled"},
		{"ext-red", ChecksFailure, "https://ext/2"},
		{"ext-wait", ChecksPending, "https://ext/wait"},
	} {
		c, err := g.Checks(ctx, "acme", "quiz", tc.sha)
		if err != nil || c.State != tc.state || c.URL != tc.url {
			t.Errorf("%s: %+v %v, want %s %s", tc.sha, c, err, tc.state, tc.url)
		}
	}
}

// The contents API: a directory listing without symlinks, a file decoded
// from base64 with its blob, a missing path as ErrNotFound; an update is
// bound to the blob, a new branch is made first, and GitHub's refusals
// (409, 422; 404 on a delete) are ErrHeadChanged.
func TestGitHubWriterContents(t *testing.T) {
	d, g := newGitHubDouble(t)
	ctx := context.Background()

	list, err := g.ListDir(ctx, "acme", "quiz", "plan/p1-quiz", "bruno")
	if err != nil || len(list) != 2 || list[0].Path != "bruno/a.bru" || list[0].Size != 12 || !list[1].Dir {
		t.Fatalf("ListDir: %+v %v", list, err)
	}
	if !strings.Contains(d.calls[len(d.calls)-1], "ref=plan%2Fp1-quiz") {
		t.Fatalf("the ref: %s", d.calls[len(d.calls)-1])
	}
	if _, err := g.ListDir(ctx, "acme", "quiz", "main", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing dir: %v", err)
	}
	if _, err := g.ListDir(ctx, "acme", "quiz", "main", "bruno/a.bru"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a file is no directory: %v", err)
	}
	f, err := g.GetFile(ctx, "acme", "quiz", "main", "bruno/a.bru")
	if err != nil || string(f.Content) != "meta {\n  name: a\n}\n" || f.SHA != "b10b" {
		t.Fatalf("GetFile: %+v %v", f, err)
	}
	if _, err := g.GetFile(ctx, "acme", "quiz", "main", "bruno"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a directory is no file: %v", err)
	}
	if _, err := g.GetFile(ctx, "acme", "quiz", "main", "missing.bru"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing file: %v", err)
	}

	// An update of an existing file on the plan branch.
	sha, err := g.UpdateFile(ctx, "acme", "quiz", FileUpdate{Path: "bruno/a.bru", Content: "x", SHA: "b10b", Message: "edit", Branch: "plan/p1-quiz"})
	if err != nil || sha != "c0mm1t" {
		t.Fatalf("update: %q %v", sha, err)
	}
	in := d.bodies[len(d.bodies)-1]
	if in["sha"] != "b10b" || in["branch"] != "plan/p1-quiz" || in["content"] != base64.StdEncoding.EncodeToString([]byte("x")) {
		t.Fatalf("the update: %v", in)
	}
	// A new file on a new branch made from the plan branch.
	if _, err := g.UpdateFile(ctx, "acme", "quiz", FileUpdate{Path: "bruno/b.bru", Content: "y", Message: "new", Branch: "plan/p1-quiz",
		NewBranch: "colony-api/p1-quiz-1"}); err != nil {
		t.Fatal(err)
	}
	n := len(d.bodies)
	if ref := d.bodies[n-2]; ref["ref"] != "refs/heads/colony-api/p1-quiz-1" || ref["sha"] != "p1an" {
		t.Fatalf("the new branch: %v", ref)
	}
	if put := d.bodies[n-1]; put["branch"] != "colony-api/p1-quiz-1" || put["sha"] != nil {
		t.Fatalf("a new file has no blob: %v", put)
	}
	// The new branch is already there: refused, as on Gitea.
	d.refCode = http.StatusUnprocessableEntity
	if _, err := g.UpdateFile(ctx, "acme", "quiz", FileUpdate{Path: "bruno/b.bru", Content: "y", Branch: "plan/p1-quiz",
		NewBranch: "main"}); !errors.Is(err, ErrHeadChanged) {
		t.Fatalf("an existing new branch: %v", err)
	}
	d.refCode = http.StatusCreated
	for _, code := range []int{http.StatusConflict, http.StatusUnprocessableEntity} {
		d.putCode = code
		if _, err := g.UpdateFile(ctx, "acme", "quiz", FileUpdate{Path: "bruno/a.bru", Content: "x", SHA: "old", Branch: "plan/p1-quiz"}); !errors.Is(err, ErrHeadChanged) {
			t.Fatalf("%d: %v", code, err)
		}
	}
	// A delete sends the blob and no content; a gone file moved meanwhile.
	d.putCode = http.StatusOK
	if _, err := g.UpdateFile(ctx, "acme", "quiz", FileUpdate{Path: "bruno/a.bru", SHA: "b10b", Message: "rm", Branch: "plan/p1-quiz", Delete: true}); err != nil {
		t.Fatal(err)
	}
	if del := d.bodies[len(d.bodies)-1]; del["sha"] != "b10b" || del["content"] != nil || !strings.HasPrefix(d.calls[len(d.calls)-1], "DELETE ") {
		t.Fatalf("the delete: %v %s", del, d.calls[len(d.calls)-1])
	}
	d.putCode = http.StatusNotFound
	if _, err := g.UpdateFile(ctx, "acme", "quiz", FileUpdate{Path: "bruno/a.bru", SHA: "b10b", Branch: "plan/p1-quiz", Delete: true}); !errors.Is(err, ErrHeadChanged) {
		t.Fatalf("a gone file: %v", err)
	}
}

func TestGitHubWriterRepoOf(t *testing.T) {
	g, err := NewGitHubWriter("t", "")
	if err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]string{
		"https://github.com/badzso-boop/for-humanity":      "badzso-boop/for-humanity",
		"https://github.com/badzso-boop/for-humanity.git":  "badzso-boop/for-humanity",
		"https://GitHub.com/acme/quiz/":                    "acme/quiz",
		"http://www.github.com/acme/quiz":                  "acme/quiz",
		"git@github.com:acme/quiz.git":                     "acme/quiz",
		"git@github.com:acme/quiz":                         "acme/quiz",
		"ssh://git@github.com/acme/quiz.git":               "acme/quiz",
		"  https://github.com/acme/quiz  ":                 "acme/quiz",
		"https://github.com/acme":                          "",
		"https://github.com/acme/quiz/pull/4":              "",
		"https://gitea.example.com/acme/quiz":              "",
		"https://github.com.evil.example/acme/quiz":        "",
		"git@gitea.example.com:acme/quiz.git":              "",
		"ftp://github.com/acme/quiz":                       "",
		"":                                                 "",
		"https://api.github.com/repos/acme/quiz":           "",
		"https://github.com//quiz":                         "",
		"https://github.com/acme/quiz.git/extra/segments/": "",
	} {
		owner, repo, ok := g.RepoOf(raw)
		got := ""
		if ok {
			got = owner + "/" + repo
		}
		if got != want {
			t.Errorf("RepoOf(%q) = %q, want %q", raw, got, want)
		}
	}
	// GitHub Enterprise: the API host's repositories, not github.com's.
	ghe, err := NewGitHubWriter("t", "https://ghe.example.com/api/v3/")
	if err != nil {
		t.Fatal(err)
	}
	if o, r, ok := ghe.RepoOf("https://ghe.example.com/acme/quiz"); !ok || o != "acme" || r != "quiz" {
		t.Fatalf("GHE: %s %s %v", o, r, ok)
	}
	if _, _, ok := ghe.RepoOf("https://github.com/acme/quiz"); ok {
		t.Fatal("a GHE writer took a github.com repository")
	}
	for _, bad := range []struct{ token, api string }{{"", ""}, {"t", "not a url"}, {"t", "ftp://x"}} {
		if _, err := NewGitHubWriter(bad.token, bad.api); err == nil {
			t.Errorf("NewGitHubWriter(%q, %q) accepted", bad.token, bad.api)
		}
	}
}

// A fine-grained personal access token cannot read check runs (403, live
// test 2026-12-16): the GitHub Actions runs of the commit stand in for
// them; with no Actions access either, Checks fails instead of reading
// "no CI" and letting the merge through.
func TestGitHubWriterChecksWithoutChecksPermission(t *testing.T) {
	actions := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
		case strings.HasSuffix(r.URL.Path, "/actions/runs"):
			if r.URL.Query().Get("head_sha") != "abc" {
				t.Errorf("head_sha: %s", r.URL.RawQuery)
			}
			w.WriteHeader(actions)
			if actions == http.StatusOK {
				_, _ = w.Write([]byte(`{"workflow_runs":[{"status":"completed","conclusion":"failure","html_url":"https://ci/run/1"}]}`))
			}
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = w.Write([]byte(`{"total_count":0,"statuses":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	g, err := NewGitHubWriter("t", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c, err := g.Checks(context.Background(), "acme", "quiz", "abc")
	if err != nil || c.State != ChecksFailure || c.URL != "https://ci/run/1" {
		t.Fatalf("from the Actions runs: %+v %v", c, err)
	}
	actions = http.StatusForbidden
	if c, err := g.Checks(context.Background(), "acme", "quiz", "abc"); err == nil {
		t.Fatalf("no check runs and no Actions access read as %+v, want an error", c)
	}
}
