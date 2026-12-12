// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package postgres

import (
	"context"

	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/projects/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

func toProposal(r sqlcgen.ProjectRulesProposal) projects.Proposal {
	p := projects.Proposal{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, BaseVersion: int(r.BaseVersion),
		Key: r.SectionKey, Title: r.Title, Body: r.Body, Remove: r.Remove, BaseTitle: r.BaseTitle, BaseBody: r.BaseBody,
		Summary: r.Summary, Sources: r.Sources, Kind: r.Kind, Status: r.Status, AuthorID: r.AuthorID, CreatedAt: r.CreatedAt,
		DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, DecisionNote: r.DecisionNote, AcceptedVersion: int(r.AcceptedVersion)}
	if p.Sources == nil {
		p.Sources = []string{}
	}
	return p
}

func (s *Store) InsertProposal(ctx context.Context, p projects.Proposal) error {
	sources := p.Sources
	if sources == nil {
		sources = []string{}
	}
	return db.Conflict(s.q(ctx).InsertProposal(ctx, sqlcgen.InsertProposalParams{ID: p.ID, WorkspaceID: p.WorkspaceID,
		ProjectID: p.ProjectID, BaseVersion: int32(p.BaseVersion), SectionKey: p.Key, Title: p.Title, Body: p.Body,
		Remove: p.Remove, BaseTitle: p.BaseTitle, BaseBody: p.BaseBody, Summary: p.Summary, Sources: sources, Kind: p.Kind,
		Status: p.Status, AuthorID: p.AuthorID, CreatedAt: p.CreatedAt}))
}

func (s *Store) GetProposal(ctx context.Context, workspaceID, projectID, id ids.ID) (projects.Proposal, error) {
	r, err := s.q(ctx).GetProposal(ctx, sqlcgen.GetProposalParams{WorkspaceID: workspaceID, ProjectID: projectID, ID: id})
	if err != nil {
		return projects.Proposal{}, db.NotFound(err)
	}
	return toProposal(r), nil
}

func (s *Store) ListProposals(ctx context.Context, workspaceID, projectID ids.ID, status string, limit int) ([]projects.Proposal, error) {
	rows, err := s.q(ctx).ListProposals(ctx, sqlcgen.ListProposalsParams{WorkspaceID: workspaceID, ProjectID: projectID,
		Status: status, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]projects.Proposal, len(rows))
	for i, r := range rows {
		out[i] = toProposal(r)
	}
	return out, nil
}

func (s *Store) DecideProposal(ctx context.Context, d projects.ProposalDecision) error {
	by, at := d.DecidedBy, d.DecidedAt
	n, err := s.q(ctx).DecideProposal(ctx, sqlcgen.DecideProposalParams{WorkspaceID: d.WorkspaceID, ProjectID: d.ProjectID,
		ID: d.ID, Status: d.Status, DecidedBy: &by, DecidedAt: &at, DecisionNote: d.Note, AcceptedVersion: int32(d.AcceptedVersion)})
	if err != nil {
		return err
	}
	if n == 0 {
		return db.ErrConflict
	}
	return nil
}

func (s *Store) OpenProposalIDs(ctx context.Context, workspaceID, projectID ids.ID, key string) ([]ids.ID, error) {
	return s.q(ctx).OpenProposalIDs(ctx, sqlcgen.OpenProposalIDsParams{WorkspaceID: workspaceID, ProjectID: projectID, SectionKey: key})
}
