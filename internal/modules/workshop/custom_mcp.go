// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

// ArchiveStore persists uploaded custom MCP server archives by SHA-256 hex.
type ArchiveStore interface {
	Put(ctx context.Context, sha256Hex string, r io.Reader) (int64, error)
	Open(ctx context.Context, sha256Hex string) (io.ReadCloser, error)
	Delete(ctx context.Context, sha256Hex string) error
}

// ConnectorVersion is one uploaded archive or Git snapshot of a custom MCP
// server project managed by the guard (#107).
type ConnectorVersion struct {
	ID             ids.ID
	WorkspaceID    ids.ID
	ConnectorID    ids.ID
	Version        int
	SourceKind     string // "archive" | "git"
	ArchiveSHA256  string
	ArchiveFormat  string // "zip" | "tar.gz"
	ArchiveSize    int64
	GitURL         string
	GitRef         string
	Runtime        string // "node" | "python"
	InstallCommand string
	BuildCommand   string
	StartCommand   string
	StartArgs      []string
	RiskAcceptedBy ids.ID // ids.Nil until accepted
	RiskAcceptedAt *time.Time
	CreatedBy      ids.ID
	CreatedAt      time.Time
}

// HostMCPProject describes the active, risk-accepted version of a custom MCP
// server project sent to its guard in GET /api/v1/host/config (#107).
type HostMCPProject struct {
	Version        int      `json:"version"`
	SourceKind     string   `json:"source_kind"`
	ArchiveSHA256  string   `json:"archive_sha256,omitempty"`
	ArchiveFormat  string   `json:"archive_format,omitempty"`
	GitURL         string   `json:"git_url,omitempty"`
	GitRef         string   `json:"git_ref,omitempty"`
	Runtime        string   `json:"runtime"`
	InstallCommand string   `json:"install_command,omitempty"`
	BuildCommand   string   `json:"build_command,omitempty"`
	StartCommand   string   `json:"start_command"`
	StartArgs      []string `json:"start_args"`
}

// CreateVersionInput creates a new version of a custom MCP connector (#107).
type CreateVersionInput struct {
	SourceKind     string
	ArchiveName    string
	ArchiveBytes   []byte
	GitURL         string
	GitRef         string
	Runtime        string
	InstallCommand string
	BuildCommand   string
	StartCommand   string
	StartArgs      []string
	AcceptRisk     bool
}

// MCPVersionChanged is the audited payload for custom MCP version lifecycle events.
type MCPVersionChanged struct {
	ConnectorID   string `json:"connector_id"`
	Slug          string `json:"slug"`
	Version       int    `json:"version"`
	SourceKind    string `json:"source_kind,omitempty"`
	ArchiveSHA256 string `json:"archive_sha256,omitempty"`
	GitURL        string `json:"git_url,omitempty"`
	Runtime       string `json:"runtime,omitempty"`
}

// CustomMCPAvailable reports whether custom MCP project uploads are allowed on
// this server (always false in multitenant/shared-hosted deployments).
func (s *Service) CustomMCPAvailable() bool {
	return !s.Multitenant
}

// InspectConnectorArchive validates an uploaded archive and returns detected
// runtime and run commands so the user can review them before saving.
func (s *Service) InspectConnectorArchive(by identity.Actor, filename string, raw []byte) (ArchiveInspection, error) {
	if err := admin(by); err != nil {
		return ArchiveInspection{}, err
	}
	if s.Multitenant {
		return ArchiveInspection{}, ErrCustomMCPHostedDisabled
	}
	return InspectArchive(filename, raw)
}

func (s *Service) checkCustomMCPHost(ctx context.Context, by identity.Actor, hostID ids.ID) error {
	if s.Multitenant {
		return ErrCustomMCPHostedDisabled
	}
	if s.Hosts == nil {
		return ErrBadHost
	}
	h, err := s.Hosts.HostInfo(ctx, by.WorkspaceID, hostID)
	if err != nil {
		return ErrBadHost
	}
	if h.SharedHosted {
		return ErrCustomMCPHostedDisabled
	}
	if h.OwnerID != by.ID {
		return ErrHostOwnerOnly
	}
	return nil
}

// ListConnectorVersions returns every version of a custom MCP connector, newest first.
func (s *Service) ListConnectorVersions(ctx context.Context, by identity.Actor, connectorID ids.ID) ([]ConnectorVersion, error) {
	if err := admin(by); err != nil {
		return nil, err
	}
	c, err := s.Store.GetConnector(ctx, by.WorkspaceID, connectorID)
	if err != nil {
		return nil, notFound(err)
	}
	if !c.CustomProject {
		return nil, ErrNotCustomProject
	}
	return s.Store.ListConnectorVersions(ctx, by.WorkspaceID, connectorID)
}

