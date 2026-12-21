// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/modules/workshop/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

func connectorVersion(r sqlcgen.ConnectorVersion) (workshop.ConnectorVersion, error) {
	v := workshop.ConnectorVersion{
		ID:             r.ID,
		WorkspaceID:    r.WorkspaceID,
		ConnectorID:    r.ConnectorID,
		Version:        int(r.Version),
		SourceKind:     r.SourceKind,
		ArchiveSHA256:  r.ArchiveSha256,
		ArchiveFormat:  r.ArchiveFormat,
		ArchiveSize:    r.ArchiveSize,
		GitURL:         r.GitUrl,
		GitRef:         r.GitRef,
		Runtime:        r.Runtime,
		InstallCommand: r.InstallCommand,
		BuildCommand:   r.BuildCommand,
		StartCommand:   r.StartCommand,
		RiskAcceptedBy: fromOpt(r.RiskAcceptedBy),
		RiskAcceptedAt: r.RiskAcceptedAt,
		CreatedBy:      r.CreatedBy,
		CreatedAt:      r.CreatedAt,
	}
	if err := json.Unmarshal(r.StartArgs, &v.StartArgs); err != nil {
		return v, err
	}
	if v.StartArgs == nil {
		v.StartArgs = []string{}
	}
	return v, nil
}

// InsertConnectorVersion implements workshop.Store.
func (s *Store) InsertConnectorVersion(ctx context.Context, v workshop.ConnectorVersion) error {
	err := s.q(ctx).InsertConnectorVersion(ctx, sqlcgen.InsertConnectorVersionParams{
		ID:             v.ID,
		WorkspaceID:    v.WorkspaceID,
		ConnectorID:    v.ConnectorID,
		Version:        int32(v.Version),
		SourceKind:     v.SourceKind,
		ArchiveSha256:  v.ArchiveSHA256,
		ArchiveFormat:  v.ArchiveFormat,
		ArchiveSize:    v.ArchiveSize,
		GitUrl:         v.GitURL,
		GitRef:         v.GitRef,
		Runtime:        v.Runtime,
		InstallCommand: v.InstallCommand,
		BuildCommand:   v.BuildCommand,
		StartCommand:   v.StartCommand,
		StartArgs:      jsonSlice(v.StartArgs),
		RiskAcceptedBy: ids.NilAsNull(v.RiskAcceptedBy),
		RiskAcceptedAt: v.RiskAcceptedAt,
		CreatedBy:      v.CreatedBy,
		CreatedAt:      v.CreatedAt,
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

// GetConnectorVersion implements workshop.Store.
func (s *Store) GetConnectorVersion(ctx context.Context, workspaceID, connectorID ids.ID, version int) (workshop.ConnectorVersion, error) {
	r, err := s.q(ctx).GetConnectorVersion(ctx, sqlcgen.GetConnectorVersionParams{
		WorkspaceID: workspaceID,
		ConnectorID: connectorID,
		Version:     int32(version),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return workshop.ConnectorVersion{}, db.ErrNotFound
	}
	if err != nil {
		return workshop.ConnectorVersion{}, err
	}
	return connectorVersion(r)
}

// ListConnectorVersions implements workshop.Store.
func (s *Store) ListConnectorVersions(ctx context.Context, workspaceID, connectorID ids.ID) ([]workshop.ConnectorVersion, error) {
	rows, err := s.q(ctx).ListConnectorVersions(ctx, sqlcgen.ListConnectorVersionsParams{
		WorkspaceID: workspaceID,
		ConnectorID: connectorID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]workshop.ConnectorVersion, len(rows))
	for i, r := range rows {
		if out[i], err = connectorVersion(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AcceptConnectorVersionRisk implements workshop.Store.
func (s *Store) AcceptConnectorVersionRisk(ctx context.Context, workspaceID, connectorID ids.ID, version int, acceptedBy ids.ID, acceptedAt time.Time) error {
	return db.Affected(s.q(ctx).AcceptConnectorVersionRisk(ctx, sqlcgen.AcceptConnectorVersionRiskParams{
		WorkspaceID:    workspaceID,
		ConnectorID:    connectorID,
		Version:        int32(version),
		RiskAcceptedBy: ids.NilAsNull(acceptedBy),
		RiskAcceptedAt: &acceptedAt,
	}))
}

// CountArchiveRefs implements workshop.Store.
func (s *Store) CountArchiveRefs(ctx context.Context, sha256Hex string) (int64, error) {
	return s.q(ctx).CountArchiveRefs(ctx, sha256Hex)
}
