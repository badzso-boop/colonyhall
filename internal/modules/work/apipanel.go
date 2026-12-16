// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"colonyhall/internal/brufile"
	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/scenario"
)

// The Focus API and CLI panel (docs/27 10.2, part 12c): the project's
// Bruno collection (`bruno/`) and CLI scenarios (`tests/cli/`) read from
// the plan's branch through the server's git token. A human's edit of a
// request is committed on the server's own branch from the plan branch,
// with a pull request to the plan branch that the integration loop merges
// once its checks pass (Norbi's decision, 2026-12-12; 17/8). One such
// pull request is open per plan; later edits go on top of it.

// Where the panel looks, and its limits.
const (
	CollectionRoot   = "bruno"
	ScenarioRoot     = "tests/cli"
	APIBranchPrefix  = "colony-api/"
	MaxAPIFiles      = 300
	MaxAPIDepth      = 4
	MaxAPIFileBytes  = 256 << 10
	maxAPIPath       = 300
	APIPullBatch     = 50
	EventAPIEdited   = "work.api_edited"
	EventAPIMerged   = "work.api_merged"
	apiEnvironments  = CollectionRoot + "/environments"
	apiPullTitleTail = " · API collection edits"
)

// Errors of the panel.
var (
	// ErrNoRepo: the plan's project has no repository the server can read
	// with its token.
	ErrNoRepo = errors.New("the plan's repository is not reachable with the server's git token")
	// ErrAPIPath: not a file of the collection (or of the scenarios).
	ErrAPIPath = errors.New("not a request of the plan's Bruno collection or a CLI scenario")
)

// APIEnv is a collection environment: its plain variables and the names of
// its secret ones (never in the repository, 10.2).
type APIEnv struct {
	Name    string
	Vars    []brufile.Pair
	Secrets []string
}

// APICollection is what the panel lists: the requests and scenarios of the
// branch it read, and the open edit's pull request.
type APICollection struct {
	Ref          string
	Requests     []string
	Environments []APIEnv
	Scenarios    []string
	PullURL      string
	Truncated    bool
}

// APIRequest is one request file: parsed, and its text and blob for an edit.
type APIRequest struct {
	Path    string
	Ref     string
	SHA     string
	Raw     string
	Request brufile.Request
}

// APIScenario is one CLI scenario file.
type APIScenario struct {
	Path     string
	Ref      string
	Scenario scenario.Scenario
}

// APISaved is a committed edit.
type APISaved struct {
	Commit  string
	Branch  string
	PullURL string
}

// planRepo is the repository of the plan: its project's, else the first
// item's project.
func (s *Service) planRepo(ctx context.Context, by identity.Actor, p plans.Plan) (GitRepo, string, bool) {
	if s.Git == nil {
		return nil, "", false
	}
	var first Item
	if p.ProjectID == nil {
		items, err := s.Store.ListItems(ctx, p.WorkspaceID, p.ID)
		if err != nil {
			return nil, "", false
		}
		for _, it := range items {
			if it.ProjectID != nil {
				first = it
				break
			}
		}
	}
	url, base, blocked := s.repoFor(ctx, by, p, first)
	if blocked != "" {
		return nil, "", false
	}
	g, ok := s.Git.Repo(ctx, p.WorkspaceID, url)
	return g, base, ok
}

// apiRef is the branch the panel reads: the open edit's (so a human sees
// their own change before it is merged), else the plan branch, else the
// default branch (before the plan branch is pushed).
func (s *Service) apiRef(ctx context.Context, g GitRepo, p plans.Plan, r *Run, base string) (string, error) {
	if r != nil && r.APIPRNumber > 0 && r.APIBranch != "" {
		return r.APIBranch, nil
	}
	if p.PlanBranch != "" {
		ok, err := g.BranchExists(ctx, p.PlanBranch)
		if err != nil {
			return "", err
		}
		if ok {
			return p.PlanBranch, nil
		}
	}
	return base, nil
}

func (s *Service) apiTarget(ctx context.Context, by identity.Actor, planID ids.ID) (plans.Plan, *Run, GitRepo, string, error) {
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return plans.Plan{}, nil, nil, "", err
	}
	var run *Run
	if r, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID); err == nil {
		run = &r
	} else if !errors.Is(err, db.ErrNotFound) {
		return plans.Plan{}, nil, nil, "", err
	}
	g, base, ok := s.planRepo(ctx, by, p)
	if !ok {
		return plans.Plan{}, nil, nil, "", ErrNoRepo
	}
	ref, err := s.apiRef(ctx, g, p, run, base)
	return p, run, g, ref, err
}

