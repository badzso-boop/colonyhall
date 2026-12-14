// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"fmt"
	"hash/crc32"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/modules/git/provider"
	"colonyhall/internal/server"
)

// fakeWriter is a git provider's write side in memory: branches with their
// head commits, pull requests, the checks of a commit and merges.
type fakeWriter struct {
	mu        sync.Mutex
	branches  map[string]string // name -> head sha
	pulls     []*provider.Pull
	checks    map[string]provider.Checks   // sha -> checks; none when missing
	conflicts map[int]bool                 // pull number -> not mergeable
	merged    map[int]string               // pull number -> the head the merge was bound to
	styles    map[int]string               // pull number -> merge style
	created   []string                     // branches the server created
	files     map[int][]string             // pull number -> changed paths
	tree      map[string]map[string]string // branch -> path -> content (the API panel, part 12c)
	commits   int
	// beforeOpen runs once, before the next pull request opens (outside the
	// lock): a concurrent request in between.
	beforeOpen func()
	// failOpen counts the provider failures still to come when a pull
	// request to this base opens in this repository ("repo base").
	failOpen map[string]int
}

func newFakeWriter() *fakeWriter {
	return &fakeWriter{branches: map[string]string{"main": "0000000aaa"}, checks: map[string]provider.Checks{},
		conflicts: map[int]bool{}, merged: map[int]string{}, styles: map[int]string{}, files: map[int][]string{}, tree: map[string]map[string]string{}}
}

