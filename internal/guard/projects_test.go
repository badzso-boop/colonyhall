// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNormalizeRepoURL(t *testing.T) {
	want := "git.example.com/acme/quiz-app"
	for _, in := range []string{
		"https://git.example.com/acme/quiz-app",
		"https://git.example.com/acme/quiz-app.git",
		"https://user:secret@git.example.com:3002/Acme/Quiz-App.git/",
		"http://git.example.com/acme/quiz-app/",
		"ssh://git@git.example.com:2223/acme/quiz-app.git",
		"git@git.example.com:acme/quiz-app.git",
		"git.example.com:acme/quiz-app",
	} {
		if got := NormalizeRepoURL(in); got != want {
			t.Errorf("NormalizeRepoURL(%q) = %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{"", "   ", "/srv/git/quiz-app.git", "../quiz-app", "https://git.example.com/", "file:///srv/git/quiz.git"} {
		if got := NormalizeRepoURL(in); got != "" {
			t.Errorf("NormalizeRepoURL(%q) = %q, want empty", in, got)
		}
	}
}

// gitRepo makes a checkout with the given remote (an empty remote: none).
func gitRepo(t *testing.T, dir, remote string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[core]\n\tbare = false\n"
	if remote != "" {
		cfg += "[remote \"origin\"]\n\turl = " + remote + "\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"
	}
	cfg += "[branch \"main\"]\n\tremote = origin\n"
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFindRepos(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	gitRepo(t, filepath.Join(root, "quiz-app"), "git@git.example.com:acme/quiz-app.git")
	// A submodule-like repository inside a checkout is not a checkout of its own.
	gitRepo(t, filepath.Join(root, "quiz-app", "third_party", "lib"), "https://git.example.com/acme/lib")
	gitRepo(t, filepath.Join(root, "work", "clients", "shop"), "https://git.example.com/acme/shop")
	gitRepo(t, filepath.Join(root, "a", "b", "c", "too-deep"), "https://git.example.com/acme/deep")
	gitRepo(t, filepath.Join(root, ".hidden", "repo"), "https://git.example.com/acme/hidden")
	gitRepo(t, filepath.Join(root, "web", "node_modules", "pkg"), "https://git.example.com/acme/pkg")
	gitRepo(t, filepath.Join(root, "local-only"), "")
	// A worktree: a .git file pointing into the main repository's worktrees folder.
	main := filepath.Join(root, "work", "clients", "shop")
	wtGit := filepath.Join(main, ".git", "worktrees", "feature")
	if err := os.MkdirAll(wtGit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGit, "commondir"), []byte("../..\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(root, "shop-feature")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+wtGit+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := findRepos([]string{root}, 3, home)
	var dirs []string
	for d := range got {
		rel, err := filepath.Rel(root, d)
		if err != nil {
			t.Fatalf("rel %q: %v", d, err)
		}
		dirs = append(dirs, filepath.ToSlash(rel))
	}
	slices.Sort(dirs)
	if want := []string{"local-only", "quiz-app", "shop-feature", "work/clients/shop"}; !slices.Equal(dirs, want) {
		t.Fatalf("found %v, want %v", dirs, want)
	}
	if r := got[filepath.Join(root, "quiz-app")]; len(r) != 1 || r[0] != "git@git.example.com:acme/quiz-app.git" {
		t.Fatalf("quiz-app remotes: %v", r)
	}
	if r := got[wt]; len(r) != 1 || r[0] != "https://git.example.com/acme/shop" {
		t.Fatalf("worktree remotes (from the main repository): %v", r)
	}
	if r := got[filepath.Join(root, "local-only")]; len(r) != 0 {
		t.Fatalf("local-only remotes: %v", r)
	}
	if deeper := findRepos([]string{root}, 4, home); deeper[filepath.Join(root, "a", "b", "c", "too-deep")] == nil {
		t.Fatal("depth 4 should reach a/b/c/too-deep")
	}
}

// The deny list (~/.ssh, ~/.config/colonyhall, …) is never searched, even
// when the home folder is a root.
func TestFindReposSkipsTheDenyList(t *testing.T) {
	home := t.TempDir()
	gitRepo(t, filepath.Join(home, "projects", "quiz-app"), "https://git.example.com/acme/quiz-app")
	gitRepo(t, filepath.Join(home, ".config", "colonyhall", "repo"), "https://git.example.com/acme/secret")
	got := findRepos([]string{home}, 3, home)
	if len(got) != 1 || got[filepath.Join(home, "projects", "quiz-app")] == nil {
		t.Fatalf("found %v", got)
	}
}

func TestMatchLocations(t *testing.T) {
	root := normalizePath(t.TempDir())
	outside := normalizePath(t.TempDir())
	listed := filepath.Join(root, "mirror")
	if err := os.MkdirAll(listed, 0o755); err != nil {
		t.Fatal(err)
	}
	projects := []HostProject{
		{ID: "p-quiz", Name: "quiz-app", Repos: []string{"https://git.example.com/acme/quiz-app.git"}},
		{ID: "p-shop", Name: "shop", Repos: []string{"https://github.com/acme/shop"}},
		{ID: "p-none", Name: "no-repo"},
	}
	repos := map[string][]string{
		root + "/quiz-app":    {"git@git.example.com:acme/quiz-app.git"},
		root + "/quiz-app-2":  {"https://example.org/fork/quiz-app", "ssh://git@git.example.com:2223/acme/quiz-app"},
		root + "/unrelated":   {"https://git.example.com/acme/other"},
		root + "/local-only":  nil,
		root + "/shop-mirror": {"http://192.0.2.10:3002/acme/shop.git"},
	}
	paths := []ProjectPath{
		{Project: "shop", Path: listed},
		{Project: "p-none", Path: listed},
		{Project: "ghost", Path: listed},
		{Project: "shop", Path: outside},
	}
	locs, warnings := matchLocations(projects, repos, paths, []string{root}, t.TempDir())
	want := []ProjectLocation{
		{ProjectID: "p-none", Path: listed},
		{ProjectID: "p-quiz", Path: root + "/quiz-app"},
		{ProjectID: "p-quiz", Path: root + "/quiz-app-2"},
		{ProjectID: "p-shop", Path: listed},
	}
	if !slices.Equal(locs, want) {
		t.Fatalf("locations:\n got %v\nwant %v", locs, want)
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0], "unknown project ghost") || !strings.Contains(warnings[1], "outside the root folders") {
		t.Fatalf("warnings: %v", warnings)
	}
}

func TestConfigProjectPaths(t *testing.T) {
	home, _ := os.UserHomeDir()
	c := Config{Server: "http://x", HostTokenFile: "/tmp/t", Roots: []string{"/"},
		Projects: ProjectsConfig{Paths: []ProjectPath{{Project: "quiz-app", Path: "~/work/quiz-app/"}}}}
	if err := c.validateHost(); err != nil {
		t.Fatal(err)
	}
	if got := c.Projects.Paths[0].Path; got != filepath.Join(home, "work", "quiz-app") {
		t.Fatalf("expanded path: %q", got)
	}
	for _, bad := range []ProjectPath{{Project: "", Path: "/srv/x"}, {Project: "x", Path: ""}, {Project: "x", Path: "work/x"}} {
		c := Config{Server: "http://x", HostTokenFile: "/tmp/t", Roots: []string{"/"}, Projects: ProjectsConfig{Paths: []ProjectPath{bad}}}
		if err := c.validateHost(); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
}