// APICollection lists the plan's Bruno collection and CLI scenarios.
// Everyone in the workspace reads the plans.
func (s *Service) APICollection(ctx context.Context, by identity.Actor, planID ids.ID) (APICollection, error) {
	_, run, g, ref, err := s.apiTarget(ctx, by, planID)
	if err != nil {
		return APICollection{}, err
	}
	out := APICollection{Ref: ref, Requests: []string{}, Environments: []APIEnv{}, Scenarios: []string{}}
	if run != nil && run.APIPRNumber > 0 {
		out.PullURL = run.APIPRURL
	}
	// The collection, breadth first and bounded.
	dirs := []string{CollectionRoot}
	for depth := 0; len(dirs) > 0 && depth < MaxAPIDepth; depth++ {
		var next []string
		for _, dir := range dirs {
			entries, err := g.ListDir(ctx, ref, dir)
			if errors.Is(err, ErrGitNotFound) {
				continue
			}
			if err != nil {
				return APICollection{}, err
			}
			for _, e := range entries {
				switch {
				case e.Dir && e.Path == apiEnvironments:
					envs, err := s.apiEnvironments(ctx, g, ref)
					if err != nil {
						return APICollection{}, err
					}
					out.Environments = envs
				case e.Dir && path.Base(e.Path) != "node_modules":
					next = append(next, e.Path)
				case isRequestFile(e.Path):
					if len(out.Requests) >= MaxAPIFiles {
						out.Truncated = true
						continue
					}
					out.Requests = append(out.Requests, e.Path)
				}
			}
		}
		dirs = next
	}
	if entries, err := g.ListDir(ctx, ref, ScenarioRoot); err == nil {
		for _, e := range entries {
			if !e.Dir && isScenarioFile(e.Path) && len(out.Scenarios) < MaxAPIFiles {
				out.Scenarios = append(out.Scenarios, e.Path)
			}
		}
	} else if !errors.Is(err, ErrGitNotFound) {
		return APICollection{}, err
	}
	slices.Sort(out.Requests)
	slices.Sort(out.Scenarios)
	return out, nil
}

func (s *Service) apiEnvironments(ctx context.Context, g GitRepo, ref string) ([]APIEnv, error) {
	entries, err := g.ListDir(ctx, ref, apiEnvironments)
	if err != nil {
		return nil, err
	}
	out := []APIEnv{}
	for _, e := range entries {
		if e.Dir || !strings.HasSuffix(e.Path, ".bru") || e.Size > MaxAPIFileBytes || len(out) >= 20 {
			continue
		}
		f, err := g.ReadFile(ctx, ref, e.Path)
		if err != nil {
			return nil, err
		}
		env, err := brufile.ParseEnv(f.Content)
		if err != nil {
			continue // a file the panel cannot read is skipped, not an error of the list
		}
		out = append(out, APIEnv{Name: strings.TrimSuffix(path.Base(e.Path), ".bru"), Vars: env.Vars, Secrets: env.Secrets})
	}
	return out, nil
}

func cleanAPIPath(p string) bool {
	return len(p) <= maxAPIPath && path.Clean(p) == p && !strings.Contains(p, "..") && !strings.HasPrefix(p, "/")
}

func isRequestFile(p string) bool {
	base := path.Base(p)
	return cleanAPIPath(p) && strings.HasPrefix(p, CollectionRoot+"/") && !strings.HasPrefix(p, apiEnvironments+"/") &&
		strings.HasSuffix(base, ".bru") && base != "collection.bru" && base != "folder.bru"
}

