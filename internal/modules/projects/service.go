// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package projects

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Channels finds the channel a project's cards go to.
type Channels interface {
	ChannelByID(ctx context.Context, id ids.ID) (conversation.Channel, error)
}

// Hosts finds a machine (an environment's or a location's).
type Hosts interface {
	HostByID(ctx context.Context, id ids.ID) (hosts.Host, error)
}

// Service is the projects use cases. Every actor of the workspace reads
// projects and their rules (agents through MCP); only an active admin
// changes them (the rules steward's proposals come in part 15).
type Service struct {
	Store    Store
	Channels Channels
	Hosts    Hosts
	Events   eventlog.Store
	Bus      bus.Bus
	Tx       db.TxRunner
	IDs      ids.Generator
	Clock    clock.Clock
	// Notify tells an agent something in its DM with the human who acted
	// (the steward learns of a rejected proposal, docs/27 13.17); nil: no
	// notice.
	Notify func(ctx context.Context, by identity.Actor, to ids.ID, body string) error
}

// ProjectInput creates a project.
type ProjectInput struct {
	Name         string
	Description  string
	Types        []string
	Commands     map[string]string
	TestCommands []TestCommand
	ChannelID    *ids.ID
	Repos        []Repo
	MergeStyle   string // "": merge
}

// ProjectPatch changes a project; nil fields stay. ClearChannel removes
// the channel.
type ProjectPatch struct {
	Description  *string
	Types        *[]string
	Commands     *map[string]string
	TestCommands *[]TestCommand
	ChannelID    *ids.ID
	ClearChannel bool
	Repos        *[]Repo
	MergeStyle   *string
}

func (s *Service) mayChange(by identity.Actor) error {
	if by.Halted {
		return identity.ErrHalted
	}
	if !by.IsActiveAdmin() {
		return ErrForbidden
	}
	return nil
}

// List returns the workspace's projects by name.
func (s *Service) List(ctx context.Context, by identity.Actor, withArchived bool) ([]Project, error) {
	return s.Store.List(ctx, by.WorkspaceID, withArchived)
}

// Get returns one project.
func (s *Service) Get(ctx context.Context, by identity.Actor, id ids.ID) (Project, error) {
	p, err := s.Store.Get(ctx, by.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		return Project{}, ErrNotFound
	}
	return p, err
}

// Resolve finds a project by name or id (the MCP tools take either).
func (s *Service) Resolve(ctx context.Context, by identity.Actor, nameOrID string) (Project, error) {
	nameOrID = strings.TrimSpace(nameOrID)
	if id, err := ids.Parse(nameOrID); err == nil {
		return s.Get(ctx, by, id)
	}
	p, err := s.Store.GetByName(ctx, by.WorkspaceID, strings.ToLower(nameOrID))
	if errors.Is(err, db.ErrNotFound) {
		return Project{}, ErrNotFound
	}
	return p, err
}

// Create makes a project.
func (s *Service) Create(ctx context.Context, by identity.Actor, in ProjectInput) (Project, error) {
	if err := s.mayChange(by); err != nil {
		return Project{}, err
	}
	now := s.Clock.Now()
	p := Project{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, Name: strings.TrimSpace(in.Name),
		Description: strings.TrimSpace(in.Description), Types: in.Types, Commands: in.Commands, TestCommands: in.TestCommands,
		ChannelID: in.ChannelID, Repos: in.Repos, MergeStyle: in.MergeStyle, CreatedBy: by.ID, CreatedAt: now, UpdatedAt: now}
	if !ValidName(p.Name) {
		return Project{}, ErrNameInvalid
	}
	if err := s.normalize(ctx, by, &p); err != nil {
		return Project{}, err
	}
	err := s.change(ctx, by, EventCreated, p.ID, func(ctx context.Context) (Changed, error) {
		if err := s.Store.Insert(ctx, p); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return Changed{}, ErrNameTaken
			}
			return Changed{}, err
		}
		return Changed{ProjectID: p.ID.String(), Name: p.Name}, nil
	})
	if err != nil {
		return Project{}, err
	}
	return p, nil
}

