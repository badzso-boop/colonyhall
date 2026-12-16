// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Integration is code, not an agent (docs/27 9.2): for an item whose review
// (and test) passed, the server opens a pull request from the worker's
// branch to the plan branch, waits for its checks and merges the reviewed
// commit. A conflict, failed checks or a commit nobody reviewed send the
// item back to its worker. After the last item the server opens the final
// pull request to the default branch; only a human merges it (D-27).

// Git is the write side of the projects' git provider, with the server's
// own write token. nil: integration stays a human's step (F2).
type Git interface {
	// Repo returns the write access to a repository of a project; false
	// when the server has no write token for its provider.
	Repo(ctx context.Context, workspaceID ids.ID, repoURL string) (GitRepo, bool)
}

// GitRepo is one repository's write side.
type GitRepo interface {
	BranchExists(ctx context.Context, branch string) (bool, error)
	CreateBranch(ctx context.Context, branch, from string) error
	// OpenPull returns the open pull request from head to base, opening one
	// when there is none.
	OpenPull(ctx context.Context, head, base, title, body string) (Pull, error)
	// Pull returns the pull request with the checks of its head commit.
	Pull(ctx context.Context, number int) (Pull, error)
	// Merge merges the pull request when its head is still headSHA:
	// ErrNotMergeable on a conflict, ErrHeadChanged when the head moved.
	Merge(ctx context.Context, number int, style, title, message, headSHA string) error
	// PullFiles lists the paths the pull request changes.
	PullFiles(ctx context.Context, number int) ([]string, error)
	// ListDir lists one directory of a ref (the API panel, 10.2);
	// ErrGitNotFound when it is missing.
	ListDir(ctx context.Context, ref, dir string) ([]GitEntry, error)
	// ReadFile reads one file of a ref; ErrGitNotFound when it is missing.
	ReadFile(ctx context.Context, ref, path string) (GitFile, error)
	// UpdateFile commits a file's new content on branch, or on newBranch
	// made from branch; sha is the blob the edit was made on
	// (ErrHeadChanged when the file moved); an empty sha creates the file
	// (ErrHeadChanged when it is there). It returns the commit.
	UpdateFile(ctx context.Context, branch, newBranch, path, content, sha, message string) (string, error)
	// DeleteFile removes a file the same way; sha is its blob.
	DeleteFile(ctx context.Context, branch, newBranch, path, sha, message string) (string, error)
}

// GitEntry is one item of a directory listing.
type GitEntry struct {
	Path string
	Dir  bool
	Size int64
}

// GitFile is a file's content at a ref, with its blob SHA.
type GitFile struct {
	Content string
	SHA     string
}

// ErrGitNotFound: the provider has no such branch, directory or file.
var ErrGitNotFound = errors.New("not found in the repository")

// Pull is a pull request with its checks.
type Pull struct {
	Number    int
	URL       string
	Open      bool
	Merged    bool
	HeadSHA   string
	Checks    string // ChecksNone | ChecksPending | ChecksSuccess | ChecksFailure
	ChecksURL string
}

// Check states of a pull request's head.
const (
	ChecksNone    = "none"
	ChecksPending = "pending"
	ChecksSuccess = "success"
	ChecksFailure = "failure"
)

// Errors of GitRepo.Merge.
var (
	ErrNotMergeable = errors.New("the pull request cannot be merged")
	ErrHeadChanged  = errors.New("the pull request's head moved")
)

// KindIntegration is a work item log entry of the integration (pull
// request opened, waiting for checks).
const KindIntegration = "integration"

// EventFinalPR: the plan's final pull request is open, waiting for a human.
const EventFinalPR = "work.final_pr"

// IntegrationBatch is how many items one round of the loop looks at.
const IntegrationBatch = 50

// IntegrationInterval is how often the loop runs.
const IntegrationInterval = 30 * time.Second

