// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package projects keeps projects as server objects (the Focus plan, part 1:
// docs/27-fokusz-agent-hierarchia-terv.md 6 and 13.2): a project's
// repositories, the machines that have a checkout of it, its commands and
// its versioned, sectioned rules, plus the deploy environments and test
// suites the later Focus parts use.
package projects

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/platform/ids"
)

// Validation and domain errors.
var (
	ErrNotFound          = errors.New("project not found")
	ErrForbidden         = errors.New("only an admin may change projects")
	ErrNameInvalid       = errors.New("project name must be 1-63 lowercase letters, digits or hyphens, starting with a letter or digit")
	ErrNameTaken         = errors.New("a project with this name already exists")
	ErrDescriptionLong   = errors.New("project description must be at most 500 characters")
	ErrMergeStyle        = errors.New("merge style must be merge or squash")
	ErrTypeInvalid       = errors.New("unknown project type")
	ErrCommandInvalid    = errors.New("unknown command name, or a command longer than 500 characters")
	ErrTestCommandBad    = errors.New("a test command needs a known level, a command of at most 500 characters and a known output format")
	ErrRepoInvalid       = errors.New("a repository needs a URL (at most 500 characters), a branch and a known provider")
	ErrTooMany           = errors.New("too many items")
	ErrArchived          = errors.New("the project is archived")
	ErrRulesEmpty        = errors.New("the rules need at least one section with a body")
	ErrSectionInvalid    = errors.New("a section needs a key (lowercase letters, digits, underscores), a title and at most 20000 characters of body")
	ErrSectionDuplicate  = errors.New("two sections have the same key")
	ErrNoteTooLong       = errors.New("the version note must be at most 300 characters")
	ErrVersionNotFound   = errors.New("rules version not found")
	ErrEnvironmentBad    = errors.New("invalid environment")
	ErrEnvironmentTaken  = errors.New("the project already has an environment with this name")
	ErrEnvironmentAbsent = errors.New("environment not found")
	ErrTestSuiteBad      = errors.New("a test suite needs a known kind, a path in the repository (at most 500 characters) and a command of at most 500 characters")
	ErrTestSuiteTaken    = errors.New("the project already has this test suite")
	ErrTestSuiteAbsent   = errors.New("test suite not found")
	ErrHostNotFound      = errors.New("machine not found")
	ErrChannelNotFound   = errors.New("channel not found")
	ErrLocationBad       = errors.New("a checkout needs an absolute path of at most 1000 characters")
)

// Limits.
const (
	MaxDescription  = 500
	MaxCommand      = 500
	MaxRepos        = 20
	MaxTestCommands = 20
	MaxSections     = 40
	MaxSectionBody  = 20000
	MaxSectionTitle = 200
	MaxNote         = 300
	MaxSecretNames  = 50
	MaxListVersions = 200
)

// Types a project can have (several at once); the test suites come from them
// (docs/27 10.2).
var Types = []string{"web", "api", "cli", "library", "mobile", "desktop", "other"}

// CommandNames are the commands a project may name (docs/27 6.1).
var CommandNames = []string{"ci_quick", "ci", "test", "lint", "build", "dev"}

// TestLevels and TestFormats describe a test command: the level it runs at
// and the output format the guard parses (part 10, docs/27 10.5).
var (
	TestLevels  = []string{"unit", "integration", "e2e"}
	TestFormats = []string{"go-json", "junit", "jest-json", "playwright-json", "bruno-json", "raw"}
)

// Providers of a repository.
var Providers = []string{"github", "gitea", "other"}

// Environment kinds and approval modes (docs/27 10.3).
var (
	EnvironmentKinds = []string{"preview", "compose-remote", "script", "static"}
	Approvals        = []string{"none", "first", "always", "human_only"}
	MergeStyles      = []string{"merge", "squash"}
	TestSuiteKinds   = []string{"unit", "api", "web", "cli", "e2e", "other"}
)

