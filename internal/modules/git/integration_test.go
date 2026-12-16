// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package git

import (
	"context"
	"strings"
	"testing"

	"colonyhall/internal/modules/git/provider"
	"colonyhall/internal/platform/ids"
)

// hostWriter is a RepoWriter that takes the URLs of one host; its write
// methods are never called here.
type hostWriter struct {
	provider.Writer
	prefix string
}

func (h hostWriter) RepoOf(raw string) (string, string, bool) {
	rest, ok := strings.CutPrefix(raw, h.prefix)
	parts := strings.Split(rest, "/")
	if !ok || len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// The Focus integration (docs/27 9.2) picks the writer by the repository's
// URL: the shared Gitea for its own repositories, GitHub for github.com;
// a workspace with its own Gitea loses only the shared Gitea, and a
// repository no writer knows gets none.
func TestWriterForPicksByRepository(t *testing.T) {
	gitea := hostWriter{prefix: "https://gitea.example.com/"}
	github := hostWriter{prefix: "https://github.com/"}
	store := newMockStore()
	s := &Service{Store: store, Writer: gitea, Writers: []RepoWriter{nil, github}}
	ctx := context.Background()
	ws := ids.V7{}.New()

	w, owner, repo, ok := s.WriterFor(ctx, ws, "https://gitea.example.com/acme/quiz")
	if !ok || w.(hostWriter).prefix != gitea.prefix || owner != "acme" || repo != "quiz" {
		t.Fatalf("gitea: %v %s/%s %v", w, owner, repo, ok)
	}
	w, owner, repo, ok = s.WriterFor(ctx, ws, "https://github.com/badzso-boop/for-humanity")
	if !ok || w.(hostWriter).prefix != github.prefix || owner != "badzso-boop" || repo != "for-humanity" {
		t.Fatalf("github: %v %s/%s %v", w, owner, repo, ok)
	}
	if _, _, _, ok := s.WriterFor(ctx, ws, "https://gitlab.example.com/acme/quiz"); ok {
		t.Fatal("a repository no writer knows got one")
	}

	// A workspace with its own Gitea: not the shared Gitea, GitHub still.
	store.giteas[ws] = WorkspaceGitea{WorkspaceID: ws, Enabled: true}
	if _, _, _, ok := s.WriterFor(ctx, ws, "https://gitea.example.com/acme/quiz"); ok {
		t.Fatal("the shared Gitea wrote for a workspace with its own")
	}
	if _, _, _, ok := s.WriterFor(ctx, ws, "https://github.com/acme/quiz"); !ok {
		t.Fatal("its own Gitea took GitHub away")
	}

	// GitHub only (no shared Gitea write token).
	only := &Service{Store: newMockStore(), Writers: []RepoWriter{github}}
	if _, _, _, ok := only.WriterFor(ctx, ws, "https://github.com/acme/quiz"); !ok {
		t.Fatal("github alone")
	}
	if _, _, _, ok := only.WriterFor(ctx, ws, "https://gitea.example.com/acme/quiz"); ok {
		t.Fatal("no gitea writer, yet one")
	}
	none := &Service{Store: newMockStore()}
	if _, _, _, ok := none.WriterFor(ctx, ws, "https://github.com/acme/quiz"); ok {
		t.Fatal("no writer at all, yet one")
	}
}