func isScenarioFile(p string) bool {
	return cleanAPIPath(p) && path.Dir(p) == ScenarioRoot && (strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml"))
}

// APIRequest reads one request of the collection.
func (s *Service) APIRequest(ctx context.Context, by identity.Actor, planID ids.ID, file string) (APIRequest, error) {
	if !isRequestFile(file) {
		return APIRequest{}, ErrAPIPath
	}
	_, _, g, ref, err := s.apiTarget(ctx, by, planID)
	if err != nil {
		return APIRequest{}, err
	}
	f, err := g.ReadFile(ctx, ref, file)
	if errors.Is(err, ErrGitNotFound) {
		return APIRequest{}, db.ErrNotFound
	}
	if err != nil {
		return APIRequest{}, err
	}
	if len(f.Content) > MaxAPIFileBytes {
		return APIRequest{}, ErrAPIPath
	}
	req, err := brufile.Parse(f.Content)
	if err != nil {
		return APIRequest{}, ErrAPIPath
	}
	return APIRequest{Path: file, Ref: ref, SHA: f.SHA, Raw: f.Content, Request: req}, nil
}

// APIScenario reads one CLI scenario.
func (s *Service) APIScenario(ctx context.Context, by identity.Actor, planID ids.ID, file string) (APIScenario, error) {
	if !isScenarioFile(file) {
		return APIScenario{}, ErrAPIPath
	}
	_, _, g, ref, err := s.apiTarget(ctx, by, planID)
	if err != nil {
		return APIScenario{}, err
	}
	f, err := g.ReadFile(ctx, ref, file)
	if errors.Is(err, ErrGitNotFound) {
		return APIScenario{}, db.ErrNotFound
	}
	if err != nil {
		return APIScenario{}, err
	}
	sc, err := scenario.Parse([]byte(f.Content))
	if err != nil || len(f.Content) > MaxAPIFileBytes {
		return APIScenario{}, ErrAPIPath
	}
	return APIScenario{Path: file, Ref: ref, Scenario: sc}, nil
}

// SaveAPIRequest commits a human's edit of a request: on the open edit's
// branch, or on a new one from the plan branch with a pull request to it.
// sha is the blob the edit was made on (ErrHeadChanged when it moved).
func (s *Service) SaveAPIRequest(ctx context.Context, by identity.Actor, planID ids.ID, file, sha string, e brufile.Edit) (APISaved, error) {
	if !isRequestFile(file) || !e.Valid() {
		return APISaved{}, ErrInvalid
	}
	return s.commitAPIChange(ctx, by, planID, file, "edited", func(g GitRepo, branch, newBranch, msg string) (string, error) {
		f, err := g.ReadFile(ctx, branch, file)
		if errors.Is(err, ErrGitNotFound) {
			return "", db.ErrNotFound
		}
		if err != nil {
			return "", err
		}
		if f.SHA != sha {
			return "", ErrHeadChanged
		}
		content, err := brufile.Apply(f.Content, e)
		if err != nil {
			return "", ErrInvalid
		}
		return g.UpdateFile(ctx, branch, newBranch, file, content, sha, msg)
	})
}

// CreateAPIRequest adds a new request to the collection, the same way as
// an edit: name is its Bruno name, and it comes last in its folder.
// ErrHeadChanged when the file is already there.
func (s *Service) CreateAPIRequest(ctx context.Context, by identity.Actor, planID ids.ID, file, name string, e brufile.Edit) (APISaved, error) {
	// Deeper than the panel lists, the new request would not show.
	if !isRequestFile(file) || strings.Count(file, "/") > MaxAPIDepth || !e.Valid() {
		return APISaved{}, ErrInvalid
	}
	if _, err := brufile.New(name, 1, e); err != nil {
		return APISaved{}, ErrInvalid
	}
	return s.commitAPIChange(ctx, by, planID, file, "added", func(g GitRepo, branch, newBranch, msg string) (string, error) {
		_, err := g.ReadFile(ctx, branch, file)
		if err == nil {
			return "", ErrHeadChanged
		}
		if !errors.Is(err, ErrGitNotFound) {
			return "", err
		}
		seq := 1
		entries, err := g.ListDir(ctx, branch, path.Dir(file))
		if err != nil && !errors.Is(err, ErrGitNotFound) {
			return "", err
		}
		for _, en := range entries {
			if !en.Dir && isRequestFile(en.Path) {
				seq++
			}
		}
		content, err := brufile.New(name, seq, e)
		if err != nil {
			return "", ErrInvalid
		}
		return g.UpdateFile(ctx, branch, newBranch, file, content, "", msg)
	})
}

// DeleteAPIRequest removes a request from the collection, the same way as
// an edit; sha is the blob the human saw (ErrHeadChanged when it moved).
func (s *Service) DeleteAPIRequest(ctx context.Context, by identity.Actor, planID ids.ID, file, sha string) (APISaved, error) {
	if !isRequestFile(file) || sha == "" {
		return APISaved{}, ErrInvalid
	}
	return s.commitAPIChange(ctx, by, planID, file, "removed", func(g GitRepo, branch, newBranch, msg string) (string, error) {
		f, err := g.ReadFile(ctx, branch, file)
		if errors.Is(err, ErrGitNotFound) {
			return "", db.ErrNotFound
		}
		if err != nil {
			return "", err
		}
		if f.SHA != sha {
			return "", ErrHeadChanged
		}
		return g.DeleteFile(ctx, branch, newBranch, file, sha, msg)
	})
}

// commitAPIChange is the common path of a human's change of the
// collection (verb: edited, added, removed): write commits it on the open
// edit's branch, or on newBranch from the plan branch, and the first change
// opens the pull request to the plan branch.
func (s *Service) commitAPIChange(ctx context.Context, by identity.Actor, planID ids.ID, file, verb string,
	write func(g GitRepo, branch, newBranch, msg string) (string, error)) (APISaved, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return APISaved{}, err
	}
	p, run, g, _, err := s.apiTarget(ctx, by, planID)
	if err != nil {
		return APISaved{}, err
	}
	if run == nil || p.PlanBranch == "" || p.State == plans.StateClosed || p.State == plans.StateCancelled || p.State == plans.StateDraft {
		return APISaved{}, ErrPlanState
	}
	branch, newBranch := p.PlanBranch, ""
	if run.APIPRNumber > 0 && run.APIBranch != "" {
		branch = run.APIBranch
	} else {
		newBranch = fmt.Sprintf("%sp%d-%s-%d", APIBranchPrefix, p.Number, p.Slug, s.Clock.Now().Unix())
	}
	action := map[string]string{"edited": "edit", "added": "add", "removed": "remove"}[verb]
	msg := fmt.Sprintf("%s: %s %s in the API panel\n\nBy @%s in the Colonyhall Focus API panel.", p.Ref(), action, file, by.Handle)
	commit, err := write(g, branch, newBranch, msg)
	if err != nil {
		return APISaved{}, err
	}
	note := verb + " " + file
	out := APISaved{Commit: commit, Branch: branch, PullURL: run.APIPRURL}
	if newBranch == "" {
		return out, s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
			ev, err := s.runEvent(by, EventAPIEdited, p, *run, note)
			return []eventlog.Event{ev}, err
		})
	}
	body := fmt.Sprintf("Edits of the Bruno collection made in the Colonyhall Focus API panel for %s.\n"+
		"The server merges this pull request into `%s` once its checks pass.", p.Ref(), p.PlanBranch)
	pr, err := g.OpenPull(ctx, newBranch, p.PlanBranch, p.Ref()+apiPullTitleTail, body)
	if err != nil {
		return APISaved{}, err
	}
	out.Branch, out.PullURL = newBranch, pr.URL
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		r, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		if r.APIPRNumber > 0 && r.APIPRNumber != pr.Number {
			// Another first change opened its pull request meanwhile: the
			// server follows that one; this one is merged by hand.
			note := fmt.Sprintf("@%s %s `%s` in the API panel at the same time as another change; its pull request is not merged by the server, merge it by hand: %s",
				by.Handle, verb, file, pr.URL)
			return nil, s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, note)
		}
		r.APIBranch, r.APIPRNumber, r.APIPRURL, r.APIPRReported, r.UpdatedAt = newBranch, pr.Number, pr.URL, "", s.Clock.Now()
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		msg := fmt.Sprintf("@%s %s `%s` in the API panel; the pull request is merged into `%s` once its checks pass: %s",
			by.Handle, verb, file, p.PlanBranch, pr.URL)
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, msg); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventAPIEdited, p, r, note)
		return []eventlog.Event{ev}, err
	})
	return out, err
}

