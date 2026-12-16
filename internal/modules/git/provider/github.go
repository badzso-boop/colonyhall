// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultGitHubAPIURL is the REST API of github.com.
const DefaultGitHubAPIURL = "https://api.github.com"

// githubAPIVersion pins the REST API version the adapter was written for.
const githubAPIVersion = "2022-11-28"

// GitHubWriter is the write side of GitHub (docs/27 9.2): the Focus
// integration with the server's own token (a fine-grained personal access
// token) opens pull requests to plan branches, waits for their checks and
// merges them, the same way the Gitea adapter does on the shared Gitea.
// Like that adapter it only acts where the work module sends it: the plan
// branch and the API panel's branches; the final pull request to the
// default branch is only opened, never merged.
type GitHubWriter struct {
	apiURL  *url.URL
	webHost string // github.com, or the GitHub Enterprise host of apiURL
	token   string
	client  *http.Client
}

var _ Writer = (*GitHubWriter)(nil)

// NewGitHubWriter is the GitHub write side with the server's token. apiURL
// is empty for github.com, or a GitHub Enterprise Server API address
// (https://ghe.example.com/api/v3), whose host is then the one RepoOf
// recognises.
func NewGitHubWriter(token, apiURL string) (*GitHubWriter, error) {
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("github write token is required")
	}
	raw := strings.TrimRight(strings.TrimSpace(apiURL), "/")
	if raw == "" {
		raw = DefaultGitHubAPIURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("invalid github API URL %q", raw)
	}
	host := strings.ToLower(u.Hostname())
	if host == "api.github.com" {
		host = "github.com"
	}
	return &GitHubWriter{apiURL: u, webHost: host, token: strings.TrimSpace(token),
		client: &http.Client{Timeout: 30 * time.Second}}, nil
}

