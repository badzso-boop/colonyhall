// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ProjectsConfig (Focus part 1c) tells the guard how to find the
// checkouts of the server's projects inside its roots. Only the roots are
// ever looked at; the deny list and hidden folders are skipped.
type ProjectsConfig struct {
	// ScanDepth is how many folder levels under each root are searched for
	// git repositories whose remote matches a project's repository; 0
	// means the default of 3, a negative value turns the search off.
	ScanDepth int `yaml:"scan_depth"`
	// Paths lists checkouts by hand (a remote that does not match the
	// project's URL, e.g. an internal address): project name or id, and
	// the folder.
	Paths []ProjectPath `yaml:"paths"`
	// RunTests lets people's "run again" requests run the projects' test
	// commands in these checkouts (docs/27 §10.5). Off by default: the
	// commands come from the server's project settings, so the machine's
	// owner opts in here.
	RunTests bool `yaml:"run_tests"`
	// RunDeploys lets this guard execute queued environment deployments for
	// checkouts on this machine (docs/27 §10.3).
	RunDeploys bool `yaml:"run_deploys"`
	// DeployEnvFile points to a 0600 KEY=VALUE secrets file used to supply
	// explicitly named secrets to deploy commands (defaults to deploy.env next
	// to host_token_file if present).
	DeployEnvFile string `yaml:"deploy_env_file"`
}

// ProjectPath is a checkout listed in guard.yaml.
type ProjectPath struct {
	Project string `yaml:"project"`
	Path    string `yaml:"path"`
}

// HostProject is a project the server asks the guard to look for.
type HostProject struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Repos []string `json:"repos"`
}

// ProjectLocation is a checkout reported to the server.
type ProjectLocation struct {
	ProjectID string `json:"project_id"`
	Path      string `json:"path"`
}

// HostProjects fetches the projects to look for (host token). The server
// answers 404 while its Focus switch is off.
func (c *Client) HostProjects(ctx context.Context) ([]HostProject, error) {
	var r struct {
		Projects []HostProject `json:"projects"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/host/projects", nil, &r)
	return r.Projects, err
}

// ReportProjectLocations replaces this machine's checkouts on the server.
func (c *Client) ReportProjectLocations(ctx context.Context, locs []ProjectLocation) error {
	if locs == nil {
		locs = []ProjectLocation{}
	}
	return c.do(ctx, http.MethodPut, "/api/v1/host/project-locations", map[string]any{"locations": locs}, nil)
}

const (
	defaultProjectScanDepth = 3
	// maxScannedDirs caps one search, so a root with a huge tree costs a
	// bounded walk.
	maxScannedDirs = 20000
	maxLocations   = 500
	locateEvery    = 10 * time.Minute
	// locateRefresh re-sends an unchanged list now and then, so the
	// report times on the server stay fresh.
	locateRefresh = time.Hour
)

// skippedDirs are never searched for repositories.
var skippedDirs = map[string]bool{"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true,
	"__pycache__": true}

// NormalizeRepoURL reduces a git remote to host/owner/repo in lower case,
// so https, ssh and scp-like forms of the same repository compare equal
// (the scheme, user, port and a trailing .git are dropped).
func NormalizeRepoURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var host, path string
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" {
			return ""
		}
		host, path = u.Hostname(), u.Path
	} else if at := strings.Index(s, ":"); at > 0 && !strings.Contains(s[:at], "/") {
		// scp-like: [user@]host:owner/repo.git
		host, path = s[:at], s[at+1:]
		if i := strings.LastIndex(host, "@"); i >= 0 {
			host = host[i+1:]
		}
	} else {
		return ""
	}
	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")
	path = strings.Trim(path, "/")
	if host == "" || path == "" {
		return ""
	}
	return strings.ToLower(host + "/" + path)
}

// findRepos walks the roots up to depth levels and returns each git
// repository's folder with its remote URLs. A repository is not searched
// further (its submodules and vendored trees are not checkouts of their
// own); hidden folders, the deny list and build folders are skipped.
func findRepos(roots []string, depth int, home string) map[string][]string {
	out := map[string][]string{}
	denied := deniedPaths(home)
	seen := 0
	for _, root := range roots {
		base := strings.Count(root, string(filepath.Separator))
		if root == "/" {
			base = 0
		}
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() && p != root {
					return fs.SkipDir
				}
				return nil
			}
			if !d.IsDir() {
				return nil
			}
			if seen++; seen > maxScannedDirs {
				return fs.SkipAll
			}
			if p != root {
				name := d.Name()
				if strings.HasPrefix(name, ".") || skippedDirs[name] {
					return fs.SkipDir
				}
				for _, dn := range denied {
					if within(p, dn) {
						return fs.SkipDir
					}
				}
			}
			if remotes, ok := repoRemotes(p); ok {
				out[p] = remotes
				return fs.SkipDir
			}
			if strings.Count(p, string(filepath.Separator))-base >= depth {
				return fs.SkipDir
			}
			return nil
		})
	}
	return out
}

// repoRemotes reports whether dir is a git checkout (a .git folder, or a
// .git file of a worktree) and returns its remote URLs from the git
// config, without running git.
func repoRemotes(dir string) ([]string, bool) {
	dotgit := filepath.Join(dir, ".git")
	fi, err := os.Lstat(dotgit)
	if err != nil {
		return nil, false
	}
	gitDir := dotgit
	if !fi.IsDir() {
		b, err := os.ReadFile(dotgit)
		if err != nil {
			return nil, false
		}
		line, _, _ := strings.Cut(string(b), "\n")
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
		if !ok {
			return nil, false
		}
		gitDir = strings.TrimSpace(rest)
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(dir, gitDir)
		}
		// A worktree's config lives in the main repository (commondir).
		if c, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
			common := strings.TrimSpace(string(c))
			if !filepath.IsAbs(common) {
				common = filepath.Join(gitDir, common)
			}
			gitDir = common
		}
	}
	return configRemotes(filepath.Join(gitDir, "config")), true
}

// configRemotes reads the url entries of the [remote "…"] sections.
func configRemotes(path string) []string {
	f, err := os.Open(path) //nolint:gosec // a git config inside the machine owner's roots
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var out []string
	inRemote := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			inRemote = strings.HasPrefix(line, "[remote ")
			continue
		}
		if !inRemote {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "url") {
			out = append(out, strings.Trim(strings.TrimSpace(v), `"`))
		}
	}
	return out
}

