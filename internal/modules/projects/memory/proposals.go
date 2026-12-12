// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package memory

import (
	"context"
	"slices"

	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

func cloneProposal(p projects.Proposal) projects.Proposal {
	p.Sources = slices.Clone(p.Sources)
	if p.Sources == nil {
		p.Sources = []string{}
	}
	return p
}

func (s *Store) InsertProposal(_ context.Context, p projects.Proposal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.proposals, func(o projects.Proposal) bool { return o.ID == p.ID }) {
		return db.ErrConflict
	}
	s.proposals = append(s.proposals, cloneProposal(p))
	return nil
}

func (s *Store) GetProposal(_ context.Context, workspaceID, projectID, id ids.ID) (projects.Proposal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.proposals {
		if p.WorkspaceID == workspaceID && p.ProjectID == projectID && p.ID == id {
			return cloneProposal(p), nil
		}
	}
	return projects.Proposal{}, db.ErrNotFound
}

func (s *Store) ListProposals(_ context.Context, workspaceID, projectID ids.ID, status string, limit int) ([]projects.Proposal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []projects.Proposal{}
	// Newest first: the slice is in insertion order.
	for i := len(s.proposals) - 1; i >= 0 && len(out) < limit; i-- {
		p := s.proposals[i]
		if p.WorkspaceID == workspaceID && p.ProjectID == projectID && (status == "" || p.Status == status) {
			out = append(out, cloneProposal(p))
		}
	}
	slices.SortStableFunc(out, func(a, b projects.Proposal) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

func (s *Store) DecideProposal(_ context.Context, d projects.ProposalDecision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, p := range s.proposals {
		if p.WorkspaceID != d.WorkspaceID || p.ProjectID != d.ProjectID || p.ID != d.ID {
			continue
		}
		if p.Status != projects.ProposalOpen {
			return db.ErrConflict
		}
		by, at := d.DecidedBy, d.DecidedAt
		p.Status, p.DecidedBy, p.DecidedAt, p.DecisionNote, p.AcceptedVersion = d.Status, &by, &at, d.Note, d.AcceptedVersion
		s.proposals[i] = p
		return nil
	}
	return db.ErrConflict
}

func (s *Store) OpenProposalIDs(_ context.Context, workspaceID, projectID ids.ID, key string) ([]ids.ID, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []ids.ID
	for _, p := range s.proposals {
		if p.WorkspaceID == workspaceID && p.ProjectID == projectID && p.Key == key && p.Status == projects.ProposalOpen {
			out = append(out, p.ID)
		}
	}
	return out, nil
}