// IntegrationLoop runs IntegrateDue every interval until ctx ends. ctx must
// be in system mode: the loop reads every workspace's waiting items and
// narrows to the item's workspace for the work itself.
func (s *Service) IntegrationLoop(ctx context.Context, interval time.Duration, logf func(msg string, args ...any)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n, err := s.IntegrateDue(ctx, logf); err != nil && ctx.Err() == nil {
			logf("work: integration round failed", "err", err)
		} else if n > 0 {
			logf("work: items integrated", "count", n)
		}
		if s.Git != nil {
			if n, err := s.MergeAPIPulls(ctx, logf); err != nil && ctx.Err() == nil {
				logf("work: API-panel pull request round failed", "err", err)
			} else if n > 0 {
				logf("work: API-panel pull requests merged", "count", n)
			}
			if n, err := s.RetryFinalPRs(ctx, logf); err != nil && ctx.Err() == nil {
				logf("work: final pull request retry round failed", "err", err)
			} else if n > 0 {
				logf("work: final pull requests opened on retry", "count", n)
			}
			if n, err := s.CloseDue(ctx, logf); err != nil && ctx.Err() == nil {
				logf("work: closing round failed", "err", err)
			} else if n > 0 {
				logf("work: accepted plans closed", "count", n)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// IntegrateDue takes the next step for every item waiting for integration
// and returns how many were integrated. An item's provider error is logged
// and retried next round; it never changes the item.
func (s *Service) IntegrateDue(ctx context.Context, logf func(msg string, args ...any)) (int, error) {
	if s.Git == nil {
		return 0, nil
	}
	items, err := s.Store.InIntegration(ctx, IntegrationBatch)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, it := range items {
		done, err := s.integrateOne(db.WithWorkspace(ctx, it.WorkspaceID), it)
		if err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			logf("work: integration step failed", "item_id", it.ID.String(), "err", err)
			continue
		}
		if done {
			n++
		}
	}
	return n, nil
}

// Why the server cannot integrate an item (integration_blocked).
const (
	blockedNoProject = "no_project"
	blockedNoRepo    = "no_repo"
	blockedNoWriter  = "no_writer"
	blockedLookup    = "lookup" // the project could not be read: retried, told nobody
)

// repoFor returns the item's repository: the first one of its project (or
// the plan's project) and its default branch. Without one, blocked says
// why: no project, or a project without a repository.
func (s *Service) repoFor(ctx context.Context, by identity.Actor, p plans.Plan, it Item) (url, base, blocked string) {
	pid := it.ProjectID
	if pid == nil {
		pid = p.ProjectID
	}
	if pid == nil || s.Projects == nil {
		return "", "", blockedNoProject
	}
	pr, err := s.Projects.Get(ctx, by, *pid)
	if errors.Is(err, projects.ErrNotFound) {
		return "", "", blockedNoProject
	}
	if err != nil {
		return "", "", blockedLookup
	}
	if len(pr.Repos) == 0 || pr.Repos[0].URL == "" {
		return "", "", blockedNoRepo
	}
	base = pr.Repos[0].DefaultBranch
	if base == "" {
		base = "main"
	}
	return pr.Repos[0].URL, base, ""
}

// integrationBlocked tells the human who said "Mehet" once why the server
// cannot integrate the plan's items (live test, 2026-12-16: P-2 had no
// project, and its reviewed and tested items waited in integration without
// a word). One signal per plan, reason and project or repository: a human
// fixes it once for every item, and a new problem after the fix is told
// again. It goes into the supervisor's combined notice; no agent is woken,
// as none of them can fix it.
func (s *Service) integrationBlocked(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, reason, what string) error {
	var note string
	switch reason {
	case blockedNoProject:
		note = fmt.Sprintf("the server cannot integrate %s: %s has no project, so it has no repository to merge into. "+
			"Set the plan's project (PUT /api/v1/plans/%s/project); the waiting items go on by themselves.", Ref(p.Number, it.Number), p.Ref(), p.ID)
	case blockedNoRepo:
		note = fmt.Sprintf("the server cannot integrate %s: its project has no repository. Add one to the project; "+
			"the waiting items go on by themselves.", Ref(p.Number, it.Number))
	default:
		note = fmt.Sprintf("the server cannot integrate %s: it has no write token for %s (COLONY_GITHUB_WRITE_TOKEN or "+
			"COLONY_GITEA_WRITE_TOKEN, docs/27 13.22). Integrate by hand, or add the token and restart the server.", Ref(p.Number, it.Number), what)
	}
	key := fmt.Sprintf("integration_blocked:%s:%s:%s", p.ID, reason, what)
	_, err := s.signal(ctx, by, p, r, &it, SignalIntegration, key, TargetHuman, note)
	return err
}

// projectOf is the id of the item's project, or the plan's.
func projectOf(p plans.Plan, it Item) string {
	if it.ProjectID != nil {
		return it.ProjectID.String()
	}
	if p.ProjectID != nil {
		return p.ProjectID.String()
	}
	return ""
}

// mergeStyle is how the item's project merges into the plan branch (13.10):
// merge (a merge commit, also when the project is unknown) or squash.
func (s *Service) mergeStyle(ctx context.Context, by identity.Actor, p plans.Plan, it Item) string {
	pid := it.ProjectID
	if pid == nil {
		pid = p.ProjectID
	}
	if pid == nil || s.Projects == nil {
		return "merge"
	}
	pr, err := s.Projects.Get(ctx, by, *pid)
	if err != nil || pr.MergeStyle != "squash" {
		return "merge"
	}
	return "squash"
}

// integrateOne takes the item's next step; it reports whether the item got
// integrated. The steps run as the human who said "Mehet" (13.7).
func (s *Service) integrateOne(ctx context.Context, it Item) (bool, error) {
	r, err := s.Store.GetRun(ctx, it.WorkspaceID, it.PlanID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	by, err := s.Actors.ActorByID(ctx, r.ApprovedBy)
	if err != nil {
		return false, err
	}
	if by.Halted || by.ArchivedAt != nil {
		return false, nil // a human integrates by hand
	}
	p, err := s.Plans.Get(ctx, by, it.PlanID)
	if err != nil {
		return false, err
	}
	if p.State != plans.StateInProgress || p.PlanBranch == "" || it.Branch == "" || it.CommitSHA == "" {
		return false, nil // paused, or nothing to integrate yet
	}
	url, base, blocked := s.repoFor(ctx, by, p, it)
	if blocked == blockedLookup {
		return false, nil
	}
	if blocked != "" {
		what := ""
		if blocked == blockedNoRepo {
			what = projectOf(p, it)
		}
		return false, s.integrationBlocked(ctx, by, p, r, it, blocked, what)
	}
	g, ok := s.Git.Repo(ctx, it.WorkspaceID, url)
	if !ok {
		return false, s.integrationBlocked(ctx, by, p, r, it, blockedNoWriter, url)
	}
	ref := Ref(p.Number, it.Number)
	if it.ReviewCommit != "" && !sameCommit(it.ReviewCommit, it.CommitSHA) {
		return false, s.integrationFailed(ctx, by, p, r, it, "the submitted commit is not the reviewed one", nil)
	}
	if it.PRNumber == 0 {
		return false, s.openItemPull(ctx, by, p, it, g, base)
	}
	pr, err := g.Pull(ctx, it.PRNumber)
	if err != nil {
		return false, err
	}
	switch {
	case pr.Merged:
		return s.integrateDone(ctx, by, p, r, it, "the pull request was merged on the provider", pr)
	case !pr.Open:
		it.PRNumber = 0 // a new pull request after the fix
		return false, s.integrationFailed(ctx, by, p, r, it,
			fmt.Sprintf("the pull request %s was closed without merging", pr.URL), map[string]any{"pr_url": pr.URL})
	case !sameCommit(it.CommitSHA, pr.HeadSHA):
		return false, s.integrationFailed(ctx, by, p, r, it,
			fmt.Sprintf("the branch %s moved past the reviewed commit %s: submit the new commit for review", it.Branch, short(it.CommitSHA)),
			map[string]any{"pr_url": pr.URL, "head": pr.HeadSHA})
	case pr.Checks == ChecksPending:
		return false, nil
	case pr.Checks == ChecksFailure:
		return false, s.integrationFailed(ctx, by, p, r, it,
			fmt.Sprintf("the checks of the pull request %s failed: %s", pr.URL, pr.ChecksURL),
			map[string]any{"pr_url": pr.URL, "checks_url": pr.ChecksURL})
	}
	if it.Kind == ItemDocs { // only documentation paths reach the plan branch (9.5)
		files, err := g.PullFiles(ctx, it.PRNumber)
		if err != nil {
			return false, err
		}
		_, patterns, err := s.docsRules(ctx, by, p, it)
		if err != nil {
			return false, err
		}
		if outside := OutsideDocs(patterns, files); len(outside) > 0 || len(patterns) == 0 {
			return false, s.integrationFailed(ctx, by, p, r, it, docsPathsError(outside, patterns).Error()+
				": take them out of the branch and submit again", map[string]any{"pr_url": pr.URL, "outside": outside})
		}
	}
	title := ref + " · " + it.Title
	msg := fmt.Sprintf("%s\n\nPlan: %s %s\nReviewed commit: %s", strings.TrimSpace(it.Summary), p.Ref(), p.Title, it.CommitSHA)
	err = g.Merge(ctx, it.PRNumber, s.mergeStyle(ctx, by, p, it), title, msg, pr.HeadSHA)
	switch {
	case errors.Is(err, ErrNotMergeable):
		return false, s.integrationFailed(ctx, by, p, r, it,
			fmt.Sprintf("the pull request %s conflicts with %s: rebase %s onto origin/%s, resolve, push and submit again",
				pr.URL, p.PlanBranch, it.Branch, p.PlanBranch),
			map[string]any{"pr_url": pr.URL, "conflict": true})
	case errors.Is(err, ErrHeadChanged):
		return false, nil // the next round sees the new head
	case err != nil:
		return false, err
	}
	return s.integrateDone(ctx, by, p, r, it, "merged into "+p.PlanBranch, pr)
}

// openItemPull opens the item's pull request to the plan branch (creating
// the plan branch from the default branch when it is not pushed yet).
func (s *Service) openItemPull(ctx context.Context, by identity.Actor, p plans.Plan, it Item, g GitRepo, base string) error {
	exists, err := g.BranchExists(ctx, p.PlanBranch)
	if err != nil {
		return err
	}
	if !exists {
		if err := g.CreateBranch(ctx, p.PlanBranch, base); err != nil {
			return err
		}
	}
	ref := Ref(p.Number, it.Number)
	pr, err := g.OpenPull(ctx, it.Branch, p.PlanBranch, ref+" · "+it.Title, s.pullBody(p, it))
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		cur, err := s.Store.GetItem(ctx, it.WorkspaceID, it.ID)
		if err != nil {
			return nil, err
		}
		if cur.State != StateIntegration || cur.PRNumber != 0 {
			return nil, nil // changed meanwhile
		}
		cur.PRNumber, cur.PRURL, cur.UpdatedAt = pr.Number, pr.URL, s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, &cur); err != nil {
			return nil, err
		}
		note := fmt.Sprintf("pull request to %s: %s", p.PlanBranch, pr.URL)
		if err := s.log(ctx, by, cur, KindIntegration, "", "", note, map[string]any{"pr_url": pr.URL, "pr_number": pr.Number}); err != nil {
			return nil, err
		}
		// No one is woken: the link shows the pull request's card.
		body := fmt.Sprintf("%s: integrating. Pull request to `%s`: %s", ref, p.PlanBranch, pr.URL)
		if _, err := s.Conversation.PostSystemMessage(ctx, it.WorkspaceID, p.ChannelID, s.thread(p, cur), by.ID, body, nil); err != nil {
			return nil, err
		}
		ev, err := s.itemEvent(by, EventUpdated, p, cur, "")
		return []eventlog.Event{ev}, err
	})
}

