// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package projects

import (
	"errors"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/platform/ids"
)

// Rules proposals (part 15, the rules steward: docs/27 6.2). A proposal
// changes one section of the rules against the version it was written for;
// nothing changes until a human accepts it.

// Proposal states.
const (
	ProposalOpen       = "open"
	ProposalAccepted   = "accepted"
	ProposalRejected   = "rejected"
	ProposalSuperseded = "superseded"
)

// Proposal kinds: a change asked for in conversation, or a section
// summarized from the repository's own rule files.
const (
	ProposalEdit   = "edit"
	ProposalImport = "import"
)

// ProposalStatuses and ProposalKinds list the valid values.
var (
	ProposalStatuses = []string{ProposalOpen, ProposalAccepted, ProposalRejected, ProposalSuperseded}
	ProposalKinds    = []string{ProposalEdit, ProposalImport}
)

// Proposal limits.
const (
	MaxSummary         = 300
	MaxSources         = 20
	MaxSource          = 500
	MaxListProposals   = 200
	MaxDecisionNote    = 300
	acceptedNotePrefix = "Proposal: "
)

// Proposal errors.
var (
	ErrProposalNotFound = errors.New("rules proposal not found")
	ErrProposalBad      = errors.New("a proposal needs a section key (lowercase letters, digits, underscores), a body of at most 20000 characters unless it removes the section, a summary of at most 300 characters and at most 20 sources of at most 500 characters each")
	ErrProposalNoChange = errors.New("the proposal does not change the section")
	ErrProposalAbsent   = errors.New("the section to remove is not in the rules")
	ErrProposalDecided  = errors.New("the proposal is no longer open")
	ErrProposalStale    = errors.New("the section changed since the proposal was written; ask for a new proposal")
	ErrDecisionNoteLong = errors.New("the decision note must be at most 300 characters")
)

// Proposal is a proposed change to one section of a project's rules.
type Proposal struct {
	ID          ids.ID
	WorkspaceID ids.ID
	ProjectID   ids.ID
	// BaseVersion is the rules version the proposal was written against
	// (0: the project had no rules yet).
	BaseVersion int
	Key         string
	Title       string
	Body        string
	// Remove: the proposal deletes the section (Title and Body are empty).
	Remove bool
	// BaseTitle and BaseBody are the section in BaseVersion ("" when it
	// was not there): the left side of the diff, and the check on accept.
	BaseTitle string
	BaseBody  string
	Summary   string
	// Sources are the repository files an import summarizes (e.g.
	// CLAUDE.md, migrations/RULES.md), so the section links its origin.
	Sources         []string
	Kind            string
	Status          string
	AuthorID        ids.ID
	CreatedAt       time.Time
	DecidedBy       *ids.ID
	DecidedAt       *time.Time
	DecisionNote    string
	AcceptedVersion int
}

// ProposalInput is a proposal before it is checked against the rules.
type ProposalInput struct {
	Key     string
	Title   string
	Body    string
	Remove  bool
	Summary string
	Sources []string
	Kind    string
}

// ProposalDecision closes an open proposal.
type ProposalDecision struct {
	WorkspaceID     ids.ID
	ProjectID       ids.ID
	ID              ids.ID
	Status          string
	DecidedBy       ids.ID
	DecidedAt       time.Time
	Note            string
	AcceptedVersion int
}

// section returns the section with key in sections.
func section(sections []Section, key string) (Section, bool) {
	i := slices.IndexFunc(sections, func(s Section) bool { return s.Key == key })
	if i < 0 {
		return Section{}, false
	}
	return sections[i], true
}

// recommendedTitle is the English title docs/27 6.2 gives a section key.
func recommendedTitle(key string) string {
	if s, ok := section(RecommendedSections, key); ok {
		return s.Title
	}
	return ""
}

// recommendedIndex is the key's place in RecommendedSections (-1: custom).
func recommendedIndex(key string) int {
	return slices.IndexFunc(RecommendedSections, func(s Section) bool { return s.Key == key })
}

// Apply returns sections with the proposal applied: the section replaced or
// removed in place, or a new one added; a new recommended section goes
// before the first later recommended one, a custom one at the end.
func (p Proposal) Apply(sections []Section) []Section {
	out := slices.Clone(sections)
	i := slices.IndexFunc(out, func(s Section) bool { return s.Key == p.Key })
	switch {
	case p.Remove:
		if i >= 0 {
			out = slices.Delete(out, i, i+1)
		}
		return out
	case i >= 0:
		out[i] = Section{Key: p.Key, Title: p.Title, Body: p.Body}
		return out
	}
	added := Section{Key: p.Key, Title: p.Title, Body: p.Body}
	if at := recommendedIndex(p.Key); at >= 0 {
		for j, s := range out {
			if k := recommendedIndex(s.Key); k > at {
				return slices.Insert(out, j, added)
			}
		}
	}
	return append(out, added)
}

// matchesBase reports whether the section in cur is still the one the
// proposal was written against (absent when BaseTitle is empty: a saved
// section always has a title).
func (p Proposal) matchesBase(cur []Section) bool {
	s, ok := section(cur, p.Key)
	if p.BaseTitle == "" {
		return !ok
	}
	return ok && s.Title == p.BaseTitle && s.Body == p.BaseBody
}

// acceptedNote is the version note of an accepted proposal.
func acceptedNote(p Proposal, note string) string {
	if note = strings.TrimSpace(note); note != "" {
		return truncate(note, MaxNote)
	}
	text := p.Summary
	if text == "" {
		text = p.Key
	}
	return truncate(acceptedNotePrefix+text, MaxNote)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
