// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// ProposeRules records a proposed change to one section of the project's
// rules, against the latest version. Anyone in the workspace may propose
// (the rules steward through MCP); nothing changes until an admin accepts.
// An older open proposal of the same section is superseded.
func (s *Service) ProposeRules(ctx context.Context, by identity.Actor, projectID ids.ID, in ProposalInput) (Proposal, error) {
	if by.Halted {
		return Proposal{}, identity.ErrHalted
	}
	p, err := s.Get(ctx, by, projectID)
	if err != nil {
		return Proposal{}, err
	}
	if p.ArchivedAt != nil {
		return Proposal{}, ErrArchived
	}
	in, err = cleanProposal(in)
	if err != nil {
		return Proposal{}, err
	}
	var out Proposal
	err = s.change(ctx, by, EventRulesProposed, projectID, func(ctx context.Context) (Changed, error) {
		base := RulesVersion{}
		cur, err := s.Store.LatestRulesVersion(ctx, by.WorkspaceID, projectID)
		switch {
		case err == nil:
			base = cur
		case !errors.Is(err, db.ErrNotFound):
			return Changed{}, err
		}
		old, had := section(base.Sections, in.Key)
		title := in.Title
		switch {
		case in.Remove && !had:
			return Changed{}, ErrProposalAbsent
		case in.Remove:
			title = ""
		case title == "" && had:
			title = old.Title
		case title == "":
			title = recommendedTitle(in.Key)
		}
		if !in.Remove && title == "" {
			return Changed{}, ErrSectionInvalid
		}
		if !in.Remove && had && old.Title == title && old.Body == in.Body {
			return Changed{}, ErrProposalNoChange
		}
		out = Proposal{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, ProjectID: projectID, BaseVersion: base.Version,
			Key: in.Key, Title: title, Body: in.Body, Remove: in.Remove, BaseTitle: old.Title, BaseBody: old.Body,
			Summary: in.Summary, Sources: in.Sources, Kind: in.Kind, Status: ProposalOpen, AuthorID: by.ID, CreatedAt: s.Clock.Now()}
		if !in.Remove {
			// The section must be valid as saved: the same check as the editor.
			if _, err := cleanSections([]Section{{Key: out.Key, Title: out.Title, Body: out.Body}}); err != nil {
				return Changed{}, err
			}
		}
		open, err := s.Store.OpenProposalIDs(ctx, by.WorkspaceID, projectID, in.Key)
		if err != nil {
			return Changed{}, err
		}
		for _, id := range open {
			if err := s.Store.DecideProposal(ctx, ProposalDecision{WorkspaceID: by.WorkspaceID, ProjectID: projectID, ID: id,
				Status: ProposalSuperseded, DecidedBy: by.ID, DecidedAt: out.CreatedAt}); err != nil && !errors.Is(err, db.ErrConflict) {
				return Changed{}, err
			}
		}
		if err := s.Store.InsertProposal(ctx, out); err != nil {
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, ObjectID: out.ID.String(), Section: out.Key}, nil
	})
	if err != nil {
		return Proposal{}, err
	}
	return out, nil
}

func cleanProposal(in ProposalInput) (ProposalInput, error) {
	in.Key, in.Title, in.Summary = strings.TrimSpace(in.Key), strings.TrimSpace(in.Title), strings.TrimSpace(in.Summary)
	in.Body = strings.TrimRight(in.Body, " \t\r\n")
	if in.Kind == "" {
		in.Kind = ProposalEdit
	}
	if in.Remove {
		in.Title, in.Body = "", ""
	}
	if !sectionKeyRe.MatchString(in.Key) || !slices.Contains(ProposalKinds, in.Kind) ||
		utf8.RuneCountInString(in.Title) > MaxSectionTitle || utf8.RuneCountInString(in.Body) > MaxSectionBody ||
		utf8.RuneCountInString(in.Summary) > MaxSummary || len(in.Sources) > MaxSources {
		return in, ErrProposalBad
	}
	if !in.Remove && strings.TrimSpace(in.Body) == "" {
		return in, ErrProposalBad
	}
	sources := make([]string, 0, len(in.Sources))
	for _, src := range in.Sources {
		src = strings.TrimSpace(src)
		if src == "" || utf8.RuneCountInString(src) > MaxSource {
			return in, ErrProposalBad
		}
		if !slices.Contains(sources, src) {
			sources = append(sources, src)
		}
	}
	in.Sources = sources
	return in, nil
}

// Proposals lists the project's rules proposals, newest first; only those
// in status when it is given.
func (s *Service) Proposals(ctx context.Context, by identity.Actor, projectID ids.ID, status string) ([]Proposal, error) {
	if status != "" && !slices.Contains(ProposalStatuses, status) {
		return nil, ErrProposalBad
	}
	if _, err := s.Get(ctx, by, projectID); err != nil {
		return nil, err
	}
	return s.Store.ListProposals(ctx, by.WorkspaceID, projectID, status, MaxListProposals)
}

