// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testruns

import (
	"context"
	"io"
	"slices"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

// Test-run attachments (docs/27 §10.5, Q-59 option A): the runner uploads
// a failed case's screenshot, video or trace while the run is running, then
// points the case at it. The file lives in the file store as an artifact
// (no channel, kept 14 days); anyone who may read the run may download it.

// ArtifactStore keeps attachments in the file store. The server adapts the
// files module to it.
type ArtifactStore interface {
	// SaveArtifact stores r for the workspace, recorded as uploaded by
	// uploadedBy. link runs in the transaction that inserts the file, with
	// the new file's ID; its error rolls the upload back.
	SaveArtifact(ctx context.Context, workspaceID, uploadedBy ids.ID, name string, r io.Reader,
		link func(ctx context.Context, fileID ids.ID) error) (StoredArtifact, error)
	// OpenArtifact opens a live artifact of the workspace; ErrNotFound when
	// it is unknown, expired or deleted.
	OpenArtifact(ctx context.Context, workspaceID, fileID ids.ID) (StoredArtifact, io.ReadCloser, error)
}

// AddAttachment stores an attachment for a running run; the runner or an
// admin may.
func (s *Service) AddAttachment(ctx context.Context, actor identity.Actor, runID ids.ID, name string, r io.Reader) (StoredArtifact, error) {
	if actor.Halted {
		return StoredArtifact{}, identity.ErrHalted
	}
	return s.addAttachment(ctx, actor.WorkspaceID, runID, name, r,
		func(run Run) error { return canReport(actor, run) },
		func(Run) ids.ID { return actor.ID })
}

// HostAddAttachment stores an attachment for a run the guard's machine
// claimed; it is recorded as uploaded by the person who requested the run.
func (s *Service) HostAddAttachment(ctx context.Context, h HostRef, runID ids.ID, name string, r io.Reader) (StoredArtifact, error) {
	return s.addAttachment(ctx, h.WorkspaceID, runID, name, r, hostMayReport(h),
		func(run Run) ids.ID { return run.RequestedBy })
}

func (s *Service) addAttachment(ctx context.Context, ws, runID ids.ID, name string, r io.Reader,
	may func(Run) error, uploader func(Run) ids.ID) (StoredArtifact, error) {
	if s.Artifacts == nil {
		return StoredArtifact{}, ErrNoAttachmentStore
	}
	// Refuse before reading the body; checked again under the row lock.
	run, err := s.store.GetRun(ctx, ws, runID)
	if err != nil {
		return StoredArtifact{}, mapNotFound(err)
	}
	if err := may(run); err != nil {
		return StoredArtifact{}, err
	}
	return s.Artifacts.SaveArtifact(ctx, ws, uploader(run), name, r, func(txCtx context.Context, fileID ids.ID) error {
		cur, err := s.store.GetRunForUpdate(txCtx, ws, runID)
		if err != nil {
			return mapNotFound(err)
		}
		if err := may(cur); err != nil {
			return err
		}
		have, err := s.store.AttachmentFileIDs(txCtx, ws, runID)
		if err != nil {
			return err
		}
		if len(have) >= MaxRunAttachments {
			return ErrTooManyAttachments
		}
		return s.store.InsertAttachment(txCtx, RunAttachment{WorkspaceID: ws, RunID: runID, FileID: fileID, CreatedAt: s.clock.Now()})
	})
}

// OpenAttachment opens an attachment of a run; any member may read test
// runs, so any member may read their attachments.
func (s *Service) OpenAttachment(ctx context.Context, actor identity.Actor, runID, fileID ids.ID) (StoredArtifact, io.ReadCloser, error) {
	if actor.Halted {
		return StoredArtifact{}, nil, identity.ErrHalted
	}
	if s.Artifacts == nil {
		return StoredArtifact{}, nil, ErrNotFound
	}
	if _, err := s.store.GetRun(ctx, actor.WorkspaceID, runID); err != nil {
		return StoredArtifact{}, nil, mapNotFound(err)
	}
	have, err := s.store.AttachmentFileIDs(ctx, actor.WorkspaceID, runID)
	if err != nil {
		return StoredArtifact{}, nil, err
	}
	if !slices.Contains(have, fileID) {
		return StoredArtifact{}, nil, ErrNotFound
	}
	return s.Artifacts.OpenArtifact(ctx, actor.WorkspaceID, fileID)
}

// checkAttachments refuses a case pointing at a file not uploaded for the
// run: otherwise a runner could expose any file of the workspace (a
// private channel's) to every reader of the run.
func (s *Service) checkAttachments(ctx context.Context, ws, runID ids.ID, in []CaseInput) error {
	var want []ids.ID
	for _, c := range in {
		for _, a := range c.Attachments {
			want = append(want, a.FileID)
		}
	}
	if len(want) == 0 {
		return nil
	}
	have, err := s.store.AttachmentFileIDs(ctx, ws, runID)
	if err != nil {
		return err
	}
	for _, id := range want {
		if !slices.Contains(have, id) {
			return ErrUnknownAttachment
		}
	}
	return nil
}