// CreateCustomConnectorVersion uploads an archive or records a Git snapshot as
// the next version of connectorID. Only the machine's owner may call this, and
// only on non-shared hosts. When in.AcceptRisk is true, risk acceptance is
// recorded and audited and the new version becomes active immediately.
func (s *Service) CreateCustomConnectorVersion(ctx context.Context, by identity.Actor, connectorID ids.ID, in CreateVersionInput) (ConnectorVersion, error) {
	if err := admin(by); err != nil {
		return ConnectorVersion{}, err
	}
	if s.Multitenant {
		return ConnectorVersion{}, ErrCustomMCPHostedDisabled
	}
	c, err := s.Store.GetConnector(ctx, by.WorkspaceID, connectorID)
	if err != nil {
		return ConnectorVersion{}, notFound(err)
	}
	if c.Kind != KindStdio || !c.CustomProject {
		return ConnectorVersion{}, ErrNotCustomProject
	}
	if err := s.checkCustomMCPHost(ctx, by, c.HostID); err != nil {
		return ConnectorVersion{}, err
	}

	sourceKind := strings.TrimSpace(in.SourceKind)
	runtimeName := strings.TrimSpace(in.Runtime)
	installCmd := strings.TrimSpace(in.InstallCommand)
	buildCmd := strings.TrimSpace(in.BuildCommand)
	startCmd := strings.TrimSpace(in.StartCommand)
	startArgs := append([]string{}, in.StartArgs...)

	var archiveSHA, archiveFmt string
	var archiveSize int64
	var gitURL, gitRef string

	switch sourceKind {
	case SourceArchive:
		if s.Archives == nil {
			return ConnectorVersion{}, errors.New("archive storage is not configured")
		}
		ins, err := InspectArchive(in.ArchiveName, in.ArchiveBytes)
		if err != nil {
			return ConnectorVersion{}, err
		}
		if runtimeName == "" {
			runtimeName = ins.Runtime
		}
		if startCmd == "" {
			startCmd = ins.StartCommand
			if len(startArgs) == 0 {
				startArgs = append([]string{}, ins.StartArgs...)
			}
		}
		if installCmd == "" && in.InstallCommand == "" {
			installCmd = ins.InstallCommand
		}
		if buildCmd == "" && in.BuildCommand == "" {
			buildCmd = ins.BuildCommand
		}
		archiveSHA = ins.SHA256
		archiveFmt = ins.Format
		archiveSize = ins.ArchiveBytes
	case SourceGit:
		var err error
		gitURL, err = ValidateGitURL(in.GitURL)
		if err != nil {
			return ConnectorVersion{}, err
		}
		gitRef, err = ValidateGitRef(in.GitRef)
		if err != nil {
			return ConnectorVersion{}, err
		}
	default:
		return ConnectorVersion{}, ErrBadSourceKind
	}

	if err := ValidateProjectCommands(runtimeName, installCmd, buildCmd, startCmd, startArgs); err != nil {
		return ConnectorVersion{}, err
	}
	if sourceKind == SourceArchive {
		if _, err := s.Archives.Put(ctx, archiveSHA, bytes.NewReader(in.ArchiveBytes)); err != nil {
			return ConnectorVersion{}, err
		}
	}

	now := s.Clock.Now()
	var ver ConnectorVersion
	var seqs []int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		cur, err := s.Store.GetConnector(ctx, by.WorkspaceID, connectorID)
		if err != nil {
			return notFound(err)
		}
		existing, err := s.Store.ListConnectorVersions(ctx, by.WorkspaceID, connectorID)
		if err != nil {
			return err
		}
		nextNum := 1
		for _, ev := range existing {
			if ev.Version >= nextNum {
				nextNum = ev.Version + 1
			}
		}
		ver = ConnectorVersion{
			ID:             s.IDs.New(),
			WorkspaceID:    by.WorkspaceID,
			ConnectorID:    connectorID,
			Version:        nextNum,
			SourceKind:     sourceKind,
			ArchiveSHA256:  archiveSHA,
			ArchiveFormat:  archiveFmt,
			ArchiveSize:    archiveSize,
			GitURL:         gitURL,
			GitRef:         gitRef,
			Runtime:        runtimeName,
			InstallCommand: installCmd,
			BuildCommand:   buildCmd,
			StartCommand:   startCmd,
			StartArgs:      startArgs,
			CreatedBy:      by.ID,
			CreatedAt:      now,
		}
		if in.AcceptRisk {
			t := now
			ver.RiskAcceptedBy = by.ID
			ver.RiskAcceptedAt = &t
		}
		if err := s.Store.InsertConnectorVersion(ctx, ver); err != nil {
			return err
		}
		meta := MCPVersionChanged{
			ConnectorID:   cur.ID.String(),
			Slug:          cur.Slug,
			Version:       ver.Version,
			SourceKind:    ver.SourceKind,
			ArchiveSHA256: ver.ArchiveSHA256,
			GitURL:        ver.GitURL,
			Runtime:       ver.Runtime,
		}
		seq, err := s.emit(ctx, by, EventMCPVersionCreated, "connector", cur.ID, meta)
		if err != nil {
			return err
		}
		seqs = append(seqs, seq)
		if in.AcceptRisk {
			cur.ActiveVersion = ver.Version
			cur.Command = ver.StartCommand
			cur.Args = append([]string{}, ver.StartArgs...)
			cur.UpdatedAt = now
			if err := s.Store.UpdateConnector(ctx, cur); err != nil {
				return notFound(err)
			}
			seqRisk, err := s.emit(ctx, by, EventMCPVersionRiskAccepted, "connector", cur.ID, meta)
			if err != nil {
				return err
			}
			seqs = append(seqs, seqRisk)
			seqAct, err := s.emit(ctx, by, EventMCPVersionActivated, "connector", cur.ID, meta)
			if err != nil {
				return err
			}
			seqs = append(seqs, seqAct)
		}
		return nil
	})
	if err != nil {
		return ConnectorVersion{}, err
	}
	for _, seq := range seqs {
		s.notify(seq)
	}
	return ver, nil
}