// pullBody is the description of an item's pull request: the worker's
// summary and the review's suggestions (9.1: they go into the PR).
func (s *Service) pullBody(p plans.Plan, it Item) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s · %s\n\nPlan: %s %s (`%s`)\nReviewed commit: %s\n\n", Ref(p.Number, it.Number), it.Title,
		p.Ref(), p.Title, p.FilePath, it.CommitSHA)
	if sum := strings.TrimSpace(it.Summary); sum != "" {
		sb.WriteString("## Summary\n\n" + sum + "\n\n")
	}
	var sugg []string
	for _, f := range it.Findings {
		if f.Severity != "blocking" {
			loc := f.File
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", f.File, f.Line)
			}
			sugg = append(sugg, strings.TrimSpace(fmt.Sprintf("- %s %s", loc, f.Reason)))
		}
	}
	if len(sugg) > 0 {
		sb.WriteString("## Review suggestions\n\n" + strings.Join(sugg, "\n") + "\n\n")
	}
	sb.WriteString("Opened by Colonyhall (docs/27 9.2); merged into the plan branch when the checks pass.\n")
	return sb.String()
}

// integrateDone records the merged item; after the plan's last item it
// opens the final pull request.
func (s *Service) integrateDone(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, note string, pr Pull) (bool, error) {
	var all bool
	err := s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		cur, err := s.Store.GetItem(ctx, it.WorkspaceID, it.ID)
		if err != nil {
			return nil, err
		}
		if cur.State != StateIntegration {
			return nil, nil
		}
		cur.PRURL = pr.URL
		var evs []eventlog.Event
		evs, all, err = s.integrated(ctx, by, p, r, &cur, note, map[string]any{"pr_url": pr.URL, "commit": pr.HeadSHA})
		return evs, err
	})
	if err != nil {
		return false, err
	}
	if all {
		s.finalPR(ctx, by, p, it)
	}
	return true, nil
}

