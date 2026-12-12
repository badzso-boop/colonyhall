// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres is the Postgres projects.Store.
package postgres

import (
	"context"
	"encoding/json"
	"time"

	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/projects/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements projects.Store on Postgres.
type Store struct{ DB *db.Postgres }

var _ projects.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

func toProject(r sqlcgen.Project) (projects.Project, error) {
	p := projects.Project{ID: r.ID, WorkspaceID: r.WorkspaceID, Name: r.Name, Description: r.Description, Types: r.Types,
		ChannelID: r.ChannelID, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt,
		Repos: []projects.Repo{}, MergeStyle: r.MergeStyle}
	if p.Types == nil {
		p.Types = []string{}
	}
	if err := json.Unmarshal(r.Commands, &p.Commands); err != nil {
		return p, err
	}
	if err := json.Unmarshal(r.TestCommands, &p.TestCommands); err != nil {
		return p, err
	}
	if p.Commands == nil {
		p.Commands = map[string]string{}
	}
	if p.TestCommands == nil {
		p.TestCommands = []projects.TestCommand{}
	}
	return p, nil
}

// withRepos loads the repositories of the projects.
func (s *Store) withRepos(ctx context.Context, workspaceID ids.ID, list []projects.Project) error {
	if len(list) == 0 {
		return nil
	}
	pids := make([]ids.ID, len(list))
	at := map[ids.ID]int{}
	for i, p := range list {
		pids[i], at[p.ID] = p.ID, i
	}
	rows, err := s.q(ctx).ListProjectRepos(ctx, sqlcgen.ListProjectReposParams{WorkspaceID: workspaceID, ProjectIds: pids})
	if err != nil {
		return err
	}
	for _, r := range rows {
		i := at[r.ProjectID]
		list[i].Repos = append(list[i].Repos, projects.Repo{ID: r.ID, URL: r.Url, DefaultBranch: r.DefaultBranch, Provider: r.Provider})
	}
	return nil
}

func (s *Store) writeRepos(ctx context.Context, p projects.Project) error {
	q := s.q(ctx)
	if err := q.DeleteProjectRepos(ctx, sqlcgen.DeleteProjectReposParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID}); err != nil {
		return err
	}
	for i, r := range p.Repos {
		if err := q.InsertProjectRepo(ctx, sqlcgen.InsertProjectRepoParams{ID: r.ID, WorkspaceID: p.WorkspaceID, ProjectID: p.ID,
			Url: r.URL, DefaultBranch: r.DefaultBranch, Provider: r.Provider, Position: int32(i)}); err != nil {
			return db.Conflict(err)
		}
	}
	return nil
}

func (s *Store) Insert(ctx context.Context, p projects.Project) error {
	cmds, err := json.Marshal(p.Commands)
	if err != nil {
		return err
	}
	tcs, err := json.Marshal(p.TestCommands)
	if err != nil {
		return err
	}
	types := p.Types
	if types == nil {
		types = []string{}
	}
	if err := s.q(ctx).InsertProject(ctx, sqlcgen.InsertProjectParams{ID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name,
		Description: p.Description, Types: types, Commands: cmds, TestCommands: tcs, ChannelID: p.ChannelID, CreatedBy: p.CreatedBy,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, MergeStyle: mergeStyle(p.MergeStyle)}); err != nil {
		return db.Conflict(err)
	}
	return s.writeRepos(ctx, p)
}

func (s *Store) Update(ctx context.Context, p projects.Project) error {
	cmds, err := json.Marshal(p.Commands)
	if err != nil {
		return err
	}
	tcs, err := json.Marshal(p.TestCommands)
	if err != nil {
		return err
	}
	types := p.Types
	if types == nil {
		types = []string{}
	}
	if err := db.Affected(s.q(ctx).UpdateProject(ctx, sqlcgen.UpdateProjectParams{WorkspaceID: p.WorkspaceID, ID: p.ID,
		Description: p.Description, Types: types, Commands: cmds, TestCommands: tcs, ChannelID: p.ChannelID, UpdatedAt: p.UpdatedAt, MergeStyle: mergeStyle(p.MergeStyle)})); err != nil {
		return err
	}
	return s.writeRepos(ctx, p)
}

func (s *Store) Archive(ctx context.Context, workspaceID, id ids.ID, at time.Time) error {
	return db.Affected(s.q(ctx).ArchiveProject(ctx, sqlcgen.ArchiveProjectParams{WorkspaceID: workspaceID, ID: id, ArchivedAt: &at}))
}

func (s *Store) one(ctx context.Context, workspaceID ids.ID, r sqlcgen.Project, err error) (projects.Project, error) {
	if err != nil {
		return projects.Project{}, db.NotFound(err)
	}
	p, err := toProject(r)
	if err != nil {
		return projects.Project{}, err
	}
	list := []projects.Project{p}
	if err := s.withRepos(ctx, workspaceID, list); err != nil {
		return projects.Project{}, err
	}
	return list[0], nil
}