// RecommendedSections are the sections docs/27 6.2 suggests, in order; the
// rules editor offers them, but any key is accepted.
var RecommendedSections = []Section{
	{Key: "architecture", Title: "Architecture and layers"},
	{Key: "naming", Title: "Naming"},
	{Key: "testing", Title: "Writing tests"},
	{Key: "api_contract", Title: "DTOs and API contract"},
	{Key: "clean_code", Title: "Clean code"},
	{Key: "migrations", Title: "Database migrations"},
	{Key: "errors_logging", Title: "Errors and logging"},
	{Key: "security", Title: "Security"},
	{Key: "git", Title: "Git"},
	{Key: "definition_of_done", Title: "Definition of done"},
	{Key: "review_checklist", Title: "Review checklist"},
	{Key: "testing_guide", Title: "Testing guide"},
	{Key: "documentation", Title: "Documentation"},
}

var (
	nameRe       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	sectionKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	secretNameRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,99}$`)
)

// Project is a project of the workspace.
type Project struct {
	ID           ids.ID
	WorkspaceID  ids.ID
	Name         string
	Description  string
	Types        []string
	Commands     map[string]string
	TestCommands []TestCommand
	ChannelID    *ids.ID
	Repos        []Repo
	// MergeStyle is how the server merges an item's pull request into the
	// plan branch (docs/27 13.10): merge (a merge commit) or squash.
	MergeStyle string
	CreatedBy  ids.ID
	CreatedAt  time.Time
	UpdatedAt  time.Time
	ArchivedAt *time.Time
}

// TestCommand runs the tests of one level and names its output format.
type TestCommand struct {
	Level   string `json:"level"`
	Command string `json:"command"`
	Format  string `json:"format"`
}

// Repo is one repository of a project.
type Repo struct {
	// ID is the row's own id (repositories are replaced as a whole).
	ID            ids.ID
	URL           string
	DefaultBranch string
	Provider      string
}

// Location is a machine's checkout of the project.
type Location struct {
	ID          ids.ID
	WorkspaceID ids.ID
	ProjectID   ids.ID
	HostID      ids.ID
	Path        string
	ReportedAt  time.Time
}

// Section is one section of a project's rules.
type Section struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// RulesVersion is one saved version of a project's rules; never changed.
type RulesVersion struct {
	ID          ids.ID
	WorkspaceID ids.ID
	ProjectID   ids.ID
	Version     int
	Sections    []Section
	Note        string
	AuthorID    ids.ID
	CreatedAt   time.Time
}

// Select returns the sections whose key or title matches one of keys
// (case-insensitive), in the document's order; all of them without keys.
func (v RulesVersion) Select(keys []string) []Section {
	if len(keys) == 0 {
		return v.Sections
	}
	var out []Section
	for _, s := range v.Sections {
		for _, k := range keys {
			k = strings.TrimSpace(k)
			if strings.EqualFold(k, s.Key) || strings.EqualFold(k, s.Title) {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

// Environment is a place the project may be deployed to (docs/27 10.3).
type Environment struct {
	ID          ids.ID
	WorkspaceID ids.ID
	ProjectID   ids.ID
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
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TestSuite is a test suite in the project's repository (docs/27 10.2).
type TestSuite struct {
	ID          ids.ID
	WorkspaceID ids.ID
	ProjectID   ids.ID
	Kind        string
	Path        string
	Command     string
	CreatedAt   time.Time
}

// ValidName reports whether name is a valid project or environment name.
func ValidName(name string) bool { return nameRe.MatchString(name) }

func validSecretNames(names []string) bool {
	if len(names) > MaxSecretNames {
		return false
	}
	for _, n := range names {
		if !secretNameRe.MatchString(n) {
			return false
		}
	}
	return true
}

func oneOf(list []string, v string) bool { return slices.Contains(list, v) }
