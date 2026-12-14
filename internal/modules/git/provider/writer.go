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

// Errors of the write side.
var (
	// ErrNotMergeable: the provider refused the merge (a conflict, or the
	// pull request is not open).
	ErrNotMergeable = errors.New("the pull request cannot be merged")
	// ErrHeadChanged: the branch moved past the commit the merge was bound to.
	ErrHeadChanged = errors.New("the pull request's head is not the expected commit")
	ErrWriteFailed = errors.New("git provider write failed")
)

// Check states of a commit (the combined status of its CI jobs).
const (
	ChecksNone    = "none"
	ChecksPending = "pending"
	ChecksSuccess = "success"
	ChecksFailure = "failure"
)

// Pull is a pull request as the integration needs it (docs/27 9.2).
type Pull struct {
	Number    int
	URL       string
	State     string // open | closed
	Merged    bool
	Mergeable bool
	Head      string
	Base      string
	HeadSHA   string
}

// Checks is the combined CI status of a commit.
type Checks struct {
	State string // ChecksNone | ChecksPending | ChecksSuccess | ChecksFailure
	URL   string // the first failing (or any) job's link
}

// MergeOptions bind a merge to the reviewed commit.
type MergeOptions struct {
	Style   string // merge | squash
	Title   string
	Message string
	HeadSHA string // the merge is refused when the head moved
}

// Writer is the write side of a git provider (docs/27 9.2): the server's
// own token opens pull requests to plan branches and merges them. It never
// pushes to or merges into a default branch; the final pull request is only
// opened.
type Writer interface {
	// BranchExists reports whether the branch is on the provider.
	BranchExists(ctx context.Context, owner, repo, branch string) (bool, error)
	// CreateBranch creates branch from the head of from.
	CreateBranch(ctx context.Context, owner, repo, branch, from string) error
	// OpenPull returns the open pull request from head to base, opening one
	// when there is none.
	OpenPull(ctx context.Context, owner, repo, head, base, title, body string) (Pull, error)
	GetPull(ctx context.Context, owner, repo string, number int) (Pull, error)
	Checks(ctx context.Context, owner, repo, sha string) (Checks, error)
	// PullFiles lists the paths a pull request changes.
	PullFiles(ctx context.Context, owner, repo string, number int) ([]string, error)
	Merge(ctx context.Context, owner, repo string, number int, o MergeOptions) error
	// ListDir lists one directory of a branch (docs/27 10.2, the API panel);
	// ErrNotFound when it is missing.
	ListDir(ctx context.Context, owner, repo, ref, dir string) ([]Entry, error)
	// GetFile reads one file of a branch; ErrNotFound when it is missing.
	GetFile(ctx context.Context, owner, repo, ref, path string) (File, error)
	// UpdateFile commits a new content of an existing file, a new file
	// (empty SHA) or a file's removal (Delete). The commit goes on Branch;
	// with NewBranch, on a new branch made from Branch. SHA is the file's
	// blob the change was made on: a moved file, or a new file that is
	// already there, is refused (ErrHeadChanged).
	UpdateFile(ctx context.Context, owner, repo string, u FileUpdate) (string, error)
}

// Entry is one item of a directory listing.
type Entry struct {
	Path string
	Dir  bool
	Size int64
}

// File is a file's content at a ref, and its blob SHA.
type File struct {
	Path    string
	Content []byte
	SHA     string
}

// FileUpdate is a commit of one file's new content.
type FileUpdate struct {
	Path, Content, SHA, Message, Branch, NewBranch string
	// Delete removes the file (SHA is its blob; Content is ignored).
	Delete bool
}

// ErrNotFound: the branch, directory or file is not there.
var ErrNotFound = errors.New("not found on the provider")

var _ Writer = (*GiteaProvider)(nil)

// NewGiteaWriter is a Gitea provider with the server's write token; a merge
// may take longer than a card's fetch.
func NewGiteaWriter(rawBaseURL, token string, publicURL ...string) (*GiteaProvider, error) {
	g, err := NewGitea(rawBaseURL, token, publicURL...)
	if err != nil {
		return nil, err
	}
	g.client = &http.Client{Timeout: 30 * time.Second}
	return g, nil
}

// RepoOf returns owner and repo of a repository URL of this Gitea.
func (g *GiteaProvider) RepoOf(rawURL string) (owner, repo string, ok bool) {
	ref, ok := g.ParseURL(strings.TrimSuffix(strings.TrimSpace(rawURL), ".git"))
	if !ok {
		return "", "", false
	}
	return ref.Owner, ref.Repo, true
}