func (s *Store) Get(ctx context.Context, workspaceID, id ids.ID) (projects.Project, error) {
	r, err := s.q(ctx).GetProject(ctx, sqlcgen.GetProjectParams{WorkspaceID: workspaceID, ID: id})
	return s.one(ctx, workspaceID, r, err)
}

func (s *Store) GetByName(ctx context.Context, workspaceID ids.ID, name string) (projects.Project, error) {
	r, err := s.q(ctx).GetProjectByName(ctx, sqlcgen.GetProjectByNameParams{WorkspaceID: workspaceID, Name: name})
	return s.one(ctx, workspaceID, r, err)
}

func (s *Store) List(ctx context.Context, workspaceID ids.ID, withArchived bool) ([]projects.Project, error) {
	rows, err := s.q(ctx).ListProjects(ctx, sqlcgen.ListProjectsParams{WorkspaceID: workspaceID, WithArchived: withArchived})
	if err != nil {
		return nil, err
	}
	out := make([]projects.Project, 0, len(rows))
	for _, r := range rows {
		p, err := toProject(r)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, s.withRepos(ctx, workspaceID, out)
}

func toVersion(r sqlcgen.ProjectRulesVersion) (projects.RulesVersion, error) {
	v := projects.RulesVersion{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Version: int(r.Version),
		Note: r.Note, AuthorID: r.AuthorID, CreatedAt: r.CreatedAt}
	if err := json.Unmarshal(r.Sections, &v.Sections); err != nil {
		return v, err
	}
	if v.Sections == nil {
		v.Sections = []projects.Section{}
	}
	return v, nil
}

func (s *Store) InsertRulesVersion(ctx context.Context, v projects.RulesVersion) error {
	secs, err := json.Marshal(v.Sections)
	if err != nil {
		return err
	}
	return db.Conflict(s.q(ctx).InsertRulesVersion(ctx, sqlcgen.InsertRulesVersionParams{ID: v.ID, WorkspaceID: v.WorkspaceID,
		ProjectID: v.ProjectID, Version: int32(v.Version), Sections: secs, Note: v.Note, AuthorID: v.AuthorID, CreatedAt: v.CreatedAt}))
}

func (s *Store) LatestRulesVersion(ctx context.Context, workspaceID, projectID ids.ID) (projects.RulesVersion, error) {
	r, err := s.q(ctx).LatestRulesVersion(ctx, sqlcgen.LatestRulesVersionParams{WorkspaceID: workspaceID, ProjectID: projectID})
	if err != nil {
		return projects.RulesVersion{}, db.NotFound(err)
	}
	return toVersion(r)
}

func (s *Store) GetRulesVersion(ctx context.Context, workspaceID, projectID ids.ID, version int) (projects.RulesVersion, error) {
	r, err := s.q(ctx).GetRulesVersion(ctx, sqlcgen.GetRulesVersionParams{WorkspaceID: workspaceID, ProjectID: projectID, Version: int32(version)})
	if err != nil {
		return projects.RulesVersion{}, db.NotFound(err)
	}
	return toVersion(r)
}

func (s *Store) ListRulesVersions(ctx context.Context, workspaceID, projectID ids.ID, limit int) ([]projects.RulesVersion, error) {
	rows, err := s.q(ctx).ListRulesVersions(ctx, sqlcgen.ListRulesVersionsParams{WorkspaceID: workspaceID, ProjectID: projectID, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]projects.RulesVersion, 0, len(rows))
	for _, r := range rows {
		v, err := toVersion(r)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Store) UpsertLocation(ctx context.Context, l projects.Location) error {
	return s.q(ctx).UpsertLocation(ctx, sqlcgen.UpsertLocationParams{ID: l.ID, WorkspaceID: l.WorkspaceID, ProjectID: l.ProjectID,
		HostID: l.HostID, Path: l.Path, ReportedAt: l.ReportedAt})
}

func (s *Store) ListHostLocations(ctx context.Context, workspaceID, hostID ids.ID) ([]projects.Location, error) {
	rows, err := s.q(ctx).ListHostLocations(ctx, sqlcgen.ListHostLocationsParams{WorkspaceID: workspaceID, HostID: hostID})
	if err != nil {
		return nil, err
	}
	out := make([]projects.Location, len(rows))
	for i, r := range rows {
		out[i] = projects.Location{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, HostID: r.HostID, Path: r.Path, ReportedAt: r.ReportedAt}
	}
	return out, nil
}

func (s *Store) DeleteLocation(ctx context.Context, workspaceID, id ids.ID) error {
	return s.q(ctx).DeleteLocation(ctx, sqlcgen.DeleteLocationParams{WorkspaceID: workspaceID, ID: id})
}

func (s *Store) ListLocations(ctx context.Context, workspaceID, projectID ids.ID) ([]projects.Location, error) {
	rows, err := s.q(ctx).ListLocations(ctx, sqlcgen.ListLocationsParams{WorkspaceID: workspaceID, ProjectID: projectID})
	if err != nil {
		return nil, err
	}
	out := make([]projects.Location, len(rows))
	for i, r := range rows {
		out[i] = projects.Location{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, HostID: r.HostID, Path: r.Path, ReportedAt: r.ReportedAt}
	}
	return out, nil
}

func toEnvironment(r sqlcgen.ProjectEnvironment) projects.Environment {
	e := projects.Environment{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Name: r.Name, Kind: r.Kind,
		Production: r.Production, HostID: r.HostID, Ref: r.Ref, URL: r.Url, Approval: r.Approval, Lease: r.Lease,
		TTLMinutes: int(r.TtlMinutes), SecretNames: r.SecretNames, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if e.SecretNames == nil {
		e.SecretNames = []string{}
	}
	return e
}

func secretNames(e projects.Environment) []string {
	if e.SecretNames == nil {
		return []string{}
	}
	return e.SecretNames
}

func (s *Store) InsertEnvironment(ctx context.Context, e projects.Environment) error {
	return db.Conflict(s.q(ctx).InsertEnvironment(ctx, sqlcgen.InsertEnvironmentParams{ID: e.ID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID,
		Name: e.Name, Kind: e.Kind, Production: e.Production, HostID: e.HostID, Ref: e.Ref, Url: e.URL, Approval: e.Approval,
		Lease: e.Lease, TtlMinutes: int32(e.TTLMinutes), SecretNames: secretNames(e), CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}))
}

func (s *Store) UpdateEnvironment(ctx context.Context, e projects.Environment) error {
	return db.Conflict(db.Affected(s.q(ctx).UpdateEnvironment(ctx, sqlcgen.UpdateEnvironmentParams{WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID,
		ID: e.ID, Name: e.Name, Kind: e.Kind, Production: e.Production, HostID: e.HostID, Ref: e.Ref, Url: e.URL, Approval: e.Approval,
		Lease: e.Lease, TtlMinutes: int32(e.TTLMinutes), SecretNames: secretNames(e), UpdatedAt: e.UpdatedAt})))
}

func (s *Store) DeleteEnvironment(ctx context.Context, workspaceID, projectID, id ids.ID) error {
	return db.Affected(s.q(ctx).DeleteEnvironment(ctx, sqlcgen.DeleteEnvironmentParams{WorkspaceID: workspaceID, ProjectID: projectID, ID: id}))
}

func (s *Store) GetEnvironment(ctx context.Context, workspaceID, projectID, id ids.ID) (projects.Environment, error) {
	r, err := s.q(ctx).GetEnvironment(ctx, sqlcgen.GetEnvironmentParams{WorkspaceID: workspaceID, ProjectID: projectID, ID: id})
	if err != nil {
		return projects.Environment{}, db.NotFound(err)
	}
	return toEnvironment(r), nil
}

func (s *Store) ListEnvironments(ctx context.Context, workspaceID, projectID ids.ID) ([]projects.Environment, error) {
	rows, err := s.q(ctx).ListEnvironments(ctx, sqlcgen.ListEnvironmentsParams{WorkspaceID: workspaceID, ProjectID: projectID})
	if err != nil {
		return nil, err
	}
	out := make([]projects.Environment, len(rows))
	for i, r := range rows {
		out[i] = toEnvironment(r)
	}
	return out, nil
}

func (s *Store) InsertTestSuite(ctx context.Context, t projects.TestSuite) error {
	return db.Conflict(s.q(ctx).InsertTestSuite(ctx, sqlcgen.InsertTestSuiteParams{ID: t.ID, WorkspaceID: t.WorkspaceID, ProjectID: t.ProjectID,
		Kind: t.Kind, Path: t.Path, Command: t.Command, CreatedAt: t.CreatedAt}))
}

func (s *Store) DeleteTestSuite(ctx context.Context, workspaceID, projectID, id ids.ID) error {
	return db.Affected(s.q(ctx).DeleteTestSuite(ctx, sqlcgen.DeleteTestSuiteParams{WorkspaceID: workspaceID, ProjectID: projectID, ID: id}))
}

func (s *Store) ListTestSuites(ctx context.Context, workspaceID, projectID ids.ID) ([]projects.TestSuite, error) {
	rows, err := s.q(ctx).ListTestSuites(ctx, sqlcgen.ListTestSuitesParams{WorkspaceID: workspaceID, ProjectID: projectID})
	if err != nil {
		return nil, err
	}
	out := make([]projects.TestSuite, len(rows))
	for i, r := range rows {
		out[i] = projects.TestSuite{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Kind: r.Kind, Path: r.Path,
			Command: r.Command, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// mergeStyle is the stored merge style: merge when the caller left it empty
// (the service fills it; a direct store user may not).
func mergeStyle(s string) string {
	if s == "" {
		return "merge"
	}
	return s
}