// Update changes a project's description, types, commands, channel or
// repositories. The name stays: work items and rules refer to it.
func (s *Service) Update(ctx context.Context, by identity.Actor, id ids.ID, in ProjectPatch) (Project, error) {
	if err := s.mayChange(by); err != nil {
		return Project{}, err
	}
	p, err := s.Get(ctx, by, id)
	if err != nil {
		return Project{}, err
	}
	if p.ArchivedAt != nil {
		return Project{}, ErrArchived
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if in.Types != nil {
		p.Types = *in.Types
	}
	if in.Commands != nil {
		p.Commands = *in.Commands
	}
	if in.TestCommands != nil {
		p.TestCommands = *in.TestCommands
	}
	if in.ClearChannel {
		p.ChannelID = nil
	} else if in.ChannelID != nil {
		p.ChannelID = in.ChannelID
	}
	if in.Repos != nil {
		p.Repos = *in.Repos
	}
	if in.MergeStyle != nil {
		p.MergeStyle = *in.MergeStyle
	}
	if err := s.normalize(ctx, by, &p); err != nil {
		return Project{}, err
	}
	p.UpdatedAt = s.Clock.Now()
	err = s.change(ctx, by, EventUpdated, p.ID, func(ctx context.Context) (Changed, error) {
		if err := s.Store.Update(ctx, p); err != nil {
			return Changed{}, err
		}
		return Changed{ProjectID: p.ID.String(), Name: p.Name}, nil
	})
	if err != nil {
		return Project{}, err
	}
	return p, nil
}

// Archive archives a project (projects are never deleted: work items and
// rules versions point at them).
func (s *Service) Archive(ctx context.Context, by identity.Actor, id ids.ID) (Project, error) {
	if err := s.mayChange(by); err != nil {
		return Project{}, err
	}
	p, err := s.Get(ctx, by, id)
	if err != nil {
		return Project{}, err
	}
	if p.ArchivedAt != nil {
		return p, nil
	}
	now := s.Clock.Now()
	err = s.change(ctx, by, EventArchived, p.ID, func(ctx context.Context) (Changed, error) {
		if err := s.Store.Archive(ctx, by.WorkspaceID, id, now); err != nil {
			return Changed{}, err
		}
		return Changed{ProjectID: p.ID.String(), Name: p.Name}, nil
	})
	if err != nil {
		return Project{}, err
	}
	p.ArchivedAt = &now
	return p, nil
}

// normalize checks and cleans a project's editable fields.
func (s *Service) normalize(ctx context.Context, by identity.Actor, p *Project) error {
	if utf8.RuneCountInString(p.Description) > MaxDescription {
		return ErrDescriptionLong
	}
	if p.MergeStyle == "" {
		p.MergeStyle = "merge"
	}
	if !oneOf(MergeStyles, p.MergeStyle) {
		return ErrMergeStyle
	}
	types := []string{}
	for _, t := range p.Types {
		t = strings.ToLower(strings.TrimSpace(t))
		if !oneOf(Types, t) {
			return ErrTypeInvalid
		}
		if !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	p.Types = types
	cmds := map[string]string{}
	for k, v := range p.Commands {
		v = strings.TrimSpace(v)
		if !oneOf(CommandNames, k) || utf8.RuneCountInString(v) > MaxCommand {
			return ErrCommandInvalid
		}
		if v != "" {
			cmds[k] = v
		}
	}
	p.Commands = cmds
	if len(p.TestCommands) > MaxTestCommands {
		return ErrTooMany
	}
	tcs := []TestCommand{}
	for _, tc := range p.TestCommands {
		tc.Command = strings.TrimSpace(tc.Command)
		if !oneOf(TestLevels, tc.Level) || !oneOf(TestFormats, tc.Format) || tc.Command == "" || utf8.RuneCountInString(tc.Command) > MaxCommand {
			return ErrTestCommandBad
		}
		tcs = append(tcs, tc)
	}
	p.TestCommands = tcs
	if len(p.Repos) > MaxRepos {
		return ErrTooMany
	}
	repos := []Repo{}
	seen := map[string]bool{}
	for _, r := range p.Repos {
		r.URL, r.DefaultBranch = strings.TrimSpace(r.URL), strings.TrimSpace(r.DefaultBranch)
		if r.DefaultBranch == "" {
			r.DefaultBranch = "main"
		}
		if r.URL == "" || utf8.RuneCountInString(r.URL) > 500 || utf8.RuneCountInString(r.DefaultBranch) > 200 || !oneOf(Providers, r.Provider) || seen[r.URL] {
			return ErrRepoInvalid
		}
		seen[r.URL] = true
		r.ID = s.IDs.New()
		repos = append(repos, r)
	}
	p.Repos = repos
	if p.ChannelID != nil {
		ch, err := s.Channels.ChannelByID(ctx, *p.ChannelID)
		if err != nil || ch.WorkspaceID != by.WorkspaceID {
			return ErrChannelNotFound
		}
	}
	return nil
}

// Rules returns a version of the project's rules (0: the latest), with
// only the sections asked for (by key or title; all without).
func (s *Service) Rules(ctx context.Context, by identity.Actor, projectID ids.ID, version int, sections []string) (RulesVersion, error) {
	if _, err := s.Get(ctx, by, projectID); err != nil {
		return RulesVersion{}, err
	}
	var v RulesVersion
	var err error
	if version > 0 {
		v, err = s.Store.GetRulesVersion(ctx, by.WorkspaceID, projectID, version)
	} else {
		v, err = s.Store.LatestRulesVersion(ctx, by.WorkspaceID, projectID)
	}
	if errors.Is(err, db.ErrNotFound) {
		return RulesVersion{}, ErrVersionNotFound
	}
	if err != nil {
		return RulesVersion{}, err
	}
	v.Sections = v.Select(sections)
	return v, nil
}

// RulesVersions lists the saved versions, newest first (with their
// sections, so the web app can show a diff between any two).
func (s *Service) RulesVersions(ctx context.Context, by identity.Actor, projectID ids.ID) ([]RulesVersion, error) {
	if _, err := s.Get(ctx, by, projectID); err != nil {
		return nil, err
	}
	return s.Store.ListRulesVersions(ctx, by.WorkspaceID, projectID, MaxListVersions)
}

// ErrStaleVersion: the rules were saved by someone else since the editor
// loaded them (base_version is not the latest).
var ErrStaleVersion = errors.New("the rules changed since you loaded them; reload and merge your edits")

// SaveRules stores a new version of the project's rules. baseVersion is
// the version the editor started from (0: none yet); a newer version in
// between is refused, so an edit never silently drops another one.
func (s *Service) SaveRules(ctx context.Context, by identity.Actor, projectID ids.ID, sections []Section, note string, baseVersion *int) (RulesVersion, error) {
	if err := s.mayChange(by); err != nil {
		return RulesVersion{}, err
	}
	p, err := s.Get(ctx, by, projectID)
	if err != nil {
		return RulesVersion{}, err
	}
	if p.ArchivedAt != nil {
		return RulesVersion{}, ErrArchived
	}
	clean, err := cleanSections(sections)
	if err != nil {
		return RulesVersion{}, err
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > MaxNote {
		return RulesVersion{}, ErrNoteTooLong
	}
	var v RulesVersion
	err = s.change(ctx, by, EventRulesSaved, projectID, func(ctx context.Context) (Changed, error) {
		latest := 0
		cur, err := s.Store.LatestRulesVersion(ctx, by.WorkspaceID, projectID)
		switch {
		case err == nil:
			latest = cur.Version
		case !errors.Is(err, db.ErrNotFound):
			return Changed{}, err
		}
		if baseVersion != nil && *baseVersion != latest {
			return Changed{}, ErrStaleVersion
		}
		v = RulesVersion{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, ProjectID: projectID, Version: latest + 1,
			Sections: clean, Note: note, AuthorID: by.ID, CreatedAt: s.Clock.Now()}
		if err := s.Store.InsertRulesVersion(ctx, v); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return Changed{}, ErrStaleVersion
			}
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, Version: v.Version}, nil
	})
	if err != nil {
		return RulesVersion{}, err
	}
	return v, nil
}

func cleanSections(in []Section) ([]Section, error) {
	if len(in) > MaxSections {
		return nil, ErrTooMany
	}
	out := make([]Section, 0, len(in))
	keys := map[string]bool{}
	hasBody := false
	for _, sec := range in {
		sec.Key, sec.Title = strings.TrimSpace(sec.Key), strings.TrimSpace(sec.Title)
		sec.Body = strings.TrimRight(sec.Body, " \t\r\n")
		if !sectionKeyRe.MatchString(sec.Key) || sec.Title == "" || utf8.RuneCountInString(sec.Title) > MaxSectionTitle ||
			utf8.RuneCountInString(sec.Body) > MaxSectionBody {
			return nil, ErrSectionInvalid
		}
		if keys[sec.Key] {
			return nil, ErrSectionDuplicate
		}
		keys[sec.Key] = true
		if strings.TrimSpace(sec.Body) != "" {
			hasBody = true
		}
		out = append(out, sec)
	}
	if !hasBody {
		return nil, ErrRulesEmpty
	}
	return out, nil
}

// Locations lists the machines' checkouts of the project.
func (s *Service) Locations(ctx context.Context, by identity.Actor, projectID ids.ID) ([]Location, error) {
	if _, err := s.Get(ctx, by, projectID); err != nil {
		return nil, err
	}
	return s.Store.ListLocations(ctx, by.WorkspaceID, projectID)
}

// MaxHostLocations caps one machine's report.
const MaxHostLocations = 500

// LocationInput is one checkout a guard found on its machine.
type LocationInput struct {
	ProjectID ids.ID
	Path      string
}

// HostProjects lists the workspace's active projects for a guard (host
// token: the machine's workspace, no actor), so it can match its
// checkouts by repository URL.
func (s *Service) HostProjects(ctx context.Context, h hosts.Host) ([]Project, error) {
	return s.Store.List(ctx, h.WorkspaceID, false)
}

// TestSetup returns an active project's test command for a level and the
// machines with a checkout of it (a requested test run, docs/27 §10.5).
// It runs for the test-runs module with the workspace already checked;
// an unknown or archived project is db.ErrNotFound, a level without a
// command gives an empty command.
func (s *Service) TestSetup(ctx context.Context, workspaceID, projectID ids.ID, level string) (TestCommand, []ids.ID, error) {
	p, err := s.Store.Get(ctx, workspaceID, projectID)
	if err != nil {
		return TestCommand{}, nil, err
	}
	if p.ArchivedAt != nil {
		return TestCommand{}, nil, db.ErrNotFound
	}
	var cmd TestCommand
	for _, c := range p.TestCommands {
		if c.Level == level {
			cmd = c
			break
		}
	}
	locs, err := s.Store.ListLocations(ctx, workspaceID, projectID)
	if err != nil {
		return TestCommand{}, nil, err
	}
	hostIDs := make([]ids.ID, 0, len(locs))
	for _, l := range locs {
		hostIDs = append(hostIDs, l.HostID)
	}
	return cmd, hostIDs, nil
}

// ReportLocations replaces the machine's checkouts with the reported ones:
// new ones are added, the others refreshed, the ones no longer reported
// removed. Unknown and archived projects are skipped (a project archived
// while the guard was scanning is no error). Each project whose set of
// checkouts on this machine changed gets a project.locations_changed event.
func (s *Service) ReportLocations(ctx context.Context, h hosts.Host, in []LocationInput) error {
	if len(in) > MaxHostLocations {
		return ErrTooMany
	}
	for _, l := range in {
		if !strings.HasPrefix(l.Path, "/") || len(l.Path) > 1000 || !utf8.ValidString(l.Path) || strings.ContainsRune(l.Path, 0) {
			return ErrLocationBad
		}
	}
	active, err := s.Store.List(ctx, h.WorkspaceID, false)
	if err != nil {
		return err
	}
	names := make(map[ids.ID]string, len(active))
	for _, p := range active {
		names[p.ID] = p.Name
	}
	type key struct {
		project ids.ID
		path    string
	}
	want := map[key]bool{}
	for _, l := range in {
		if _, ok := names[l.ProjectID]; ok {
			want[key{l.ProjectID, l.Path}] = true
		}
	}
	now := s.Clock.Now()
	var seqs []int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		seqs = seqs[:0]
		old, err := s.Store.ListHostLocations(ctx, h.WorkspaceID, h.ID)
		if err != nil {
			return err
		}
		changed := map[ids.ID]bool{}
		had := map[key]bool{}
		for _, l := range old {
			k := key{l.ProjectID, l.Path}
			had[k] = true
			if !want[k] {
				if err := s.Store.DeleteLocation(ctx, h.WorkspaceID, l.ID); err != nil {
					return err
				}
				changed[l.ProjectID] = true
			}
		}
		for k := range want {
			if !had[k] {
				changed[k.project] = true
			}
			l := Location{ID: s.IDs.New(), WorkspaceID: h.WorkspaceID, ProjectID: k.project, HostID: h.ID, Path: k.path, ReportedAt: now}
			if err := s.Store.UpsertLocation(ctx, l); err != nil {
				return err
			}
		}
		if s.Events == nil {
			return nil
		}
		projectIDs := make([]ids.ID, 0, len(changed))
		for id := range changed {
			projectIDs = append(projectIDs, id)
		}
		slices.SortFunc(projectIDs, func(a, b ids.ID) int { return strings.Compare(a.String(), b.String()) })
		for _, id := range projectIDs {
			ev, err := eventlog.NewEvent(s.IDs.New(), h.WorkspaceID, EventLocationsChanged, ids.Nil, ids.Nil, "project", id,
				Changed{ProjectID: id.String(), Name: names[id], ObjectID: h.ID.String()}, now)
			if err != nil {
				return err
			}
			if err := s.Events.Append(ctx, &ev); err != nil {
				return err
			}
			seqs = append(seqs, ev.Seq)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.Bus != nil {
		for _, seq := range seqs {
			s.Bus.Notify(seq)
		}
	}
	return nil
}

// EnvironmentInput creates or replaces an environment.
type EnvironmentInput struct {
	Name        string
	Kind        string
	Production  bool
	HostID      *ids.ID
	Ref         string
	URL         string
	Approval    string
	Lease       string
	TTLMinutes  int
	SecretNames []string
}

func (s *Service) checkEnvironment(ctx context.Context, by identity.Actor, in *EnvironmentInput) error {
	in.Name, in.Ref, in.URL, in.Lease = strings.TrimSpace(in.Name), strings.TrimSpace(in.Ref), strings.TrimSpace(in.URL), strings.TrimSpace(in.Lease)
	if in.Approval == "" {
		in.Approval = "first" // once per plan and environment (17/10, Norbi 2026-12-12)
	}
	if in.SecretNames == nil {
		in.SecretNames = []string{}
	}
	if !ValidName(in.Name) || !oneOf(EnvironmentKinds, in.Kind) || !oneOf(Approvals, in.Approval) ||
		utf8.RuneCountInString(in.Ref) > 500 || utf8.RuneCountInString(in.URL) > 500 || utf8.RuneCountInString(in.Lease) > 100 ||
		in.TTLMinutes < 0 || in.TTLMinutes > 60*24*30 || !validSecretNames(in.SecretNames) {
		return ErrEnvironmentBad
	}
	// A production environment is deployed by a person only (docs/27 10.3).
	if in.Production {
		in.Approval = "human_only"
	}
	if in.HostID != nil {
		h, err := s.Hosts.HostByID(ctx, *in.HostID)
		if err != nil || h.WorkspaceID != by.WorkspaceID {
			return ErrHostNotFound
		}
	}
	return nil
}

// Environments lists the project's environments by name.
func (s *Service) Environments(ctx context.Context, by identity.Actor, projectID ids.ID) ([]Environment, error) {
	if _, err := s.Get(ctx, by, projectID); err != nil {
		return nil, err
	}
	return s.Store.ListEnvironments(ctx, by.WorkspaceID, projectID)
}

// AddEnvironment adds an environment to the project.
func (s *Service) AddEnvironment(ctx context.Context, by identity.Actor, projectID ids.ID, in EnvironmentInput) (Environment, error) {
	p, err := s.changeable(ctx, by, projectID)
	if err != nil {
		return Environment{}, err
	}
	if err := s.checkEnvironment(ctx, by, &in); err != nil {
		return Environment{}, err
	}
	now := s.Clock.Now()
	e := Environment{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, ProjectID: projectID, Name: in.Name, Kind: in.Kind,
		Production: in.Production, HostID: in.HostID, Ref: in.Ref, URL: in.URL, Approval: in.Approval, Lease: in.Lease,
		TTLMinutes: in.TTLMinutes, SecretNames: in.SecretNames, CreatedAt: now, UpdatedAt: now}
	err = s.change(ctx, by, EventEnvironmentSaved, projectID, func(ctx context.Context) (Changed, error) {
		if err := s.Store.InsertEnvironment(ctx, e); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return Changed{}, ErrEnvironmentTaken
			}
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, ObjectID: e.ID.String()}, nil
	})
	if err != nil {
		return Environment{}, err
	}
	return e, nil
}