// RepoOf returns owner and repo of a repository URL on this GitHub:
// https://github.com/owner/repo(.git), git@github.com:owner/repo(.git) and
// ssh://git@github.com/owner/repo(.git); the host is matched without case.
func (g *GitHubWriter) RepoOf(rawURL string) (owner, repo string, ok bool) {
	raw := strings.TrimSpace(rawURL)
	var host, path string
	if rest, found := strings.CutPrefix(raw, "git@"); found && !strings.Contains(raw, "://") {
		host, path, found = strings.Cut(rest, ":")
		if !found {
			return "", "", false
		}
	} else {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh") {
			return "", "", false
		}
		host, path = u.Hostname(), u.Path
	}
	host = strings.ToLower(host)
	if g.webHost == "github.com" && host == "www.github.com" {
		host = "github.com"
	}
	if host != g.webHost {
		return "", "", false
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func (g *GitHubWriter) api(owner, repo, rest string) string {
	return fmt.Sprintf("%s/repos/%s/%s%s", g.apiURL.String(), url.PathEscape(owner), url.PathEscape(repo), rest)
}

// refPath escapes each segment of a branch name; GitHub takes the slashes
// of a branch (plan/p1-quiz) as they are.
func refPath(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// call sends a JSON request; out (if not nil) receives a 2xx body. It
// returns the status code; a transport error or an unexpected status is an
// error wrapping ErrWriteFailed. The token is never part of an error.
func (g *GitHubWriter) call(ctx context.Context, method, endpoint string, in, out any, ok ...int) (int, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	req.Header.Set("User-Agent", "colonyhall")
	req.Header.Set("Authorization", "Bearer "+g.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: %s %s: %w", ErrWriteFailed, method, endpoint, err)
	}
	defer func() { _ = resp.Body.Close() }()
	for _, code := range ok {
		if resp.StatusCode == code {
			return code, nil
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%w: status %d from %s %s", ErrWriteFailed, resp.StatusCode, method, endpoint)
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("%w: decode %s: %w", ErrWriteFailed, endpoint, err)
		}
	}
	return resp.StatusCode, nil
}

// BranchExists implements Writer.
func (g *GitHubWriter) BranchExists(ctx context.Context, owner, repo, branch string) (bool, error) {
	code, err := g.call(ctx, http.MethodGet, g.api(owner, repo, "/branches/"+refPath(branch)), nil, nil, http.StatusNotFound)
	if err != nil {
		return false, err
	}
	return code != http.StatusNotFound, nil
}

// headOf returns the head commit of a branch.
func (g *GitHubWriter) headOf(ctx context.Context, owner, repo, branch string) (string, error) {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	code, err := g.call(ctx, http.MethodGet, g.api(owner, repo, "/git/ref/heads/"+refPath(branch)), nil, &ref, http.StatusNotFound)
	if err != nil {
		return "", err
	}
	if code == http.StatusNotFound || ref.Object.SHA == "" {
		return "", fmt.Errorf("%w: branch %s", ErrNotFound, branch)
	}
	return ref.Object.SHA, nil
}

// createRef makes branch at sha; it reports false when the branch is
// already there (GitHub answers 422).
func (g *GitHubWriter) createRef(ctx context.Context, owner, repo, branch, sha string) (bool, error) {
	in := map[string]string{"ref": "refs/heads/" + branch, "sha": sha}
	code, err := g.call(ctx, http.MethodPost, g.api(owner, repo, "/git/refs"), in, nil, http.StatusUnprocessableEntity)
	if err != nil {
		return false, err
	}
	if code == http.StatusUnprocessableEntity {
		exists, err := g.BranchExists(ctx, owner, repo, branch)
		if err != nil {
			return false, err
		}
		if !exists {
			return false, fmt.Errorf("%w: status 422 creating branch %s", ErrWriteFailed, branch)
		}
		return false, nil
	}
	return true, nil
}

// CreateBranch implements Writer.
func (g *GitHubWriter) CreateBranch(ctx context.Context, owner, repo, branch, from string) error {
	sha, err := g.headOf(ctx, owner, repo, from)
	if err != nil {
		return err
	}
	_, err = g.createRef(ctx, owner, repo, branch, sha) // created meanwhile is fine
	return err
}

type githubPull struct {
	Number    int     `json:"number"`
	HTMLURL   string  `json:"html_url"`
	State     string  `json:"state"`
	Merged    bool    `json:"merged"`
	MergedAt  *string `json:"merged_at"`
	Mergeable *bool   `json:"mergeable"`
	Head      struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// pull maps GitHub's pull request; mergeable is null while GitHub computes
// it, which counts as mergeable (the merge itself is the final word).
func (p githubPull) pull() Pull {
	return Pull{Number: p.Number, URL: p.HTMLURL, State: p.State, Merged: p.Merged || p.MergedAt != nil,
		Mergeable: p.Mergeable == nil || *p.Mergeable, Head: p.Head.Ref, Base: p.Base.Ref, HeadSHA: p.Head.SHA}
}

// openPull returns the open pull request from head to base, if there is one.
func (g *GitHubWriter) openPull(ctx context.Context, owner, repo, head, base string) (Pull, bool, error) {
	q := "/pulls?state=open&per_page=100&head=" + url.QueryEscape(owner+":"+head) + "&base=" + url.QueryEscape(base)
	var open []githubPull
	if _, err := g.call(ctx, http.MethodGet, g.api(owner, repo, q), nil, &open); err != nil {
		return Pull{}, false, err
	}
	for _, p := range open {
		if p.Head.Ref == head && p.Base.Ref == base {
			return p.pull(), true, nil
		}
	}
	return Pull{}, false, nil
}

// OpenPull implements Writer.
func (g *GitHubWriter) OpenPull(ctx context.Context, owner, repo, head, base, title, body string) (Pull, error) {
	if p, ok, err := g.openPull(ctx, owner, repo, head, base); err != nil || ok {
		return p, err
	}
	var created githubPull
	in := map[string]string{"head": head, "base": base, "title": title, "body": body}
	code, err := g.call(ctx, http.MethodPost, g.api(owner, repo, "/pulls"), in, &created, http.StatusUnprocessableEntity)
	if err != nil {
		return Pull{}, err
	}
	if code == http.StatusUnprocessableEntity { // opened meanwhile, or nothing to merge
		if p, ok, err := g.openPull(ctx, owner, repo, head, base); err != nil || ok {
			return p, err
		}
		return Pull{}, fmt.Errorf("%w: status 422 opening a pull request from %s to %s", ErrWriteFailed, head, base)
	}
	return created.pull(), nil
}

// GetPull implements Writer.
func (g *GitHubWriter) GetPull(ctx context.Context, owner, repo string, number int) (Pull, error) {
	var p githubPull
	if _, err := g.call(ctx, http.MethodGet, g.api(owner, repo, fmt.Sprintf("/pulls/%d", number)), nil, &p); err != nil {
		return Pull{}, err
	}
	return p.pull(), nil
}

// Checks implements Writer: GitHub's check runs (GitHub Actions and apps)
// and its commit statuses (external CI) together, with the Gitea adapter's
// meaning. Neither: ChecksNone. Any failed one: ChecksFailure with its
// link. Any still running: ChecksPending. Otherwise ChecksSuccess (neutral
// and skipped runs count as passed).
func (g *GitHubWriter) Checks(ctx context.Context, owner, repo, sha string) (Checks, error) {
	var runs struct {
		TotalCount int `json:"total_count"`
		CheckRuns  []struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
			DetailsURL string `json:"details_url"`
		} `json:"check_runs"`
	}
	code, err := g.call(ctx, http.MethodGet, g.api(owner, repo, "/commits/"+url.PathEscape(sha)+"/check-runs?per_page=100"), nil, &runs, http.StatusForbidden)
	if err != nil {
		return Checks{}, err
	}
	if code == http.StatusForbidden {
		// A fine-grained personal access token cannot get the Checks
		// permission (GitHub Apps only; live test 2026-12-16): read the
		// GitHub Actions runs of the commit instead (Actions: read). With
		// neither, fail loudly rather than merge as if there were no CI.
		var wr struct {
			WorkflowRuns []struct {
				Status     string `json:"status"`
				Conclusion string `json:"conclusion"`
				HTMLURL    string `json:"html_url"`
			} `json:"workflow_runs"`
		}
		code, err = g.call(ctx, http.MethodGet, g.api(owner, repo, "/actions/runs?per_page=100&head_sha="+url.QueryEscape(sha)), nil, &wr, http.StatusForbidden)
		if err != nil {
			return Checks{}, err
		}
		if code == http.StatusForbidden {
			return Checks{}, fmt.Errorf("%w: the token can read neither check runs nor Actions runs of %s/%s: grant it Actions: read", ErrWriteFailed, owner, repo)
		}
		for _, r := range wr.WorkflowRuns {
			runs.CheckRuns = append(runs.CheckRuns, struct {
				Status     string `json:"status"`
				Conclusion string `json:"conclusion"`
				HTMLURL    string `json:"html_url"`
				DetailsURL string `json:"details_url"`
			}{Status: r.Status, Conclusion: r.Conclusion, HTMLURL: r.HTMLURL})
		}
	}
	var st struct {
		TotalCount int `json:"total_count"`
		Statuses   []struct {
			State     string `json:"state"`
			TargetURL string `json:"target_url"`
		} `json:"statuses"`
	}
	if _, err := g.call(ctx, http.MethodGet, g.api(owner, repo, "/commits/"+url.PathEscape(sha)+"/status"), nil, &st); err != nil {
		return Checks{}, err
	}
	if len(runs.CheckRuns) == 0 && len(st.Statuses) == 0 {
		return Checks{State: ChecksNone}, nil
	}
	var failURL, pendingURL, anyURL string
	failed, pending := false, false
	for _, r := range runs.CheckRuns {
		link := r.HTMLURL
		if link == "" {
			link = r.DetailsURL
		}
		if anyURL == "" {
			anyURL = link
		}
		switch {
		case r.Status != "completed":
			if !pending {
				pending, pendingURL = true, link
			}
		case r.Conclusion == "success" || r.Conclusion == "neutral" || r.Conclusion == "skipped":
		default: // failure, cancelled, timed_out, action_required, stale
			if !failed {
				failed, failURL = true, link
			}
		}
	}
	for _, s := range st.Statuses {
		if anyURL == "" {
			anyURL = s.TargetURL
		}
		switch s.State {
		case "success":
		case "failure", "error":
			if !failed {
				failed, failURL = true, s.TargetURL
			}
		default: // pending
			if !pending {
				pending, pendingURL = true, s.TargetURL
			}
		}
	}
	switch {
	case failed:
		return Checks{State: ChecksFailure, URL: failURL}, nil
	case pending:
		return Checks{State: ChecksPending, URL: pendingURL}, nil
	}
	return Checks{State: ChecksSuccess, URL: anyURL}, nil
}

// Merge implements Writer: bound to the reviewed head (sha). GitHub answers
// 409 when the head moved and 405 when the pull request cannot be merged
// (a conflict, a closed pull request or an unmet branch rule).
func (g *GitHubWriter) Merge(ctx context.Context, owner, repo string, number int, o MergeOptions) error {
	method := o.Style
	if method != "squash" {
		method = "merge"
	}
	in := map[string]string{"merge_method": method, "commit_title": o.Title, "commit_message": o.Message}
	if o.HeadSHA != "" {
		in["sha"] = o.HeadSHA
	}
	code, err := g.call(ctx, http.MethodPut, g.api(owner, repo, fmt.Sprintf("/pulls/%d/merge", number)), in, nil,
		http.StatusMethodNotAllowed, http.StatusConflict)
	switch {
	case err != nil:
		return err
	case code == http.StatusMethodNotAllowed:
		return ErrNotMergeable
	case code == http.StatusConflict:
		return ErrHeadChanged
	}
	return nil
}

// PullFiles implements Writer (GitHub lists at most 3000 files).
func (g *GitHubWriter) PullFiles(ctx context.Context, owner, repo string, number int) ([]string, error) {
	var out []string
	for page := 1; page <= 30; page++ {
		var files []struct {
			Filename         string `json:"filename"`
			PreviousFilename string `json:"previous_filename"`
		}
		q := fmt.Sprintf("/pulls/%d/files?per_page=100&page=%d", number, page)
		if _, err := g.call(ctx, http.MethodGet, g.api(owner, repo, q), nil, &files); err != nil {
			return nil, err
		}
		for _, f := range files {
			out = append(out, f.Filename)
			if f.PreviousFilename != "" && f.PreviousFilename != f.Filename {
				out = append(out, f.PreviousFilename) // a rename touches both paths
			}
		}
		if len(files) < 100 {
			break
		}
	}
	return out, nil
}

type githubContent struct {
	Path     string `json:"path"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
	SHA      string `json:"sha"`
	Encoding string `json:"encoding"`
	Content  string `json:"content"`
}

// ListDir implements Writer.
func (g *GitHubWriter) ListDir(ctx context.Context, owner, repo, ref, dir string) ([]Entry, error) {
	var raw json.RawMessage
	code, err := g.call(ctx, http.MethodGet, g.api(owner, repo, contentsPath(dir)+"?ref="+url.QueryEscape(ref)), nil, &raw, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if code == http.StatusNotFound || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		return nil, ErrNotFound // missing, or a file
	}
	var list []githubContent
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("%w: decode %s: %w", ErrWriteFailed, dir, err)
	}
	out := make([]Entry, 0, len(list))
	for _, c := range list {
		if c.Type != "file" && c.Type != "dir" {
			continue // symlinks and submodules are not followed
		}
		out = append(out, Entry{Path: c.Path, Dir: c.Type == "dir", Size: c.Size})
	}
	return out, nil
}

// GetFile implements Writer (files up to 1 MB: GitHub's contents API gives
// no content for a larger one).
func (g *GitHubWriter) GetFile(ctx context.Context, owner, repo, ref, path string) (File, error) {
	var raw json.RawMessage
	code, err := g.call(ctx, http.MethodGet, g.api(owner, repo, contentsPath(path)+"?ref="+url.QueryEscape(ref)), nil, &raw, http.StatusNotFound)
	if err != nil {
		return File{}, err
	}
	if code == http.StatusNotFound || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return File{}, ErrNotFound // missing, or a directory
	}
	var c githubContent
	if err := json.Unmarshal(raw, &c); err != nil {
		return File{}, fmt.Errorf("%w: decode %s: %w", ErrWriteFailed, path, err)
	}
	if c.Type != "file" {
		return File{}, ErrNotFound
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(c.Content, "\n", ""))
	if err != nil || c.Encoding != "base64" {
		return File{}, fmt.Errorf("%w: %s is not base64 content", ErrWriteFailed, path)
	}
	return File{Path: c.Path, Content: data, SHA: c.SHA}, nil
}

// UpdateFile implements Writer. GitHub's contents API has no new_branch:
// a NewBranch is made from Branch first (one that is already there is
// refused with ErrHeadChanged, as on Gitea), then the commit goes on it.
func (g *GitHubWriter) UpdateFile(ctx context.Context, owner, repo string, u FileUpdate) (string, error) {
	branch := u.Branch
	if u.NewBranch != "" {
		sha, err := g.headOf(ctx, owner, repo, u.Branch)
		if err != nil {
			return "", err
		}
		created, err := g.createRef(ctx, owner, repo, u.NewBranch, sha)
		if err != nil {
			return "", err
		}
		if !created {
			return "", ErrHeadChanged
		}
		branch = u.NewBranch
	}
	in := map[string]string{"message": u.Message, "branch": branch}
	if u.SHA != "" {
		in["sha"] = u.SHA // without it GitHub creates the file, and refuses (422) when it is there
	}
	method := http.MethodPut
	ok := []int{http.StatusConflict, http.StatusUnprocessableEntity}
	if u.Delete {
		method = http.MethodDelete
		ok = append(ok, http.StatusNotFound) // already gone: it moved meanwhile
	} else {
		in["content"] = base64.StdEncoding.EncodeToString([]byte(u.Content))
	}
	var out struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	code, err := g.call(ctx, method, g.api(owner, repo, contentsPath(u.Path)), in, &out, ok...)
	if err != nil {
		return "", err
	}
	if code == http.StatusConflict || code == http.StatusUnprocessableEntity || code == http.StatusNotFound {
		return "", ErrHeadChanged // the file (or the branch) moved meanwhile
	}
	return out.Commit.SHA, nil
}
