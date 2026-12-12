// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package memory is the in-memory projects.Store (tests, make run-mem).
package memory

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store keeps projects in memory.
type Store struct {
	mu           sync.RWMutex
	projects     map[ids.ID]projects.Project
	versions     []projects.RulesVersion
	proposals    []projects.Proposal
	locations    map[ids.ID]projects.Location
	environments map[ids.ID]projects.Environment
	suites       map[ids.ID]projects.TestSuite
}

var _ projects.Store = (*Store)(nil)

// New returns an empty store.
func New() *Store {
	return &Store{projects: map[ids.ID]projects.Project{}, locations: map[ids.ID]projects.Location{},
		environments: map[ids.ID]projects.Environment{}, suites: map[ids.ID]projects.TestSuite{}}
}

func clone(p projects.Project) projects.Project {
	p.Types = slices.Clone(p.Types)
	p.Commands = maps.Clone(p.Commands)
	p.TestCommands = slices.Clone(p.TestCommands)
	p.Repos = slices.Clone(p.Repos)
	if p.Types == nil {
		p.Types = []string{}
	}
	if p.Commands == nil {
		p.Commands = map[string]string{}
	}
	if p.TestCommands == nil {
		p.TestCommands = []projects.TestCommand{}
	}
	if p.Repos == nil {
		p.Repos = []projects.Repo{}
	}
	return p
}

func (s *Store) Insert(_ context.Context, p projects.Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.projects {
		if o.WorkspaceID == p.WorkspaceID && o.Name == p.Name {
			return db.ErrConflict
		}
	}
	if p.MergeStyle == "" { // as the Postgres store
		p.MergeStyle = "merge"
	}
	s.projects[p.ID] = clone(p)
	return nil
}

func (s *Store) Update(_ context.Context, p projects.Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.projects[p.ID]
	if !ok || o.WorkspaceID != p.WorkspaceID {
		return db.ErrNotFound
	}
	o.Description, o.Types, o.Commands, o.TestCommands = p.Description, p.Types, p.Commands, p.TestCommands
	o.ChannelID, o.Repos, o.UpdatedAt = p.ChannelID, p.Repos, p.UpdatedAt
	if p.MergeStyle != "" {
		o.MergeStyle = p.MergeStyle
	} else {
		o.MergeStyle = "merge"
	}
	s.projects[p.ID] = clone(o)
	return nil
}

func (s *Store) Archive(_ context.Context, workspaceID, id ids.ID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.projects[id]
	if !ok || o.WorkspaceID != workspaceID {
		return db.ErrNotFound
	}
	o.ArchivedAt, o.UpdatedAt = &at, at
	s.projects[id] = o
	return nil
}

func (s *Store) Get(_ context.Context, workspaceID, id ids.ID) (projects.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.projects[id]
	if !ok || p.WorkspaceID != workspaceID {
		return projects.Project{}, db.ErrNotFound
	}
	return clone(p), nil
}

func (s *Store) GetByName(_ context.Context, workspaceID ids.ID, name string) (projects.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.projects {
		if p.WorkspaceID == workspaceID && p.Name == name {
			return clone(p), nil
		}
	}
	return projects.Project{}, db.ErrNotFound
}

func (s *Store) List(_ context.Context, workspaceID ids.ID, withArchived bool) ([]projects.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []projects.Project{}
	for _, p := range s.projects {
		if p.WorkspaceID == workspaceID && (withArchived || p.ArchivedAt == nil) {
			out = append(out, clone(p))
		}
	}
	slices.SortFunc(out, func(a, b projects.Project) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *Store) InsertRulesVersion(_ context.Context, v projects.RulesVersion) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.versions {
		if o.ProjectID == v.ProjectID && o.Version == v.Version {
			return db.ErrConflict
		}
	}
	v.Sections = slices.Clone(v.Sections)
	s.versions = append(s.versions, v)
	return nil
}

func (s *Store) rulesVersions(workspaceID, projectID ids.ID) []projects.RulesVersion {
	var out []projects.RulesVersion
	for _, v := range s.versions {
		if v.WorkspaceID == workspaceID && v.ProjectID == projectID {
			v.Sections = slices.Clone(v.Sections)
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b projects.RulesVersion) int { return cmp.Compare(b.Version, a.Version) })
	return out
}

func (s *Store) LatestRulesVersion(_ context.Context, workspaceID, projectID ids.ID) (projects.RulesVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.rulesVersions(workspaceID, projectID)
	if len(all) == 0 {
		return projects.RulesVersion{}, db.ErrNotFound
	}
	return all[0], nil
}

func (s *Store) GetRulesVersion(_ context.Context, workspaceID, projectID ids.ID, version int) (projects.RulesVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, v := range s.rulesVersions(workspaceID, projectID) {
		if v.Version == version {
			return v, nil
		}
	}
	return projects.RulesVersion{}, db.ErrNotFound
}