// integrationFailed sends the item back to its worker (4.2 "Javítandó")
// with what to do, in the item's thread.
func (s *Service) integrationFailed(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, reason string, details map[string]any) error {
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		cur, err := s.Store.GetItem(ctx, it.WorkspaceID, it.ID)
		if err != nil {
			return nil, err
		}
		if cur.State != StateIntegration {
			return nil, nil
		}
		cur.PRNumber = it.PRNumber
		cur.State, cur.UpdatedAt = StateFix, s.Clock.Now()
		cur.Findings = []Finding{{Severity: "blocking", Reason: reason, Ref: "docs/27 9.2"}}
		cur.Rounds++
		evs, err := s.moved(ctx, by, p, cur, StateIntegration, reason, details)
		if err != nil {
			return nil, err
		}
		return evs, s.sendBack(ctx, by, p, r, cur)
	})
}

// finalTarget is one repository the plan changed: the main project's
// first (17/5).
type finalTarget struct {
	projectID ids.ID
	url, base string
	items     []Item
}

// finalTargets are the repositories of the plan's integrated items, the
// plan's own project first, then in the order the items were numbered.
func (s *Service) finalTargets(ctx context.Context, by identity.Actor, p plans.Plan, items []Item) []finalTarget {
	var out []finalTarget
	index := map[string]int{}
	ordered := slices.Clone(items)
	slices.SortStableFunc(ordered, func(a, b Item) int {
		main := func(it Item) int {
			if p.ProjectID != nil && (it.ProjectID == nil || *it.ProjectID == *p.ProjectID) {
				return 0
			}
			return 1
		}
		if c := main(a) - main(b); c != 0 {
			return c
		}
		return a.Number - b.Number
	})
	for _, it := range ordered {
		if it.State != StateIntegrated {
			continue
		}
		url, base, blocked := s.repoFor(ctx, by, p, it)
		if blocked != "" {
			continue
		}
		i, seen := index[url]
		if !seen {
			pid := p.ProjectID
			if it.ProjectID != nil {
				pid = it.ProjectID
			}
			t := finalTarget{url: url, base: base}
			if pid != nil {
				t.projectID = *pid
			}
			index[url], i = len(out), len(out)
			out = append(out, t)
		}
		out[i].items = append(out[i].items, it)
	}
	return out
}