// matchLocations pairs the found repositories and the listed paths with
// the projects. A listed path must lie inside the roots and outside the
// deny list; problems come back as warnings.
func matchLocations(projects []HostProject, repos map[string][]string, listed []ProjectPath, roots []string, home string) ([]ProjectLocation, []string) {
	byURL := map[string][]string{}
	byRef := map[string]string{}
	for _, p := range projects {
		byRef[p.ID] = p.ID
		byRef[p.Name] = p.ID
		for _, r := range p.Repos {
			if n := NormalizeRepoURL(r); n != "" {
				byURL[n] = append(byURL[n], p.ID)
			}
		}
	}
	set := map[ProjectLocation]bool{}
	for dir, remotes := range repos {
		for _, r := range remotes {
			for _, id := range byURL[NormalizeRepoURL(r)] {
				set[ProjectLocation{ProjectID: id, Path: dir}] = true
			}
		}
	}
	var warnings []string
	for _, lp := range listed {
		id, ok := byRef[lp.Project]
		if !ok {
			warnings = append(warnings, "projects.paths: unknown project "+lp.Project)
			continue
		}
		real, reason := CheckGrant(lp.Path, roots, home)
		if reason != "" {
			warnings = append(warnings, "projects.paths: "+lp.Path+": "+reason)
			continue
		}
		set[ProjectLocation{ProjectID: id, Path: real}] = true
	}
	out := make([]ProjectLocation, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b ProjectLocation) int {
		if c := strings.Compare(a.ProjectID, b.ProjectID); c != 0 {
			return c
		}
		return strings.Compare(a.Path, b.Path)
	})
	if len(out) > maxLocations {
		warnings = append(warnings, "more checkouts than the server takes; the rest are not reported")
		out = out[:maxLocations]
	}
	return out, warnings
}

// locateProjects reports the projects' checkouts on this machine every few
// minutes: only when the list changed, or after an hour. While the
// server's Focus switch is off (404) it stays quiet.
func (s *Supervisor) locateProjects(ctx context.Context) {
	depth := s.Cfg.Projects.ScanDepth
	if depth == 0 {
		depth = defaultProjectScanDepth
	}
	var last []ProjectLocation
	var sentAt time.Time
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		timer.Reset(locateEvery)
		list, err := s.host.HostProjects(ctx)
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			continue
		}
		if err != nil {
			if ctx.Err() == nil {
				s.Log.Warn("guard: projects", "err", err)
			}
			continue
		}
		var repos map[string][]string
		if depth > 0 {
			repos = findRepos(s.roots, depth, s.home)
		}
		locs, warnings := matchLocations(list, repos, s.Cfg.Projects.Paths, s.roots, s.home)
		s.mu.Lock()
		s.projectLocs, s.projectsScanned = locs, true
		s.mu.Unlock()
		for _, w := range warnings {
			s.Log.Warn("guard: project locations", "warning", w)
		}
		if sentAt.IsZero() || !slices.Equal(locs, last) || time.Since(sentAt) > locateRefresh {
			if err := s.host.ReportProjectLocations(ctx, locs); err != nil {
				if ctx.Err() == nil {
					s.Log.Warn("guard: project locations report failed", "err", err)
				}
				continue
			}
			last, sentAt = locs, time.Now()
			s.Log.Debug("guard: project locations reported", "count", len(locs))
		}
	}
}