func (f *fakeWriter) RepoOf(raw string) (string, string, bool) {
	rest, ok := strings.CutPrefix(raw, "https://git.example.com/")
	parts := strings.Split(rest, "/")
	if !ok || len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// push moves a branch (the worker pushes); an open pull request from it follows.
func (f *fakeWriter) push(branch, sha string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.branches[branch] = sha
	for _, p := range f.pulls {
		if p.Head == branch && p.State == "open" {
			p.HeadSHA = sha
		}
	}
}

func (f *fakeWriter) setChecks(sha, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks[sha] = provider.Checks{State: state, URL: "https://ci.example.com/" + sha}
}

func (f *fakeWriter) BranchExists(_ context.Context, _, _, branch string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.branches[branch]
	return ok, nil
}

func (f *fakeWriter) CreateBranch(_ context.Context, _, _, branch, from string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.branches[branch] = f.branches[from]
	f.created = append(f.created, branch+"<-"+from)
	return nil
}

func (f *fakeWriter) OpenPull(_ context.Context, owner, repo, head, base, _, body string) (provider.Pull, error) {
	if h := f.beforeOpen; h != nil {
		f.beforeOpen = nil
		h()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if k := repo + " " + base; f.failOpen[k] > 0 {
		f.failOpen[k]--
		return provider.Pull{}, fmt.Errorf("gitea: 502 bad gateway")
	}
	for _, p := range f.pulls {
		if p.Head == head && p.Base == base && p.State == "open" && strings.HasPrefix(p.URL, "https://git.example.com/"+owner+"/"+repo+"/") {
			return *p, nil
		}
	}
	if _, ok := f.branches[head]; !ok {
		return provider.Pull{}, fmt.Errorf("no branch %s", head)
	}
	if body == "" {
		return provider.Pull{}, fmt.Errorf("an empty description")
	}
	n := len(f.pulls) + 1
	p := &provider.Pull{Number: n, URL: fmt.Sprintf("https://git.example.com/%s/%s/pulls/%d", owner, repo, n), State: "open",
		Mergeable: true, Head: head, Base: base, HeadSHA: f.branches[head]}
	f.pulls = append(f.pulls, p)
	return *p, nil
}

func (f *fakeWriter) GetPull(_ context.Context, _, _ string, number int) (provider.Pull, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.pulls[number-1], nil
}

func (f *fakeWriter) Checks(_ context.Context, _, _, sha string) (provider.Checks, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.checks[sha]; ok {
		return c, nil
	}
	return provider.Checks{State: provider.ChecksNone}, nil
}

func (f *fakeWriter) PullFiles(_ context.Context, _, _ string, number int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.files[number]), nil
}

func blobOf(content string) string {
	return fmt.Sprintf("blob%08x", crc32.ChecksumIEEE([]byte(content)))
}

func (f *fakeWriter) ListDir(_ context.Context, _, _, ref, dir string) ([]provider.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	files, ok := f.tree[ref]
	if !ok {
		return nil, provider.ErrNotFound
	}
	prefix := strings.Trim(dir, "/") + "/"
	seen := map[string]bool{}
	var out []provider.Entry
	for path, content := range files {
		rest, ok := strings.CutPrefix(path, prefix)
		if !ok {
			continue
		}
		name, _, sub := strings.Cut(rest, "/")
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, provider.Entry{Path: prefix + name, Dir: sub, Size: int64(len(content))})
	}
	if len(out) == 0 {
		return nil, provider.ErrNotFound
	}
	slices.SortFunc(out, func(a, b provider.Entry) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

func (f *fakeWriter) GetFile(_ context.Context, _, _, ref, path string) (provider.File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	content, ok := f.tree[ref][path]
	if !ok {
		return provider.File{}, provider.ErrNotFound
	}
	return provider.File{Path: path, Content: []byte(content), SHA: blobOf(content)}, nil
}

func (f *fakeWriter) UpdateFile(_ context.Context, _, _ string, u provider.FileUpdate) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	base, ok := f.tree[u.Branch]
	if !ok {
		return "", provider.ErrNotFound
	}
	old, ok := base[u.Path]
	switch {
	case u.SHA == "" && !u.Delete: // a new file
		if ok {
			return "", provider.ErrHeadChanged
		}
	case !ok || blobOf(old) != u.SHA:
		return "", provider.ErrHeadChanged
	}
	target := u.Branch
	if u.NewBranch != "" { // created only with the commit, as on the forge
		if _, exists := f.tree[u.NewBranch]; exists {
			return "", provider.ErrHeadChanged
		}
		target = u.NewBranch
		copied := map[string]string{}
		for k, v := range base {
			copied[k] = v
		}
		f.tree[target] = copied
	}
	if u.Delete {
		delete(f.tree[target], u.Path)
	} else {
		f.tree[target][u.Path] = u.Content
	}
	f.commits++
	sha := fmt.Sprintf("c0mm1t%04d", f.commits)
	f.branches[target] = sha
	for _, p := range f.pulls {
		if p.Head == target && p.State == "open" {
			p.HeadSHA = sha
		}
	}
	return sha, nil
}

func (f *fakeWriter) Merge(_ context.Context, _, _ string, number int, o provider.MergeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.pulls[number-1]
	switch {
	case f.conflicts[number]:
		return provider.ErrNotMergeable
	case p.HeadSHA != o.HeadSHA:
		return provider.ErrHeadChanged
	}
	p.State, p.Merged = "closed", true
	f.merged[number] = o.HeadSHA
	f.styles[number] = o.Style
	if head, ok := f.tree[p.Head]; ok { // the API panel's edit lands on the plan branch
		merged := map[string]string{}
		for k, v := range head {
			merged[k] = v
		}
		f.tree[p.Base] = merged
	}
	f.branches[p.Base] = "merge-" + o.HeadSHA
	return nil
}

// The Focus plan, part 9 (docs/27 9.2-9.4): integration is code. With the
// server's write token, a reviewed item gets a pull request from the
// worker's branch to the plan branch (the plan branch is created from main
// first) and no human card; pending checks wait; failed checks, a commit
// nobody reviewed and a conflict send it back to the worker with what to
// do; once the reviewed commit's checks pass, the server merges exactly that
// commit. After the last item the final pull request to main is opened and
// waits for a human (a card on the Focus list); the server never merges it.
func TestWorkIntegrationAsCode(t *testing.T) {
	fw := newFakeWriter()
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitWriter = fw })
	owner := server.DevAdminToken
	ctx := context.Background()
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app",
		"repos": []map[string]any{{"url": "https://git.example.com/acme/quiz-app", "provider": "gitea"}}}, nil); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	base := "/api/v1/plans/" + planID
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"parallelism": 1, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	for _, args := range []map[string]any{
		{"title": "Save the result", "size": "S", "refs": []string{"K1", "E1"}, "areas": []string{"backend/quiz/"}},
		{"title": "List the results", "size": "S", "refs": []string{"K2", "E2"}, "areas": []string{"backend/list/"}},
	} {
		args["plan"], args["project"] = "P-1", "quiz-app"
		if text, isErr := e.mcpCall(orch.token, "work_create", args); isErr {
			t.Fatalf("work_create: %s", text)
		}
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	integrate := func() {
		t.Helper()
		if _, err := e.app.Work.IntegrateDue(ctx, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	// deliver: the worker starts the item, pushes sha and submits; a human passes the review.
	deliver := func(ref, sha string) apispec.FocusWorkItem {
		t.Helper()
		var id string
		for _, it := range e.items(t, planID) {
			if "P-1/"+fmt.Sprint(it.Number) == ref {
				id = it.Id.String()
			}
		}
		if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": ref}); isErr {
			t.Fatalf("work_start %s: %s", ref, text)
		}
		items := e.items(t, planID)
		var it apispec.FocusWorkItem
		for _, x := range items {
			if x.Id.String() == id {
				it = x
			}
		}
		fw.push(it.Branch, sha)
		submit := map[string]any{"task": ref, "summary": "Did " + ref + ".", "checklist": []map[string]any{{"item": "tests", "status": "ok"}},
			"commit": sha, "test_run": e.passedRun(t, w1.token, id)}
		if text, isErr := e.mcpCall(w1.token, "work_submit", submit); isErr {
			t.Fatalf("work_submit %s: %s", ref, text)
		}
		if st := e.do("POST", "/api/v1/work/"+id+"/review", owner, map[string]any{"pass": true, "findings": []map[string]any{
			{"severity": "suggested", "reason": "name the index"}}}, &it); st != http.StatusOK || it.State != "integration" {
			t.Fatalf("review pass %s: %d %+v", ref, st, it)
		}
		return it
	}
	item := func(n int) apispec.FocusWorkItem {
		t.Helper()
		integrate()
		return e.items(t, planID)[n]
	}

	// P-1/1: the pull request to the plan branch, created from main.
	it := deliver("P-1/1", "aaa1111aaa")
	if att := e.attention(t); !slices.Contains(att, "work_integration P-1/1") {
		t.Fatalf("before the pull request a human could integrate: %v", att)
	}
	it = item(1)
	var detail apispec.FocusPlanDetail
	e.do("GET", base, owner, nil, &detail)
	plan := detail.Plan
	if it.State != "integration" || it.PrNumber == nil || *it.PrNumber != 1 || it.PrUrl != "https://git.example.com/acme/quiz-app/pulls/1" ||
		len(fw.created) != 1 || fw.created[0] != plan.PlanBranch+"<-main" || fw.pulls[0].Base != plan.PlanBranch {
		t.Fatalf("the pull request: %+v created=%v pulls=%+v plan branch=%s", it, fw.created, fw.pulls, plan.PlanBranch)
	}
	if att := e.attention(t); slices.Contains(att, "work_integration P-1/1") {
		t.Fatalf("a human card while the server integrates: %v", att)
	}

	// Pending checks wait; failed checks send it back with the job's link.
	fw.setChecks("aaa1111aaa", provider.ChecksPending)
	if it = item(1); it.State != "integration" {
		t.Fatalf("pending checks: %+v", it)
	}
	fw.setChecks("aaa1111aaa", provider.ChecksFailure)
	if it = item(1); it.State != "fix" || it.Rounds != 1 || len(it.Findings) != 1 || !strings.Contains(it.Findings[0].Reason, "https://ci.example.com/aaa1111aaa") {
		t.Fatalf("failed checks: %+v", it)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if inbox, _ := e.mcpCall(w1.token, "inbox", map[string]any{}); !strings.Contains(inbox, "checks of the pull request") {
		t.Fatalf("the worker is told: %s", inbox)
	}

	// The fix: the same pull request follows the branch; green checks merge the reviewed commit.
	deliver("P-1/1", "bbb2222bbb")
	fw.setChecks("bbb2222bbb", provider.ChecksSuccess)
	if it = item(1); it.State != "integrated" || fw.merged[1] != "bbb2222bbb" || len(fw.pulls) != 1 {
		t.Fatalf("merged: %+v merged=%v", it, fw.merged)
	}

	// P-1/2: a commit nobody reviewed is not merged.
	deliver("P-1/2", "ccc3333ccc")
	if it = item(2); it.PrNumber == nil || *it.PrNumber != 2 {
		t.Fatalf("P-1/2's pull request: %+v", it)
	}
	fw.push(it.Branch, "ddd4444ddd")
	if it = item(2); it.State != "fix" || !strings.Contains(it.Findings[0].Reason, "moved past the reviewed commit") || len(fw.merged) != 1 {
		t.Fatalf("an unreviewed commit: %+v merged=%v", it, fw.merged)
	}

	// A conflict with the plan branch sends it back with the rebase to do.
	deliver("P-1/2", "ddd4444ddd")
	fw.conflicts[2] = true
	if it = item(2); it.State != "fix" || !strings.Contains(it.Findings[0].Reason, "conflicts with "+plan.PlanBranch) {
		t.Fatalf("a conflict: %+v", it)
	}
	fw.conflicts[2] = false
	deliver("P-1/2", "eee5555eee")
	if it = item(2); it.State != "integrated" || fw.merged[2] != "eee5555eee" {
		t.Fatalf("P-1/2 merged: %+v merged=%v", it, fw.merged)
	}

	// The last item: the final pull request to main waits for a human.
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if len(fw.pulls) != 3 || fw.pulls[2].Head != plan.PlanBranch || fw.pulls[2].Base != "main" || fw.pulls[2].Merged {
		t.Fatalf("the final pull request: %+v", fw.pulls)
	}
	var run apispec.FocusPlanRun
	if st := e.do("GET", base+"/run", owner, nil, &run); st != http.StatusOK || run.FinalPrUrl == nil || *run.FinalPrUrl != fw.pulls[2].URL {
		t.Fatalf("the run's final pull request: %d %+v", st, run)
	}
	// Without a tester the plan waits for a human's acceptance right away
	// (part 12a); the acceptance card carries the final pull request.
	if att := e.attentionItems(t, "plan_acceptance"); len(att) != 1 || att[0].Reason == nil || *att[0].Reason != fw.pulls[2].URL {
		t.Fatalf("the acceptance card with the final pull request: %+v", att)
	}
	var pl apispec.FocusPlanDetail
	if st := e.do("GET", base, owner, nil, &pl); st != http.StatusOK || pl.Plan.State != apispec.FocusPlanStateAcceptance {
		t.Fatalf("the plan waits for acceptance: %d %s", st, pl.Plan.State)
	}
	integrate()
	if len(fw.pulls) != 3 || len(fw.merged) != 2 {
		t.Fatalf("the server never merges the final pull request: %+v", fw.merged)
	}

	// The acceptance (part 12b): the plan closes once the human merged the
	// final pull request; until then it waits, with the merge card.
	if st := e.do("POST", base+"/acceptances", owner, map[string]any{"accept": true}, nil); st != http.StatusCreated {
		t.Fatalf("accept: %d", st)
	}
	closeDue := func() int {
		t.Helper()
		n, err := e.app.Work.CloseDue(ctx, t.Logf)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := closeDue(); n != 0 {
		t.Fatalf("closed before the merge: %d", n)
	}
	if att := e.attentionItems(t, "work_final_pr"); len(att) != 1 || len(e.attentionItems(t, "plan_acceptance")) != 0 {
		t.Fatalf("an accepted plan waits for the merge: %+v", att)
	}
	if st := e.do("GET", base, owner, nil, &pl); st != http.StatusOK || pl.Plan.State != apispec.FocusPlanStateAcceptance {
		t.Fatalf("accepted, not merged: %d %s", st, pl.Plan.State)
	}
	fw.mu.Lock()
	fw.pulls[2].State, fw.pulls[2].Merged = "closed", true
	fw.mu.Unlock()
	if n := closeDue(); n != 1 {
		t.Fatalf("closed after the merge: %d", n)
	}
	if st := e.do("GET", base, owner, nil, &pl); st != http.StatusOK || pl.Plan.State != apispec.FocusPlanStateClosed {
		t.Fatalf("the plan after the merge: %d %s", st, pl.Plan.State)
	}
	if n := closeDue(); n != 0 || len(e.attentionItems(t, "work_final_pr")) != 0 {
		t.Fatalf("a closed plan is no longer watched: %d", n)
	}
}

// The Focus plan, 17/5 (Norbi's decision, 2026-12-12): a plan that changes
// two projects gets a final pull request in each repository, the plan's own
// project first; the run lists both, each has its card, and the accepted
// plan closes only once both are merged.
func TestWorkFinalPRPerProject(t *testing.T) {
	fw := newFakeWriter()
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitWriter = fw })
	owner := server.DevAdminToken
	ctx := context.Background()
	projects := map[string]string{}
	// quiz-cli squashes its items into the plan branch (13.10); quiz-app keeps merge commits.
	for _, ps := range [][2]string{{"quiz-cli", "squash"}, {"quiz-app", "merge"}} {
		name, style := ps[0], ps[1]
		var pr apispec.Project
		if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": name, "merge_style": style,
			"repos": []map[string]any{{"url": "https://git.example.com/acme/" + name, "provider": "gitea"}}}, &pr); st != http.StatusCreated ||
			string(pr.MergeStyle) != style {
			t.Fatalf("project %s: %d", name, st)
		}
		projects[name] = pr.Id.String()
	}
	planID, _ := readyPlanIn(t, e, "quiz-app") // the plan's own (main) project
	base := "/api/v1/plans/" + planID
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"parallelism": 1, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	// The first item is in the other project: the main one still comes first.
	for _, args := range []map[string]any{
		{"title": "The CLI lists the results", "project": "quiz-cli", "refs": []string{"K2", "E2"}, "areas": []string{"cmd/"}},
		{"title": "Save the result", "project": "quiz-app", "refs": []string{"K1", "E1"}, "areas": []string{"backend/quiz/"}},
	} {
		args["plan"], args["size"] = "P-1", "S"
		if text, isErr := e.mcpCall(orch.token, "work_create", args); isErr {
			t.Fatalf("work_create: %s", text)
		}
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	// quiz-cli's final pull request fails to open once (the provider is
	// down): the run keeps it with number 0 and the loop tries again (17/5).
	fw.mu.Lock()
	fw.failOpen = map[string]int{"quiz-cli main": 1}
	fw.mu.Unlock()
	for i, sha := range []string{"aaa1111aaa", "bbb2222bbb"} {
		n := i + 1 // in order: one worker, parallelism 1
		ref := fmt.Sprintf("P-1/%d", n)
		if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": ref}); isErr {
			t.Fatalf("work_start %s: %s", ref, text)
		}
		var it apispec.FocusWorkItem
		for _, x := range e.items(t, planID) {
			if x.Number == n {
				it = x
			}
		}
		fw.push(it.Branch, sha)
		submit := map[string]any{"task": ref, "summary": "Did " + ref + ".", "checklist": []map[string]any{{"item": "tests", "status": "ok"}},
			"commit": sha, "test_run": e.passedRun(t, w1.token, it.Id.String())}
		if text, isErr := e.mcpCall(w1.token, "work_submit", submit); isErr {
			t.Fatalf("work_submit %s: %s", ref, text)
		}
		if st := e.do("POST", "/api/v1/work/"+it.Id.String()+"/review", owner, map[string]any{"pass": true}, nil); st != http.StatusOK {
			t.Fatalf("review %s: %d", ref, st)
		}
		fw.setChecks(sha, provider.ChecksSuccess)
		for range 2 {
			if _, err := e.app.Work.IntegrateDue(ctx, t.Logf); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	fw.mu.Lock()
	styles := []string{fw.styles[1], fw.styles[2]}
	fw.mu.Unlock()
	if styles[0] != "squash" || styles[1] != "merge" {
		t.Fatalf("each project's merge style: %v", styles)
	}
	var pending apispec.FocusPlanRun
	if st := e.do("GET", base+"/run", owner, nil, &pending); st != http.StatusOK || len(pending.FinalPrs) != 2 ||
		pending.FinalPrs[0].Number == 0 || pending.FinalPrs[1].Number != 0 || pending.FinalPrs[1].Url != "" {
		t.Fatalf("quiz-cli's final pull request waits for a retry: %d %+v", st, pending.FinalPrs)
	}
	if n, err := e.app.Work.RetryFinalPRs(ctx, t.Logf); err != nil || n != 1 {
		t.Fatalf("the retry opens it: %d %v", n, err)
	}
	if n, err := e.app.Work.RetryFinalPRs(ctx, t.Logf); err != nil || n != 0 {
		t.Fatalf("nothing left to retry: %d %v", n, err)
	}
	var run apispec.FocusPlanRun
	if st := e.do("GET", base+"/run", owner, nil, &run); st != http.StatusOK || len(run.FinalPrs) != 2 {
		t.Fatalf("two final pull requests: %d %+v (pulls %+v)", st, run, fw.pulls)
	}
	app, cli := run.FinalPrs[0], run.FinalPrs[1]
	if app.RepoUrl != "https://git.example.com/acme/quiz-app" || cli.RepoUrl != "https://git.example.com/acme/quiz-cli" ||
		run.FinalPrUrl == nil || *run.FinalPrUrl != app.Url || !strings.Contains(app.Url, "/acme/quiz-app/") || !strings.Contains(cli.Url, "/acme/quiz-cli/") ||
		app.ProjectId == nil || app.ProjectId.String() != projects["quiz-app"] {
		t.Fatalf("the main project's first: %+v", run.FinalPrs)
	}
	fw.mu.Lock()
	appPR, cliPR := fw.pulls[app.Number-1], fw.pulls[cli.Number-1]
	fw.mu.Unlock()
	if appPR.Base != "main" || cliPR.Base != "main" || appPR.Head != cliPR.Head {
		t.Fatalf("both from the plan branch to main: %+v %+v", appPR, cliPR)
	}
	if st := e.do("POST", base+"/acceptances", owner, map[string]any{"accept": true}, nil); st != http.StatusCreated {
		t.Fatalf("accept: %d", st)
	}
	if att := e.attentionItems(t, "work_final_pr"); len(att) != 2 {
		t.Fatalf("a card per final pull request: %+v", att)
	}
	closeDue := func() int {
		t.Helper()
		n, err := e.app.Work.CloseDue(ctx, t.Logf)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	fw.mu.Lock()
	appPR.State, appPR.Merged = "closed", true
	fw.mu.Unlock()
	if n := closeDue(); n != 0 {
		t.Fatal("closed with the other project's final pull request open")
	}
	if att := e.attentionItems(t, "work_final_pr"); len(att) != 1 {
		t.Fatalf("the merged one's card goes, the other's stays: %+v", att)
	}
	var marked apispec.FocusPlanRun
	e.do("GET", base+"/run", owner, nil, &marked)
	if m := marked.FinalPrs[0].Merged; m == nil || !*m || (marked.FinalPrs[1].Merged != nil && *marked.FinalPrs[1].Merged) {
		t.Fatalf("quiz-app's is marked merged: %+v", marked.FinalPrs)
	}
	fw.mu.Lock()
	cliPR.State, cliPR.Merged = "closed", true
	fw.mu.Unlock()
	if n := closeDue(); n != 1 {
		t.Fatal("not closed once every final pull request is merged")
	}
	var pl apispec.FocusPlanDetail
	if st := e.do("GET", base, owner, nil, &pl); st != http.StatusOK || pl.Plan.State != apispec.FocusPlanStateClosed {
		t.Fatalf("the plan: %d %s", st, pl.Plan.State)
	}
}