// finalPR opens the final pull requests once every item is integrated: one
// per repository the plan changed (17/5), each from the plan branch to that
// repository's default branch, merged only by a human (9.2, D-27).
func (s *Service) finalPR(ctx context.Context, by identity.Actor, p plans.Plan, _ Item) {
	if s.Git == nil || p.PlanBranch == "" {
		return
	}
	r, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
	if err != nil || r.FinalPRNumber != 0 || len(r.FinalPRs) > 0 {
		return
	}
	items, err := s.Store.ListItems(ctx, p.WorkspaceID, p.ID)
	if err != nil {
		return
	}
	targets := s.finalTargets(ctx, by, p, items)
	var finals []FinalPR
	for _, t := range targets {
		f := FinalPR{ProjectID: t.projectID, RepoURL: t.url, Base: t.base}
		if pr, ok := s.openFinal(ctx, p, t, len(targets) > 1); ok {
			f.Number, f.URL = pr.Number, pr.URL
		}
		finals = append(finals, f) // number 0: not open yet, the loop tries again
	}
	if len(finals) == 0 {
		return
	}
	_ = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		r, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
		if err != nil || r.FinalPRNumber != 0 || len(r.FinalPRs) > 0 {
			return nil, err
		}
		r.FinalPRs, r.UpdatedAt = finals, s.Clock.Now()
		if main := openFinals(finals); len(main) > 0 {
			r.FinalPRNumber, r.FinalPRURL = main[0].Number, main[0].URL
		}
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "%s: every work item is in `%s`.", p.Ref(), p.PlanBranch)
		if len(finals) == 1 && finals[0].Number > 0 {
			fmt.Fprintf(&sb, " The final pull request to `%s` waits for a human merge: %s", finals[0].Base, finals[0].URL)
		} else {
			fmt.Fprintf(&sb, " The plan changes %d repositories; each final pull request waits for a human merge:", len(finals))
			for _, f := range finals {
				if f.Number > 0 {
					fmt.Fprintf(&sb, "\n- %s (to `%s`)", f.URL, f.Base)
				} else {
					fmt.Fprintf(&sb, "\n- %s: could not be opened yet; the server tries again (or open it by hand from `%s` to `%s`)", f.RepoURL, p.PlanBranch, f.Base)
				}
			}
		}
		if _, err := s.Conversation.PostSystemMessage(ctx, p.WorkspaceID, p.ChannelID, p.ThreadRootID, by.ID, sb.String(), nil); err != nil {
			return nil, err
		}
		var evs []eventlog.Event
		for _, f := range openFinals(finals) {
			ev, err := s.runEvent(by, EventFinalPR, p, r, f.URL)
			if err != nil {
				return nil, err
			}
			evs = append(evs, ev)
		}
		return evs, nil
	})
}

