// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package memory

import (
	"context"
	"sort"
	"time"

	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

func copyConnectorVersion(v workshop.ConnectorVersion) workshop.ConnectorVersion {
	v.StartArgs = append([]string{}, v.StartArgs...)
	if v.RiskAcceptedAt != nil {
		t := *v.RiskAcceptedAt
		v.RiskAcceptedAt = &t
	}
	return v
}

// InsertConnectorVersion implements workshop.Store.
func (s *Store) InsertConnectorVersion(_ context.Context, v workshop.ConnectorVersion) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.connVersions[v.ConnectorID] {
		if existing.Version == v.Version {
			return db.ErrConflict
		}
	}
	s.connVersions[v.ConnectorID] = append(s.connVersions[v.ConnectorID], copyConnectorVersion(v))
	return nil
}

// GetConnectorVersion implements workshop.Store.
func (s *Store) GetConnectorVersion(_ context.Context, workspaceID, connectorID ids.ID, version int) (workshop.ConnectorVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.connVersions[connectorID] {
		if v.WorkspaceID == workspaceID && v.Version == version {
			return copyConnectorVersion(v), nil
		}
	}
	return workshop.ConnectorVersion{}, db.ErrNotFound
}

// ListConnectorVersions implements workshop.Store.
func (s *Store) ListConnectorVersions(_ context.Context, workspaceID, connectorID ids.ID) ([]workshop.ConnectorVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workshop.ConnectorVersion
	for _, v := range s.connVersions[connectorID] {
		if v.WorkspaceID == workspaceID {
			out = append(out, copyConnectorVersion(v))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}

// AcceptConnectorVersionRisk implements workshop.Store.
func (s *Store) AcceptConnectorVersionRisk(_ context.Context, workspaceID, connectorID ids.ID, version int, acceptedBy ids.ID, acceptedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.connVersions[connectorID]
	for i := range list {
		if list[i].WorkspaceID == workspaceID && list[i].Version == version {
			t := acceptedAt
			list[i].RiskAcceptedBy = acceptedBy
			list[i].RiskAcceptedAt = &t
			return nil
		}
	}
	return db.ErrNotFound
}

// CountArchiveRefs implements workshop.Store.
func (s *Store) CountArchiveRefs(_ context.Context, sha256Hex string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for connID, vs := range s.connVersions {
		c, ok := s.connectors[connID]
		if !ok || c.DeletedAt != nil {
			continue
		}
		for _, v := range vs {
			if v.ArchiveSHA256 == sha256Hex {
				n++
			}
		}
	}
	return n, nil
}
