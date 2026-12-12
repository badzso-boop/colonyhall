// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

// Upload stores a file content addressed by its sha256 hash, saves metadata,
// and records an audit event.
func (s *Service) Upload(ctx context.Context, by identity.Actor, channelID ids.ID, filename string, r io.Reader) (File, error) {
	if by.Halted {
		return File{}, identity.ErrHalted
	}

	// Uploading puts content into the channel: it needs write access, not
	// just read access (a read-only member must not fill the storage).
	canWrite, err := s.Conversation.CanWrite(ctx, by, channelID)
	if err != nil {
		return File{}, err
	}
	if !canWrite {
		return File{}, ErrForbidden
	}
	if c, err := s.Conversation.ChannelByID(ctx, channelID); err != nil {
		return File{}, err
	} else if c.Archived() {
		return File{}, conversation.ErrChannelArchived
	} else if by.Kind == identity.KindAgent && c.AgentLocked() {
		return File{}, conversation.ErrChannelLocked
	}
	return s.upload(ctx, by, channelID, filename, r)
}

// UploadAuthorized stores a file in a channel for another module that has
// already decided who may do it (the compaction module: the scribe chosen by
// an admin writes a channel's summary without being its member). It skips
// the channel check; never expose it to a request directly.
func (s *Service) UploadAuthorized(ctx context.Context, by identity.Actor, channelID ids.ID, filename string, r io.Reader) (File, error) {
	return s.upload(ctx, by, channelID, filename, r)
}

func (s *Service) upload(ctx context.Context, by identity.Actor, channelID ids.ID, filename string, r io.Reader) (File, error) {
	// A paused or stopped actor never writes, whatever the caller allowed.
	if by.Halted {
		return File{}, identity.ErrHalted
	}
	st, err := s.stage(filename, r)
	if err != nil {
		return File{}, err
	}
	defer st.close()

	now := s.Clock.Now()
	f := File{
		ID:          s.IDs.New(),
		WorkspaceID: by.WorkspaceID,
		UploadedBy:  by.ID,
		ChannelID:   channelID,
		Name:        st.name,
		Mime:        st.mime,
		Size:        st.size,
		SHA256:      st.sha256,
		CreatedAt:   now,
		Kind:        KindUpload,
	}

	evPayload := UploadedPayload{
		ID:          f.ID.String(),
		WorkspaceID: f.WorkspaceID.String(),
		UploadedBy:  f.UploadedBy.String(),
		ChannelID:   f.ChannelID.String(),
		Name:        f.Name,
		Mime:        f.Mime,
		Size:        f.Size,
		SHA256:      f.SHA256,
	}

	err = s.storeNew(ctx, by.ID, newFile{file: f, content: st.content,
		evType: EventFileUploaded, evChannel: f.ChannelID, evAgg: f.ID, evPayload: evPayload})
	if err != nil {
		return File{}, err
	}
	return f, nil
}

// Get returns file metadata if the caller has read access to its channel.
func (s *Service) Get(ctx context.Context, by identity.Actor, fileID ids.ID) (File, error) {
	f, err := s.Store.ByID(ctx, fileID)
	if err != nil {
		return File{}, err
	}
	if f.WorkspaceID != by.WorkspaceID || f.Kind == KindArtifact {
		// A test run's attachment is read through its run only.
		return File{}, ErrNotFound
	}
	if f.DeletedAt != nil {
		// Before the access checks: a deleted file is gone for everyone.
		return File{}, ErrGone
	}

	if f.HumanOnly && by.Kind != identity.KindHuman {
		return File{}, ErrForbidden
	}
	if f.HumanOnly && !by.IsAdmin() && s.Actors != nil {
		// A file fetched from another person's agent's folder is not found
		// (round 38); the fetching agent is its uploader.
		agent, err := s.Actors.ActorByID(ctx, f.UploadedBy)
		if err != nil {
			return File{}, err
		}
		if !by.SeesAgent(agent) {
			return File{}, ErrNotFound
		}
	}

	canRead, err := s.Conversation.CanRead(ctx, by, f.ChannelID)
	if err != nil {
		return File{}, err
	}
	if !canRead {
		return File{}, ErrForbidden
	}

	return f, nil
}