// UpdateEnvironment replaces an environment's settings.
func (s *Service) UpdateEnvironment(ctx context.Context, by identity.Actor, projectID, envID ids.ID, in EnvironmentInput) (Environment, error) {
	p, err := s.changeable(ctx, by, projectID)
	if err != nil {
		return Environment{}, err
	}
	e, err := s.Store.GetEnvironment(ctx, by.WorkspaceID, projectID, envID)
	if errors.Is(err, db.ErrNotFound) {
		return Environment{}, ErrEnvironmentAbsent
	}
	if err != nil {
		return Environment{}, err
	}
	if err := s.checkEnvironment(ctx, by, &in); err != nil {
		return Environment{}, err
	}
	e.Name, e.Kind, e.Production, e.HostID, e.Ref, e.URL = in.Name, in.Kind, in.Production, in.HostID, in.Ref, in.URL
	e.Approval, e.Lease, e.TTLMinutes, e.SecretNames, e.UpdatedAt = in.Approval, in.Lease, in.TTLMinutes, in.SecretNames, s.Clock.Now()
	err = s.change(ctx, by, EventEnvironmentSaved, projectID, func(ctx context.Context) (Changed, error) {
		if err := s.Store.UpdateEnvironment(ctx, e); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return Changed{}, ErrEnvironmentTaken
			}
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, ObjectID: e.ID.String()}, nil
	})
	if err != nil {
		return Environment{}, err
	}
	return e, nil
}

