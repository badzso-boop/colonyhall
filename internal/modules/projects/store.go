// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package projects

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
)

// Store persists projects. Missing rows are db.ErrNotFound, a duplicate
// name db.ErrConflict.
type Store interface {
	// Insert stores a new project with its repositories.
	Insert(ctx context.Context, p Project) error
	// Update rewrites a project's editable fields and replaces its
	// repositories.
	Update(ctx context.Context, p Project) error
	// Archive marks a project archived.
	Archive(ctx context.Context, workspaceID, id ids.ID, at time.Time) error
	Get(ctx context.Context, workspaceID, id ids.ID) (Project, error)
	GetByName(ctx context.Context, workspaceID ids.ID, name string) (Project, error)
	// List returns the workspace's projects by name; archived ones only
	// with withArchived.
	List(ctx context.Context, workspaceID ids.ID, withArchived bool) ([]Project, error)

	// InsertRulesVersion appends a rules version (append-only).
	InsertRulesVersion(ctx context.Context, v RulesVersion) error
	// LatestRulesVersion is db.ErrNotFound while the project has no rules.
	LatestRulesVersion(ctx context.Context, workspaceID, projectID ids.ID) (RulesVersion, error)
	GetRulesVersion(ctx context.Context, workspaceID, projectID ids.ID, version int) (RulesVersion, error)
	// ListRulesVersions returns the newest versions first, at most limit.
	ListRulesVersions(ctx context.Context, workspaceID, projectID ids.ID, limit int) ([]RulesVersion, error)

	// UpsertLocation stores a machine's checkout (same project, machine
	// and path: the report time is refreshed).
	UpsertLocation(ctx context.Context, l Location) error
	ListLocations(ctx context.Context, workspaceID, projectID ids.ID) ([]Location, error)
	// ListHostLocations returns one machine's checkouts of every project.
	ListHostLocations(ctx context.Context, workspaceID, hostID ids.ID) ([]Location, error)
	// DeleteLocation removes a checkout the machine no longer reports.
	DeleteLocation(ctx context.Context, workspaceID, id ids.ID) error

	InsertEnvironment(ctx context.Context, e Environment) error
	UpdateEnvironment(ctx context.Context, e Environment) error
	DeleteEnvironment(ctx context.Context, workspaceID, projectID, id ids.ID) error
	GetEnvironment(ctx context.Context, workspaceID, projectID, id ids.ID) (Environment, error)
	ListEnvironments(ctx context.Context, workspaceID, projectID ids.ID) ([]Environment, error)

	InsertTestSuite(ctx context.Context, s TestSuite) error
	DeleteTestSuite(ctx context.Context, workspaceID, projectID, id ids.ID) error
	ListTestSuites(ctx context.Context, workspaceID, projectID ids.ID) ([]TestSuite, error)
}