// OpenContent opens a reader for the file's content if the caller has access.
// OpenContentAuthorized opens a file for another module that has already
// decided who may read it (the compaction module: the scribe reads the
// previous summary). It skips the channel check; never expose it directly.
func (s *Service) OpenContentAuthorized(ctx context.Context, fileID ids.ID) (File, io.ReadCloser, error) {
	f, err := s.Store.ByID(ctx, fileID)
	if err != nil {
		return File{}, nil, err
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

func (s *Service) OpenContent(ctx context.Context, by identity.Actor, fileID ids.ID) (File, io.ReadCloser, error) {
	f, err := s.Get(ctx, by, fileID)
	if err != nil {
		return File{}, nil, err
	}

	rc, err := s.Storage.Open(ctx, f.SHA256)
	if err != nil {
		return File{}, nil, err
	}

	return f, rc, nil
}

// ListByChannel returns files uploaded in channel, newest first.
func (s *Service) ListByChannel(ctx context.Context, by identity.Actor, channelID ids.ID) ([]File, error) {
	canRead, err := s.Conversation.CanRead(ctx, by, channelID)
	if err != nil {
		return nil, err
	}
	if !canRead {
		return nil, ErrForbidden
	}

	list, err := s.Store.ListByChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if by.Kind != identity.KindHuman {
		filtered := make([]File, 0, len(list))
		for _, f := range list {
			if !f.HumanOnly {
				filtered = append(filtered, f)
			}
		}
		return filtered, nil
	}
	if !by.IsAdmin() && s.Actors != nil {
		// Files fetched from another person's agent's folder stay theirs.
		sees := map[ids.ID]bool{}
		filtered := make([]File, 0, len(list))
		for _, f := range list {
			if f.HumanOnly {
				ok, known := sees[f.UploadedBy]
				if !known {
					agent, err := s.Actors.ActorByID(ctx, f.UploadedBy)
					if err != nil {
						return nil, err
					}
					ok = by.SeesAgent(agent)
					sees[f.UploadedBy] = ok
				}
				if !ok {
					continue
				}
			}
			filtered = append(filtered, f)
		}
		return filtered, nil
	}
	return list, nil
}

// staged is an upload read to a temporary file, hashed and sized.
type staged struct {
	name, mime, sha256 string
	size               int64
	content            *os.File
}

func (st staged) close() {
	_ = st.content.Close()
	_ = os.Remove(st.content.Name())
}

// stage reads r into a temporary file within the upload limit, detecting
// its MIME type and hashing it.
func (s *Service) stage(filename string, r io.Reader) (staged, error) {
	cleanName := SanitizeFileName(filename)
	maxBytes := s.MaxUploadBytes()

	// Read first 512 bytes for MIME detection while streaming into hash and buffer
	var headBuf [512]byte
	headN, err := io.ReadFull(r, headBuf[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return staged{}, err
	}
	if headN == 0 {
		return staged{}, ErrEmptyContent
	}

	mimeType := "application/octet-stream"
	if s.DetectMime != nil {
		mimeType = s.DetectMime(headBuf[:headN])
	}

	// The head is hashed with the rest below: combined starts with it.
	hasher := sha256.New()

	// Buffer or stream to temp in StorageBackend
	// We combine the head with the rest of the stream
	combined := io.MultiReader(bytes.NewReader(headBuf[:headN]), r)

	// We wrap in a LimitedReader that allows 1 extra byte beyond maxBytes to detect overflow
	lr := &io.LimitedReader{R: combined, N: maxBytes + 1}

	// Storage.Put needs the hash up front, so the upload is staged in a
	// temporary file ($TMPDIR; the hardened container points it at the
	// files volume), never in memory: parallel uploads must fit the
	// container's memory limit (round 40).
	tmp, err := os.CreateTemp("", "colonyhall-upload-*")
	if err != nil {
		return staged{}, fmt.Errorf("create temp file: %w", err)
	}
	out := staged{name: cleanName, mime: mimeType, content: tmp}
	n, err := io.Copy(tmp, io.TeeReader(lr, hasher))
	if err == nil && n > maxBytes {
		err = ErrFileTooLarge
	}
	if err == nil {
		_, err = tmp.Seek(0, io.SeekStart)
	}
	if err != nil {
		out.close()
		return staged{}, err
	}
	out.size = n
	out.sha256 = hex.EncodeToString(hasher.Sum(nil))
	return out, nil
}