func (g *GiteaProvider) api(owner, repo, rest string) string {
	return fmt.Sprintf("%s/api/v1/repos/%s/%s%s", g.baseURL.String(), url.PathEscape(owner), url.PathEscape(repo), rest)
}

// call sends a JSON request; out (if not nil) receives a 2xx body. It
// returns the status code; a transport error or an unexpected status is an
// error wrapping ErrWriteFailed. The token is never part of an error.
func (g *GiteaProvider) call(ctx context.Context, method, endpoint string, in, out any, ok ...int) (int, error) {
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
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if g.token != "" {
		req.Header.Set("Authorization", "token "+g.token)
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
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("%w: decode %s: %w", ErrWriteFailed, endpoint, err)
		}
	}
	return resp.StatusCode, nil
}

// BranchExists implements Writer.
func (g *GiteaProvider) BranchExists(ctx context.Context, owner, repo, branch string) (bool, error) {
	code, err := g.call(ctx, http.MethodGet, g.api(owner, repo, "/branches/"+url.PathEscape(branch)), nil, nil, http.StatusNotFound)
	if err != nil {
		return false, err
	}
	return code != http.StatusNotFound, nil
}

// CreateBranch implements Writer.
func (g *GiteaProvider) CreateBranch(ctx context.Context, owner, repo, branch, from string) error {
	in := map[string]string{"new_branch_name": branch, "old_branch_name": from}
	code, err := g.call(ctx, http.MethodPost, g.api(owner, repo, "/branches"), in, nil, http.StatusConflict)
	if err == nil && code == http.StatusConflict {
		return nil // created meanwhile
	}
	return err
}