func (s *Store) ListRulesVersions(_ context.Context, workspaceID, projectID ids.ID, limit int) ([]projects.RulesVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.rulesVersions(workspaceID, projectID)
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	if all == nil {
		all = []projects.RulesVersion{}
	}
	return all, nil
}

func (s *Store) UpsertLocation(_ context.Context, l projects.Location) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, o := range s.locations {
		if o.ProjectID == l.ProjectID && o.HostID == l.HostID && o.Path == l.Path {
			o.ReportedAt = l.ReportedAt
			s.locations[id] = o
			return nil
		}
	}
	s.locations[l.ID] = l
	return nil
}

func (s *Store) ListLocations(_ context.Context, workspaceID, projectID ids.ID) ([]projects.Location, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []projects.Location{}
	for _, l := range s.locations {
		if l.WorkspaceID == workspaceID && l.ProjectID == projectID {
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b projects.Location) int {
		return cmp.Or(cmp.Compare(a.HostID.String(), b.HostID.String()), cmp.Compare(a.Path, b.Path))
	})
	return out, nil
}

func (s *Store) ListHostLocations(_ context.Context, workspaceID, hostID ids.ID) ([]projects.Location, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []projects.Location{}
	for _, l := range s.locations {
		if l.WorkspaceID == workspaceID && l.HostID == hostID {
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b projects.Location) int {
		return cmp.Or(cmp.Compare(a.ProjectID.String(), b.ProjectID.String()), cmp.Compare(a.Path, b.Path))
	})
	return out, nil
}

func (s *Store) DeleteLocation(_ context.Context, workspaceID, id ids.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.locations[id]; ok && l.WorkspaceID == workspaceID {
		delete(s.locations, id)
	}
	return nil
}

func (s *Store) InsertEnvironment(_ context.Context, e projects.Environment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.environments {
		if o.ProjectID == e.ProjectID && o.Name == e.Name {
			return db.ErrConflict
		}
	}
	e.SecretNames = slices.Clone(e.SecretNames)
	s.environments[e.ID] = e
	return nil
}

func (s *Store) UpdateEnvironment(_ context.Context, e projects.Environment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.environments[e.ID]
	if !ok || o.WorkspaceID != e.WorkspaceID || o.ProjectID != e.ProjectID {
		return db.ErrNotFound
	}
	for id, x := range s.environments {
		if id != e.ID && x.ProjectID == e.ProjectID && x.Name == e.Name {
			return db.ErrConflict
		}
	}
	e.CreatedAt = o.CreatedAt
	e.SecretNames = slices.Clone(e.SecretNames)
	s.environments[e.ID] = e
	return nil
}

func (s *Store) DeleteEnvironment(_ context.Context, workspaceID, projectID, id ids.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.environments[id]
	if !ok || o.WorkspaceID != workspaceID || o.ProjectID != projectID {
		return db.ErrNotFound
	}
	delete(s.environments, id)
	return nil
}

func (s *Store) GetEnvironment(_ context.Context, workspaceID, projectID, id ids.ID) (projects.Environment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o, ok := s.environments[id]
	if !ok || o.WorkspaceID != workspaceID || o.ProjectID != projectID {
		return projects.Environment{}, db.ErrNotFound
	}
	o.SecretNames = slices.Clone(o.SecretNames)
	return o, nil
}

func (s *Store) ListEnvironments(_ context.Context, workspaceID, projectID ids.ID) ([]projects.Environment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []projects.Environment{}
	for _, e := range s.environments {
		if e.WorkspaceID == workspaceID && e.ProjectID == projectID {
			e.SecretNames = slices.Clone(e.SecretNames)
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b projects.Environment) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *Store) InsertTestSuite(_ context.Context, t projects.TestSuite) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.suites {
		if o.ProjectID == t.ProjectID && o.Kind == t.Kind && o.Path == t.Path {
			return db.ErrConflict
		}
	}
	s.suites[t.ID] = t
	return nil
}

func (s *Store) DeleteTestSuite(_ context.Context, workspaceID, projectID, id ids.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.suites[id]
	if !ok || o.WorkspaceID != workspaceID || o.ProjectID != projectID {
		return db.ErrNotFound
	}
	delete(s.suites, id)
	return nil
}

func (s *Store) ListTestSuites(_ context.Context, workspaceID, projectID ids.ID) ([]projects.TestSuite, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []projects.TestSuite{}
	for _, t := range s.suites {
		if t.WorkspaceID == workspaceID && t.ProjectID == projectID {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b projects.TestSuite) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Path, b.Path))
	})
	return out, nil
}