// openFinal opens (or finds the open) final pull request of one repository.
func (s *Service) openFinal(ctx context.Context, p plans.Plan, t finalTarget, several bool) (Pull, bool) {
	g, ok := s.Git.Repo(ctx, p.WorkspaceID, t.url)
	if !ok {
		return Pull{}, false
	}
	pr, err := g.OpenPull(ctx, p.PlanBranch, t.base, p.Ref()+" · "+p.Title, s.finalBody(p, t.items, several))
	return pr, err == nil
}

// openFinals are the final pull requests that are open (or merged), in order.
func openFinals(fs []FinalPR) []FinalPR {
	var out []FinalPR
	for _, f := range fs {
		if f.Number > 0 {
			out = append(out, f)
		}
	}
	return out
}

// RetryFinalPRs opens the final pull requests that could not be opened
// with the others (17/5): the provider failed, the next round tries again.
// It returns how many it opened; ctx must be in system mode, as IntegrateDue.
func (s *Service) RetryFinalPRs(ctx context.Context, logf func(msg string, args ...any)) (int, error) {
	runs, err := s.Store.FinalRetryRuns(ctx, AcceptedBatch)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range runs {
		opened, err := s.retryFinal(db.WithWorkspace(ctx, r.WorkspaceID), r)
		if err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			logf("work: reopening a final pull request failed", "plan_id", r.PlanID.String(), "err", err)
			continue
		}
		n += opened
	}
	return n, nil
}