// MergeAPIPulls takes the next step of every open API-panel pull request:
// merged once its checks pass and it changes only the collection; a failure
// is reported in the plan's thread once per head. It returns how many were
// merged; ctx must be in system mode, as IntegrateDue.
func (s *Service) MergeAPIPulls(ctx context.Context, logf func(msg string, args ...any)) (int, error) {
	runs, err := s.Store.APIPullRuns(ctx, APIPullBatch)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range runs {
		merged, err := s.mergeAPIPull(db.WithWorkspace(ctx, r.WorkspaceID), r)
		if err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			logf("work: an API-panel pull request step failed", "plan_id", r.PlanID.String(), "err", err)
			continue
		}
		if merged {
			n++
		}
	}
	return n, nil
}

func (s *Service) mergeAPIPull(ctx context.Context, r Run) (bool, error) {
	by, err := s.Actors.ActorByID(ctx, r.ApprovedBy)
	if err != nil {
		return false, err
	}
	p, err := s.Plans.Get(ctx, by, r.PlanID)
	if err != nil {
		return false, err
	}
	// done forgets the pull request: merged, closed, or the plan is over.
	done := func(note string) (bool, error) {
		return note != "" && strings.HasPrefix(note, "merged"), s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
			cur, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
			if err != nil || cur.APIPRNumber != r.APIPRNumber {
				return nil, err
			}
			cur.APIBranch, cur.APIPRNumber, cur.APIPRURL, cur.APIPRReported, cur.UpdatedAt = "", 0, "", "", s.Clock.Now()
			if err := s.Store.UpdateRun(ctx, &cur); err != nil {
				return nil, err
			}
			if !strings.HasPrefix(note, "merged") {
				return nil, nil
			}
			body := fmt.Sprintf("%s: the API panel's edits are %s: %s", p.Ref(), note, r.APIPRURL)
			if err := s.post(ctx, cur, p, p.ThreadRootID, by.ID, ids.Nil, body); err != nil {
				return nil, err
			}
			ev, err := s.runEvent(by, EventAPIMerged, p, cur, r.APIPRURL)
			return []eventlog.Event{ev}, err
		})
	}
	if p.State == plans.StateClosed || p.State == plans.StateCancelled {
		return done("")
	}
	g, _, ok := s.planRepo(ctx, by, p)
	if !ok {
		return false, nil
	}
	pr, err := g.Pull(ctx, r.APIPRNumber)
	if err != nil {
		return false, err
	}
	switch {
	case pr.Merged:
		return done("merged into `" + p.PlanBranch + "`")
	case !pr.Open:
		return done("")
	case pr.Checks == ChecksPending:
		return false, nil
	case pr.Checks == ChecksFailure:
		return false, s.reportAPIPull(ctx, by, p, r, pr.HeadSHA, "its checks failed: "+pr.ChecksURL)
	}
	files, err := g.PullFiles(ctx, r.APIPRNumber)
	if err != nil {
		return false, err
	}
	for _, f := range files {
		if !strings.HasPrefix(f, CollectionRoot+"/") {
			return false, s.reportAPIPull(ctx, by, p, r, pr.HeadSHA, fmt.Sprintf("it changes `%s`, outside `%s/`: merge it by hand", f, CollectionRoot))
		}
	}
	msg := fmt.Sprintf("%s: API collection edits from the Focus API panel", p.Ref())
	err = g.Merge(ctx, r.APIPRNumber, s.mergeStyle(ctx, by, p, Item{}), p.Ref()+apiPullTitleTail, msg, pr.HeadSHA)
	switch {
	case errors.Is(err, ErrHeadChanged):
		return false, nil // the next round sees the new head
	case errors.Is(err, ErrNotMergeable):
		return false, s.reportAPIPull(ctx, by, p, r, pr.HeadSHA, "it conflicts with `"+p.PlanBranch+"`: resolve it by hand")
	case err != nil:
		return false, err
	}
	return done("merged into `" + p.PlanBranch + "`")
}

// reportAPIPull tells the plan's thread why the pull request waits, once
// per head.
func (s *Service) reportAPIPull(ctx context.Context, by identity.Actor, p plans.Plan, r Run, head, why string) error {
	if r.APIPRReported == head {
		return nil
	}
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		cur, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
		if err != nil || cur.APIPRNumber != r.APIPRNumber || cur.APIPRReported == head {
			return nil, err
		}
		cur.APIPRReported, cur.UpdatedAt = head, s.Clock.Now()
		if err := s.Store.UpdateRun(ctx, &cur); err != nil {
			return nil, err
		}
		body := fmt.Sprintf("%s: the API panel's pull request is not merged, %s (%s)", p.Ref(), why, r.APIPRURL)
		return nil, s.post(ctx, cur, p, p.ThreadRootID, by.ID, ids.Nil, body)
	})
}