// DeleteEnvironment removes an environment (a setting, not a record: the
// deploys made into it keep their own log, part 13).
func (s *Service) DeleteEnvironment(ctx context.Context, by identity.Actor, projectID, envID ids.ID) error {
	p, err := s.changeable(ctx, by, projectID)
	if err != nil {
		return err
	}
	return s.change(ctx, by, EventEnvironmentDeleted, projectID, func(ctx context.Context) (Changed, error) {
		if err := s.Store.DeleteEnvironment(ctx, by.WorkspaceID, projectID, envID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return Changed{}, ErrEnvironmentAbsent
			}
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, ObjectID: envID.String()}, nil
	})
}

// TestSuites lists the project's test suites.
func (s *Service) TestSuites(ctx context.Context, by identity.Actor, projectID ids.ID) ([]TestSuite, error) {
	if _, err := s.Get(ctx, by, projectID); err != nil {
		return nil, err
	}
	return s.Store.ListTestSuites(ctx, by.WorkspaceID, projectID)
}

// AddTestSuite adds a test suite to the project.
func (s *Service) AddTestSuite(ctx context.Context, by identity.Actor, projectID ids.ID, kind, path, command string) (TestSuite, error) {
	p, err := s.changeable(ctx, by, projectID)
	if err != nil {
		return TestSuite{}, err
	}
	path, command = strings.TrimSpace(path), strings.TrimSpace(command)
	if !oneOf(TestSuiteKinds, kind) || path == "" || utf8.RuneCountInString(path) > 500 || utf8.RuneCountInString(command) > MaxCommand {
		return TestSuite{}, ErrTestSuiteBad
	}
	ts := TestSuite{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, ProjectID: projectID, Kind: kind, Path: path, Command: command,
		CreatedAt: s.Clock.Now()}
	err = s.change(ctx, by, EventTestSuiteSaved, projectID, func(ctx context.Context) (Changed, error) {
		if err := s.Store.InsertTestSuite(ctx, ts); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return Changed{}, ErrTestSuiteTaken
			}
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, ObjectID: ts.ID.String()}, nil
	})
	if err != nil {
		return TestSuite{}, err
	}
	return ts, nil
}