// ActivateConnectorVersion switches connectorID to version (supporting both
// first-time activation with risk acceptance and rollback to an earlier version).
func (s *Service) ActivateConnectorVersion(ctx context.Context, by identity.Actor, connectorID ids.ID, version int, acceptRisk bool) (ConnectorVersion, error) {
	if err := admin(by); err != nil {
		return ConnectorVersion{}, err
	}
	if s.Multitenant {
		return ConnectorVersion{}, ErrCustomMCPHostedDisabled
	}
	c, err := s.Store.GetConnector(ctx, by.WorkspaceID, connectorID)
	if err != nil {
		return ConnectorVersion{}, notFound(err)
	}
	if c.Kind != KindStdio || !c.CustomProject {
		return ConnectorVersion{}, ErrNotCustomProject
	}
	if err := s.checkCustomMCPHost(ctx, by, c.HostID); err != nil {
		return ConnectorVersion{}, err
	}
	if version <= 0 {
		return ConnectorVersion{}, ErrNotFound
	}

	now := s.Clock.Now()
	var ver ConnectorVersion
	var seqs []int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		cur, err := s.Store.GetConnector(ctx, by.WorkspaceID, connectorID)
		if err != nil {
			return notFound(err)
		}
		v, err := s.Store.GetConnectorVersion(ctx, by.WorkspaceID, connectorID, version)
		if err != nil {
			return notFound(err)
		}
		newlyAccepted := false
		if v.RiskAcceptedAt == nil {
			if !acceptRisk {
				return ErrRiskNotAccepted
			}
			if err := s.Store.AcceptConnectorVersionRisk(ctx, by.WorkspaceID, connectorID, version, by.ID, now); err != nil {
				return notFound(err)
			}
			t := now
			v.RiskAcceptedBy = by.ID
			v.RiskAcceptedAt = &t
			newlyAccepted = true
		}
		cur.ActiveVersion = version
		cur.Command = v.StartCommand
		cur.Args = append([]string{}, v.StartArgs...)
		cur.UpdatedAt = now
		if err := s.Store.UpdateConnector(ctx, cur); err != nil {
			return notFound(err)
		}
		meta := MCPVersionChanged{
			ConnectorID:   cur.ID.String(),
			Slug:          cur.Slug,
			Version:       v.Version,
			SourceKind:    v.SourceKind,
			ArchiveSHA256: v.ArchiveSHA256,
			GitURL:        v.GitURL,
			Runtime:       v.Runtime,
		}
		if newlyAccepted {
			seqRisk, err := s.emit(ctx, by, EventMCPVersionRiskAccepted, "connector", cur.ID, meta)
			if err != nil {
				return err
			}
			seqs = append(seqs, seqRisk)
		}
		seqAct, err := s.emit(ctx, by, EventMCPVersionActivated, "connector", cur.ID, meta)
		if err != nil {
			return err
		}
		seqs = append(seqs, seqAct)
		ver = v
		return nil
	})
	if err != nil {
		return ConnectorVersion{}, err
	}
	for _, seq := range seqs {
		s.notify(seq)
	}
	return ver, nil
}

// OpenHostMCPArchive opens the archive stream of an active, risk-accepted
// custom MCP version for the host-token-authenticated guard endpoint.
func (s *Service) OpenHostMCPArchive(ctx context.Context, workspaceID, hostID, connectorID ids.ID, version int) (io.ReadCloser, string, int64, error) {
	if s.Multitenant {
		return nil, "", 0, ErrCustomMCPHostedDisabled
	}
	if s.Archives == nil {
		return nil, "", 0, ErrNotFound
	}
	c, err := s.Store.GetConnector(ctx, workspaceID, connectorID)
	if err != nil {
		return nil, "", 0, notFound(err)
	}
	if c.Kind != KindStdio || !c.CustomProject || c.HostID != hostID {
		return nil, "", 0, ErrNotFound
	}
	v, err := s.Store.GetConnectorVersion(ctx, workspaceID, connectorID, version)
	if err != nil {
		return nil, "", 0, notFound(err)
	}
	if v.SourceKind != SourceArchive || v.ArchiveSHA256 == "" || v.RiskAcceptedAt == nil {
		return nil, "", 0, ErrNotFound
	}
	rc, err := s.Archives.Open(ctx, v.ArchiveSHA256)
	if err != nil {
		return nil, "", 0, ErrNotFound
	}
	return rc, v.ArchiveSHA256, v.ArchiveSize, nil
}
