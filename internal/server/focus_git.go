// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"
	"errors"

	"colonyhall/internal/modules/git"
	"colonyhall/internal/modules/git/provider"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
)

// focusGit gives the work module's integration (docs/27 9.2) the git
// module's write side.
type focusGit struct{ git *git.Service }

func (f focusGit) Repo(ctx context.Context, workspaceID ids.ID, repoURL string) (work.GitRepo, bool) {
	w, owner, repo, ok := f.git.WriterFor(ctx, workspaceID, repoURL)
	if !ok {
		return nil, false
	}
	return focusRepo{w: w, owner: owner, repo: repo}, true
}

type focusRepo struct {
	w           provider.Writer
	owner, repo string
}

func (r focusRepo) BranchExists(ctx context.Context, branch string) (bool, error) {
	return r.w.BranchExists(ctx, r.owner, r.repo, branch)
}

func (r focusRepo) CreateBranch(ctx context.Context, branch, from string) error {
	return r.w.CreateBranch(ctx, r.owner, r.repo, branch, from)
}

func (r focusRepo) OpenPull(ctx context.Context, head, base, title, body string) (work.Pull, error) {
	p, err := r.w.OpenPull(ctx, r.owner, r.repo, head, base, title, body)
	if err != nil {
		return work.Pull{}, err
	}
	return work.Pull{Number: p.Number, URL: p.URL, Open: p.State == "open", Merged: p.Merged, HeadSHA: p.HeadSHA}, nil
}

func (r focusRepo) Pull(ctx context.Context, number int) (work.Pull, error) {
	p, err := r.w.GetPull(ctx, r.owner, r.repo, number)
	if err != nil {
		return work.Pull{}, err
	}
	out := work.Pull{Number: p.Number, URL: p.URL, Open: p.State == "open", Merged: p.Merged, HeadSHA: p.HeadSHA}
	if out.Open && p.HeadSHA != "" {
		c, err := r.w.Checks(ctx, r.owner, r.repo, p.HeadSHA)
		if err != nil {
			return work.Pull{}, err
		}
		out.Checks, out.ChecksURL = c.State, c.URL
	}
	return out, nil
}

func (r focusRepo) Merge(ctx context.Context, number int, style, title, message, headSHA string) error {
	err := r.w.Merge(ctx, r.owner, r.repo, number, provider.MergeOptions{Style: style, Title: title, Message: message, HeadSHA: headSHA})
	switch {
	case errors.Is(err, provider.ErrNotMergeable):
		return work.ErrNotMergeable
	case errors.Is(err, provider.ErrHeadChanged):
		return work.ErrHeadChanged
	}
	return err
}

func (r focusRepo) PullFiles(ctx context.Context, number int) ([]string, error) {
	return r.w.PullFiles(ctx, r.owner, r.repo, number)
}

func (r focusRepo) ListDir(ctx context.Context, ref, dir string) ([]work.GitEntry, error) {
	list, err := r.w.ListDir(ctx, r.owner, r.repo, ref, dir)
	if errors.Is(err, provider.ErrNotFound) {
		return nil, work.ErrGitNotFound
	}
	if err != nil {
		return nil, err
	}
	out := make([]work.GitEntry, len(list))
	for i, e := range list {
		out[i] = work.GitEntry{Path: e.Path, Dir: e.Dir, Size: e.Size}
	}
	return out, nil
}

func (r focusRepo) ReadFile(ctx context.Context, ref, path string) (work.GitFile, error) {
	f, err := r.w.GetFile(ctx, r.owner, r.repo, ref, path)
	if errors.Is(err, provider.ErrNotFound) {
		return work.GitFile{}, work.ErrGitNotFound
	}
	if err != nil {
		return work.GitFile{}, err
	}
	return work.GitFile{Content: string(f.Content), SHA: f.SHA}, nil
}

func (r focusRepo) UpdateFile(ctx context.Context, branch, newBranch, path, content, sha, message string) (string, error) {
	commit, err := r.w.UpdateFile(ctx, r.owner, r.repo, provider.FileUpdate{Path: path, Content: content, SHA: sha, Message: message,
		Branch: branch, NewBranch: newBranch})
	if errors.Is(err, provider.ErrHeadChanged) {
		return "", work.ErrHeadChanged
	}
	return commit, err
}

func (r focusRepo) DeleteFile(ctx context.Context, branch, newBranch, path, sha, message string) (string, error) {
	commit, err := r.w.UpdateFile(ctx, r.owner, r.repo, provider.FileUpdate{Path: path, SHA: sha, Message: message,
		Branch: branch, NewBranch: newBranch, Delete: true})
	if errors.Is(err, provider.ErrHeadChanged) {
		return "", work.ErrHeadChanged
	}
	return commit, err
}