func (s *Service) openProposal(ctx context.Context, by identity.Actor, projectID, id ids.ID) (Proposal, error) {
	pr, err := s.Store.GetProposal(ctx, by.WorkspaceID, projectID, id)
	if errors.Is(err, db.ErrNotFound) {
		return Proposal{}, ErrProposalNotFound
	}
	if err != nil {
		return Proposal{}, err
	}
	if pr.Status != ProposalOpen {
		return Proposal{}, ErrProposalDecided
	}
	return pr, nil
}

// AcceptProposal applies an open proposal to the latest rules as a new
// version (admins only). It is refused when the section changed since the
// proposal was written (other sections may have changed). note, when given,
// is the version note instead of the proposal's summary.
func (s *Service) AcceptProposal(ctx context.Context, by identity.Actor, projectID, id ids.ID, note string) (Proposal, RulesVersion, error) {
	p, err := s.changeable(ctx, by, projectID)
	if err != nil {
		return Proposal{}, RulesVersion{}, err
	}
	if utf8.RuneCountInString(strings.TrimSpace(note)) > MaxNote {
		return Proposal{}, RulesVersion{}, ErrNoteTooLong
	}
	var pr Proposal
	var v RulesVersion
	err = s.change(ctx, by, EventRulesSaved, projectID, func(ctx context.Context) (Changed, error) {
		var err error
		if pr, err = s.openProposal(ctx, by, projectID, id); err != nil {
			return Changed{}, err
		}
		cur, err := s.Store.LatestRulesVersion(ctx, by.WorkspaceID, projectID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return Changed{}, err
		}
		if !pr.matchesBase(cur.Sections) {
			return Changed{}, ErrProposalStale
		}
		clean, err := cleanSections(pr.Apply(cur.Sections))
		if err != nil {
			return Changed{}, err
		}
		now := s.Clock.Now()
		v = RulesVersion{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, ProjectID: projectID, Version: cur.Version + 1,
			Sections: clean, Note: acceptedNote(pr, note), AuthorID: by.ID, CreatedAt: now}
		if err := s.Store.InsertRulesVersion(ctx, v); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return Changed{}, ErrStaleVersion
			}
			return Changed{}, err
		}
		if err := s.decide(ctx, &pr, ProposalAccepted, by.ID, now, strings.TrimSpace(note), v.Version); err != nil {
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, Version: v.Version, ObjectID: pr.ID.String(), Section: pr.Key}, nil
	})
	if err != nil {
		return Proposal{}, RulesVersion{}, err
	}
	return pr, v, nil
}

// RejectProposal closes an open proposal without changing the rules
// (admins only); note tells the steward why.
func (s *Service) RejectProposal(ctx context.Context, by identity.Actor, projectID, id ids.ID, note string) (Proposal, error) {
	p, err := s.changeable(ctx, by, projectID)
	if err != nil {
		return Proposal{}, err
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > MaxDecisionNote {
		return Proposal{}, ErrDecisionNoteLong
	}
	var pr Proposal
	err = s.change(ctx, by, EventRulesProposalDecided, projectID, func(ctx context.Context) (Changed, error) {
		var err error
		if pr, err = s.openProposal(ctx, by, projectID, id); err != nil {
			return Changed{}, err
		}
		if err := s.decide(ctx, &pr, ProposalRejected, by.ID, s.Clock.Now(), note, 0); err != nil {
			return Changed{}, err
		}
		return Changed{ProjectID: projectID.String(), Name: p.Name, ObjectID: pr.ID.String(), Section: pr.Key}, nil
	})
	if err != nil {
		return Proposal{}, err
	}
	s.noticeRejected(ctx, by, p, pr)
	return pr, nil
}

// noticeRejected tells the proposing agent (the steward) that a human
// rejected its proposal, with the note, so it can propose again. Best
// effort: the rejection stands either way, and project_rules_proposals
// shows it too.
func (s *Service) noticeRejected(ctx context.Context, by identity.Actor, p Project, pr Proposal) {
	if s.Notify == nil || pr.AuthorID == by.ID {
		return
	}
	body := fmt.Sprintf("@%s rejected your rules proposal for %s, section %q.", by.Handle, p.Name, pr.Key)
	if pr.DecisionNote != "" {
		body += " Note: " + pr.DecisionNote
	}
	body += " Read it with project_rules_proposals; propose again if the note asks for a change."
	_ = s.Notify(ctx, by, pr.AuthorID, body)
}

func (s *Service) decide(ctx context.Context, pr *Proposal, status string, by ids.ID, at time.Time, note string, version int) error {
	err := s.Store.DecideProposal(ctx, ProposalDecision{WorkspaceID: pr.WorkspaceID, ProjectID: pr.ProjectID, ID: pr.ID,
		Status: status, DecidedBy: by, DecidedAt: at, Note: truncate(note, MaxDecisionNote), AcceptedVersion: version})
	if errors.Is(err, db.ErrConflict) {
		return ErrProposalDecided
	}
	if err != nil {
		return err
	}
	pr.Status, pr.DecidedBy, pr.DecidedAt, pr.DecisionNote, pr.AcceptedVersion = status, &by, &at, truncate(note, MaxDecisionNote), version
	return nil
}
