// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package git

import (
	"context"

	"colonyhall/internal/modules/git/provider"
	"colonyhall/internal/platform/ids"
)

// RepoWriter is a provider's write side that knows its own repository URLs
// (the Gitea adapter with the server's write token).
type RepoWriter interface {
	provider.Writer
	// RepoOf returns owner and repo of a repository URL of this provider.
	RepoOf(rawURL string) (owner, repo string, ok bool)
}

// WriterFor returns the write side for a repository of the workspace (the
// Focus integration, docs/27 9.2): the server's shared Gitea with its write
// token. A workspace with its own Gitea has none yet (its token is
// read-only), nor does a repository on another provider.
func (s *Service) WriterFor(ctx context.Context, workspaceID ids.ID, repoURL string) (w RepoWriter, owner, repo string, ok bool) {
	if s.Writer == nil {
		return nil, "", "", false
	}
	if own, err := s.Store.GetWorkspaceGitea(ctx, workspaceID); err == nil && own.Enabled {
		return nil, "", "", false
	}
	owner, repo, ok = s.Writer.RepoOf(repoURL)
	if !ok {
		return nil, "", "", false
	}
	return s.Writer, owner, repo, true
}