type giteaPull struct {
	Number    int    `json:"number"`
	HTMLURL   string `json:"html_url"`
	State     string `json:"state"`
	Merged    bool   `json:"merged"`
	Mergeable bool   `json:"mergeable"`
	Head      struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

func (p giteaPull) pull() Pull {
	return Pull{Number: p.Number, URL: p.HTMLURL, State: p.State, Merged: p.Merged, Mergeable: p.Mergeable,
		Head: p.Head.Ref, Base: p.Base.Ref, HeadSHA: p.Head.SHA}
}

// OpenPull implements Writer.
func (g *GiteaProvider) OpenPull(ctx context.Context, owner, repo, head, base, title, body string) (Pull, error) {
	for page := 1; page <= 10; page++ {
		var open []giteaPull
		q := fmt.Sprintf("/pulls?state=open&limit=50&page=%d", page)
		if _, err := g.call(ctx, http.MethodGet, g.api(owner, repo, q), nil, &open); err != nil {
			return Pull{}, err
		}
		for _, p := range open {
			if p.Head.Ref == head && p.Base.Ref == base {
				return p.pull(), nil
			}
		}
		if len(open) < 50 {
			break
		}
	}
	var created giteaPull
	in := map[string]string{"head": head, "base": base, "title": title, "body": body}
	if _, err := g.call(ctx, http.MethodPost, g.api(owner, repo, "/pulls"), in, &created); err != nil {
		return Pull{}, err
	}
	return created.pull(), nil
}

// GetPull implements Writer.
func (g *GiteaProvider) GetPull(ctx context.Context, owner, repo string, number int) (Pull, error) {
	var p giteaPull
	if _, err := g.call(ctx, http.MethodGet, g.api(owner, repo, fmt.Sprintf("/pulls/%d", number)), nil, &p); err != nil {
		return Pull{}, err
	}
	return p.pull(), nil
}

// Checks implements Writer: Gitea's combined commit status (Gitea Actions
// and external CI report to it).
func (g *GiteaProvider) Checks(ctx context.Context, owner, repo, sha string) (Checks, error) {
	var st struct {
		State      string `json:"state"`
		TotalCount int    `json:"total_count"`
		Statuses   []struct {
			Status    string `json:"status"`
			TargetURL string `json:"target_url"`
		} `json:"statuses"`
	}
	if _, err := g.call(ctx, http.MethodGet, g.api(owner, repo, "/commits/"+url.PathEscape(sha)+"/status"), nil, &st); err != nil {
		return Checks{}, err
	}
	if st.TotalCount == 0 && len(st.Statuses) == 0 {
		return Checks{State: ChecksNone}, nil
	}
	out := Checks{}
	switch st.State {
	case "success", "warning":
		out.State = ChecksSuccess
	case "failure", "error":
		out.State = ChecksFailure
	default:
		out.State = ChecksPending
	}
	for _, s := range st.Statuses {
		failed := s.Status == "failure" || s.Status == "error"
		if out.URL == "" || (out.State == ChecksFailure && failed) {
			out.URL = s.TargetURL
		}
		if out.State == ChecksFailure && failed {
			break
		}
	}
	return out, nil
}

// Merge implements Writer.
func (g *GiteaProvider) Merge(ctx context.Context, owner, repo string, number int, o MergeOptions) error {
	style := o.Style
	if style != "squash" {
		style = "merge"
	}
	in := map[string]any{"Do": style, "MergeTitleField": o.Title, "MergeMessageField": o.Message, "head_commit_id": o.HeadSHA}
	code, err := g.call(ctx, http.MethodPost, g.api(owner, repo, fmt.Sprintf("/pulls/%d/merge", number)), in, nil,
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

// PullFiles implements Writer (at most 1000 files).
func (g *GiteaProvider) PullFiles(ctx context.Context, owner, repo string, number int) ([]string, error) {
	var out []string
	for page := 1; page <= 20; page++ {
		var files []struct {
			Filename         string `json:"filename"`
			PreviousFilename string `json:"previous_filename"`
		}
		q := fmt.Sprintf("/pulls/%d/files?limit=50&page=%d", number, page)
		if _, err := g.call(ctx, http.MethodGet, g.api(owner, repo, q), nil, &files); err != nil {
			return nil, err
		}
		for _, f := range files {
			out = append(out, f.Filename)
			if f.PreviousFilename != "" && f.PreviousFilename != f.Filename {
				out = append(out, f.PreviousFilename) // a rename touches both paths
			}
		}
		if len(files) < 50 {
			break
		}
	}
	return out, nil
}

// contentsPath escapes each segment of a repository path.
func contentsPath(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/contents/" + strings.Join(parts, "/")
}

type giteaContent struct {
	Path     string `json:"path"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
	SHA      string `json:"sha"`
	Encoding string `json:"encoding"`
	Content  string `json:"content"`
}

// ListDir implements Writer.
func (g *GiteaProvider) ListDir(ctx context.Context, owner, repo, ref, dir string) ([]Entry, error) {
	var list []giteaContent
	code, err := g.call(ctx, http.MethodGet, g.api(owner, repo, contentsPath(dir)+"?ref="+url.QueryEscape(ref)), nil, &list, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if code == http.StatusNotFound {
		return nil, ErrNotFound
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

// GetFile implements Writer.
func (g *GiteaProvider) GetFile(ctx context.Context, owner, repo, ref, path string) (File, error) {
	var c giteaContent
	code, err := g.call(ctx, http.MethodGet, g.api(owner, repo, contentsPath(path)+"?ref="+url.QueryEscape(ref)), nil, &c, http.StatusNotFound)
	if err != nil {
		return File{}, err
	}
	if code == http.StatusNotFound || c.Type != "file" {
		return File{}, ErrNotFound
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(c.Content, "\n", ""))
	if err != nil || c.Encoding != "base64" {
		return File{}, fmt.Errorf("%w: %s is not base64 content", ErrWriteFailed, path)
	}
	return File{Path: c.Path, Content: data, SHA: c.SHA}, nil
}

// UpdateFile implements Writer.
func (g *GiteaProvider) UpdateFile(ctx context.Context, owner, repo string, u FileUpdate) (string, error) {
	in := map[string]string{"content": base64.StdEncoding.EncodeToString([]byte(u.Content)), "sha": u.SHA, "message": u.Message,
		"branch": u.Branch}
	method := http.MethodPut // an existing file
	switch {
	case u.Delete:
		method = http.MethodDelete
		delete(in, "content")
	case u.SHA == "":
		method = http.MethodPost // a new file; Gitea answers 422 when it is there
		delete(in, "sha")
	}
	if u.NewBranch != "" {
		in["new_branch"] = u.NewBranch
	}
	var out struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	code, err := g.call(ctx, method, g.api(owner, repo, contentsPath(u.Path)), in, &out, http.StatusConflict, http.StatusUnprocessableEntity)
	if err != nil {
		return "", err
	}
	if code == http.StatusConflict || code == http.StatusUnprocessableEntity {
		return "", ErrHeadChanged // the file (or the new branch) moved meanwhile
	}
	return out.Commit.SHA, nil
}
