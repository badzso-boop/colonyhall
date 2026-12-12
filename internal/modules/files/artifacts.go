// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package files

import (
	"context"
	"errors"
	"io"
	"time"

	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Test-run attachments (Focus plan, docs/27 §10.5, Q-59 option A): a
// failed case's screenshot, video or trace is an "artifact" in the file
// store. It has no channel and an expiry, counts towards the workspace's
// storage, and is read only through its run: the testruns module decides
// who may upload and read it, and calls these methods afterwards.

// ArtifactInput describes an artifact to store.
type ArtifactInput struct {
	WorkspaceID ids.ID
	// UploadedBy is the actor the upload is recorded for (the run's
	// runner, or its requester when the machine's guard uploads).
	UploadedBy ids.ID
	Name       string
	// TTL is how long it is kept; 0 uses DefaultArtifactTTL.
	TTL time.Duration
	// Extra runs in the transaction that inserts the file row, after it
	// (the caller's link row); an error rolls the upload back.
	Extra func(ctx context.Context, f File) error
}

// EventArtifactStored records a stored artifact (no channel).
const EventArtifactStored = "file.artifact_stored"

// EventArtifactExpired records an artifact deleted at its expiry.
const EventArtifactExpired = "file.artifact_expired"

// ArtifactPayload is the payload of the artifact events.
type ArtifactPayload struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Mime string `json:"mime,omitempty"`
	Size int64  `json:"size,omitempty"`
}

// ErrNotArtifact: the file is not a test-run attachment.
var ErrNotArtifact = errors.New("file is not an artifact")

// SaveArtifact stores r as an artifact after the caller's access check.
// Never expose it to a request directly.
func (s *Service) SaveArtifact(ctx context.Context, in ArtifactInput, r io.Reader) (File, error) {
	st, err := s.stage(in.Name, r)
	if err != nil {
		return File{}, err
	}
	defer st.close()
	ttl := in.TTL
	if ttl <= 0 {
		ttl = DefaultArtifactTTL
	}
	now := s.Clock.Now()
	exp := now.Add(ttl)
	f := File{
		ID: s.IDs.New(), WorkspaceID: in.WorkspaceID, UploadedBy: in.UploadedBy,
		Name: st.name, Mime: st.mime, Size: st.size, SHA256: st.sha256, CreatedAt: now,
		Kind: KindArtifact, ExpiresAt: &exp,
	}
	var extra func(context.Context) error
	if in.Extra != nil {
		extra = func(ctx context.Context) error { return in.Extra(ctx, f) }
	}
	err = s.storeNew(ctx, in.UploadedBy, newFile{file: f, content: st.content, extra: extra,
		evType: EventArtifactStored, evAgg: f.ID,
		evPayload: ArtifactPayload{ID: f.ID.String(), Name: f.Name, Mime: f.Mime, Size: f.Size}})
	if err != nil {
		return File{}, err
	}
	return f, nil
}

// OpenArtifact opens a live artifact of the workspace after the caller's
// access check. Never expose it to a request directly.
func (s *Service) OpenArtifact(ctx context.Context, workspaceID, fileID ids.ID) (File, io.ReadCloser, error) {
	f, err := s.Store.ByID(ctx, fileID)
	if errors.Is(err, db.ErrNotFound) || (err == nil && f.WorkspaceID != workspaceID) {
		return File{}, nil, ErrNotFound
	}
	if err != nil {
		return File{}, nil, err
	}
	if f.Kind != KindArtifact {
		return File{}, nil, ErrNotArtifact
	}
	if f.DeletedAt != nil {
		return File{}, nil, ErrGone
	}
	rc, err := s.Storage.Open(ctx, f.SHA256)
	if err != nil {
		return File{}, nil, err
	}
	return f, rc, nil
}

// ExpireArtifacts deletes the artifacts past their expiry, in every
// workspace (system mode: the maintenance loop). Their content goes with
// the next content sweep; the usage is recounted by the hourly refresh.
func (s *Service) ExpireArtifacts(ctx context.Context) (int, error) {
	now := s.Clock.Now()
	list, err := s.Store.ExpiredArtifacts(ctx, now, SweepBatch)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range list {
		err := s.commit(ctx, func(ctx context.Context) error { return s.Store.MarkDeleted(ctx, f.ID, now) },
			f.WorkspaceID, EventArtifactExpired, ids.Nil, ids.Nil, f.ID, ArtifactPayload{ID: f.ID.String()}, now)
		if errors.Is(err, ErrInvalidRequestState) {
			continue // deleted meanwhile
		}
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