// DeleteTestSuite removes a test suite.
func (s *Service) DeleteTestSuite(ctx context.Context, by identity.Actor, projectID, suiteID ids.ID) error {
	p, err := s.changeable(ctx, by, projectID)
	if err != nil {
		return err
	}
	return s.change(ctx, by, EventTestSuiteDeleted, projectID, func(ctx context.Context) (Changed, error) {
		if err := s.Store.DeleteTestSuite(ctx, by.WorkspaceID, projectID, suiteID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return Changed{}, ErrTestSuiteAbsent
			}
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, ObjectID: suiteID.String()}, nil
	})
}

// changeable returns the project when the actor may change it.
func (s *Service) changeable(ctx context.Context, by identity.Actor, projectID ids.ID) (Project, error) {
	if err := s.mayChange(by); err != nil {
		return Project{}, err
	}
	p, err := s.Get(ctx, by, projectID)
	if err != nil {
		return Project{}, err
	}
	if p.ArchivedAt != nil {
		return Project{}, ErrArchived
	}
	return p, nil
}

// change runs write in a transaction and appends the project event it
// returns in the same transaction (the outbox), then wakes the listeners.
func (s *Service) change(ctx context.Context, by identity.Actor, typ string, projectID ids.ID, write func(ctx context.Context) (Changed, error)) error {
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		payload, err := write(ctx)
		if err != nil || s.Events == nil {
			return err
		}
		ev, err := eventlog.NewEvent(s.IDs.New(), by.WorkspaceID, typ, by.ID, ids.Nil, "project", projectID, payload, s.Clock.Now())
		if err != nil {
			return err
		}
		if err := s.Events.Append(ctx, &ev); err != nil {
			return err
		}
		seq = ev.Seq
		return nil
	})
	if err == nil && seq != 0 && s.Bus != nil {
		s.Bus.Notify(seq)
	}
	return err
}
