// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package git

import (
	"context"

	"colonyhall/internal/modules/git/provider"
	"colonyhall/internal/platform/ids"
)

// RepoWriter is a provider's write side that knows its own repository URLs
// (the Gitea adapter with the server's write token, the GitHub adapter
// with its own).
type RepoWriter interface {
	provider.Writer
	// RepoOf returns owner and repo of a repository URL of this provider.
	RepoOf(rawURL string) (owner, repo string, ok bool)
}

// WriterFor returns the write side for a repository of the workspace (the
// Focus integration, docs/27 9.2): the server's shared Gitea with its write
// token, or another provider's writer (GitHub) whose RepoOf takes the URL.
// A workspace with its own Gitea gets none for the shared Gitea (its own
// token is read-only); a repository no writer knows gets none, and its
// items wait for a human's integration.
func (s *Service) WriterFor(ctx context.Context, workspaceID ids.ID, repoURL string) (w RepoWriter, owner, repo string, ok bool) {
	if s.Writer != nil {
		if owner, repo, ok = s.Writer.RepoOf(repoURL); ok {
			if own, err := s.Store.GetWorkspaceGitea(ctx, workspaceID); err == nil && own.Enabled {
				return nil, "", "", false
			}
			return s.Writer, owner, repo, true
		}
	}
	for _, other := range s.Writers {
		if other == nil {
			continue
		}
		if owner, repo, ok = other.RepoOf(repoURL); ok {
			return other, owner, repo, true
		}
	}
	return nil, "", "", false
}