func (s *Service) retryFinal(ctx context.Context, r Run) (int, error) {
	by, err := s.Actors.ActorByID(ctx, r.ApprovedBy)
	if err != nil {
		return 0, err
	}
	p, err := s.Plans.Get(ctx, by, r.PlanID)
	if err != nil {
		return 0, err
	}
	gone := p.State == plans.StateClosed || p.State == plans.StateCancelled
	items, err := s.Store.ListItems(ctx, p.WorkspaceID, p.ID)
	if err != nil {
		return 0, err
	}
	targets := s.finalTargets(ctx, by, p, items)
	opened := map[string]Pull{}
	for _, f := range r.FinalPRs {
		if f.Number > 0 || gone {
			continue
		}
		for _, t := range targets {
			if t.url == f.RepoURL {
				if pr, ok := s.openFinal(ctx, p, t, len(r.FinalPRs) > 1); ok {
					opened[f.RepoURL] = pr
				}
			}
		}
	}
	if len(opened) == 0 && !gone {
		return 0, nil
	}
	return len(opened), s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		cur, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		var kept []FinalPR
		var evs []eventlog.Event
		for _, f := range cur.FinalPRs {
			if pr, ok := opened[f.RepoURL]; ok && f.Number == 0 {
				f.Number, f.URL = pr.Number, pr.URL
				body := fmt.Sprintf("%s: the final pull request in %s is open now and waits for a human merge: %s", p.Ref(), f.RepoURL, pr.URL)
				if _, err := s.Conversation.PostSystemMessage(ctx, p.WorkspaceID, p.ChannelID, p.ThreadRootID, by.ID, body, nil); err != nil {
					return nil, err
				}
				ev, err := s.runEvent(by, EventFinalPR, p, cur, pr.URL)
				if err != nil {
					return nil, err
				}
				evs = append(evs, ev)
			}
			if f.Number == 0 && gone {
				continue // the plan is over: no longer tried
			}
			kept = append(kept, f)
		}
		cur.FinalPRs, cur.UpdatedAt = kept, s.Clock.Now()
		if main := openFinals(kept); cur.FinalPRNumber == 0 && len(main) > 0 {
			cur.FinalPRNumber, cur.FinalPRURL = main[0].Number, main[0].URL
		}
		return evs, s.Store.UpdateRun(ctx, &cur)
	})
}

// finalBody is the final pull request's description: the work items with
// their pull requests, review rounds and test steps.
func (s *Service) finalBody(p plans.Plan, items []Item, several bool) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s · %s\n\nPlan: `%s`\n\n## Work items\n\n", p.Ref(), p.Title, p.FilePath)
	for _, it := range items {
		if it.State == StateCancelled {
			continue
		}
		test := "tested"
		if it.SkipTest || it.TestKind == "" {
			test = "no test step"
		}
		fmt.Fprintf(&sb, "- %s %s: %s (review rounds: %d, %s)\n", Ref(p.Number, it.Number), it.Title, it.PRURL, it.Rounds+1, test)
	}
	if several {
		sb.WriteString("\nThe plan changes other repositories too; each has its own final pull request (docs/27 17/5).\n")
	}
	sb.WriteString("\nOpened by Colonyhall (docs/27 9.2). Only a human merges this pull request.\n")
	return sb.String()
}
