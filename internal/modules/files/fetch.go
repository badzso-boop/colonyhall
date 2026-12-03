// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/filelinks"
	"colonyhall/internal/platform/ids"
)

// RequestFileFetch handles a human's request to fetch a file linked in an agent message.
func (s *Service) RequestFileFetch(ctx context.Context, by identity.Actor, messageID ids.ID, rawPath string, refresh bool) (FileFetchRequest, bool, error) {
	if by.Kind != identity.KindHuman {
		return FileFetchRequest{}, false, ErrForbidden
	}

	msg, err := s.Conversation.MessageByID(ctx, messageID)
	if err != nil {
		return FileFetchRequest{}, false, err
	}
	if msg.WorkspaceID != by.WorkspaceID {
		return FileFetchRequest{}, false, ErrNotFound
	}

	// A fetch puts the agent's file into the channel: a read-only member
	// may open what was fetched, not ask for more.
	canWrite, err := s.Conversation.CanWrite(ctx, by, msg.ChannelID)
	if err != nil {
		return FileFetchRequest{}, false, err
	}
	if !canWrite {
		return FileFetchRequest{}, false, ErrForbidden
	}

	if s.Actors == nil {
		return FileFetchRequest{}, false, ErrNotFound
	}
	author, err := s.Actors.ActorByID(ctx, msg.AuthorID)
	if err != nil {
		return FileFetchRequest{}, false, err
	}
	if author.WorkspaceID != by.WorkspaceID {
		return FileFetchRequest{}, false, ErrNotFound
	}
	if author.Kind != identity.KindAgent {
		return FileFetchRequest{}, false, ErrAuthorNotAgent
	}
	// Another person's agent's folder is not reachable (round 38).
	if !by.SeesAgent(author) {
		return FileFetchRequest{}, false, ErrNotFound
	}

	normPath := filelinks.NormalizePath(rawPath)
	if normPath == "" {
		return FileFetchRequest{}, false, ErrPathNotInMessage
	}
	links := filelinks.FileLinks(msg.Body)
	if !slices.Contains(links, normPath) {
		return FileFetchRequest{}, false, ErrPathNotInMessage
	}

	if s.Hosts == nil {
		return FileFetchRequest{}, false, ErrAgentNotAssigned
	}
	if _, err := s.Hosts.Assignment(ctx, author.ID); err != nil {
		return FileFetchRequest{}, false, ErrAgentNotAssigned
	}

	existing, err := s.Store.FileFetchRequestByMessageAndPath(ctx, by.WorkspaceID, msg.ID, normPath)
	if err == nil {
		if existing.State == FileFetchDone && !refresh {
			return existing, false, nil
		}
		if existing.State == FileFetchPending && !refresh {
			return existing, false, nil
		}
	}

	now := s.Clock.Now()
	req := FileFetchRequest{
		ID:          s.IDs.New(),
		WorkspaceID: by.WorkspaceID,
		MessageID:   msg.ID,
		ChannelID:   msg.ChannelID,
		AgentID:     author.ID,
		RequestedBy: by.ID,
		Path:        normPath,
		State:       FileFetchPending,
		CreatedAt:   now,
	}

	err = s.commit(ctx, func(ctx context.Context) error { return s.Store.InsertFileFetchRequest(ctx, req) },
		by.WorkspaceID, EventFileFetchRequested, by.ID, msg.ChannelID, req.ID, FetchRequestedPayload{
			RequestID: req.ID.String(),
			AgentID:   author.ID.String(),
			MessageID: msg.ID.String(),
		}, now)
	if err != nil {
		return FileFetchRequest{}, false, err
	}

	return req, true, nil
}

// RequestAgentFileFetch handles a human's request to fetch a file in an agent's folder without a message context.
func (s *Service) RequestAgentFileFetch(ctx context.Context, by identity.Actor, agentID ids.ID, channelID ids.ID, rawPath string, refresh bool) (FileFetchRequest, bool, error) {
	if by.Kind != identity.KindHuman {
		return FileFetchRequest{}, false, ErrForbidden
	}
	if s.Actors == nil {
		return FileFetchRequest{}, false, ErrNotFound
	}
	targetAgent, err := s.Actors.ActorByID(ctx, agentID)
	if err != nil {
		return FileFetchRequest{}, false, err
	}
	if targetAgent.WorkspaceID != by.WorkspaceID || targetAgent.Kind != identity.KindAgent {
		return FileFetchRequest{}, false, ErrNotFound
	}
	// A fetch puts the agent's file into the channel (see RequestFileFetch).
	canWrite, err := s.Conversation.CanWrite(ctx, by, channelID)
	if err != nil {
		return FileFetchRequest{}, false, err
	}
	if !canWrite {
		return FileFetchRequest{}, false, ErrForbidden
	}
	members, err := s.Conversation.MemberIDs(ctx, channelID)
	if err != nil {
		return FileFetchRequest{}, false, err
	}
	if !slices.Contains(members, agentID) {
		return FileFetchRequest{}, false, ErrForbidden
	}
	// Another person's agent's folder is not reachable (round 38).
	if !by.SeesAgent(targetAgent) {
		return FileFetchRequest{}, false, ErrNotFound
	}
	if s.Hosts == nil {
		return FileFetchRequest{}, false, ErrAgentNotAssigned
	}
	if _, err := s.Hosts.Assignment(ctx, agentID); err != nil {
		return FileFetchRequest{}, false, ErrAgentNotAssigned
	}

	normPath := filelinks.NormalizePath(rawPath)
	if normPath == "" {
		return FileFetchRequest{}, false, &httpx.BadRequest{Detail: "path is required"}
	}

	existing, err := s.Store.FileFetchRequestByAgentAndPath(ctx, by.WorkspaceID, agentID, normPath)
	if err == nil {
		if existing.State == FileFetchDone && !refresh {
			return existing, false, nil
		}
		if existing.State == FileFetchPending && !refresh {
			return existing, false, nil
		}
	}

	now := s.Clock.Now()
	req := FileFetchRequest{
		ID:          s.IDs.New(),
		WorkspaceID: by.WorkspaceID,
		MessageID:   ids.Nil,
		ChannelID:   channelID,
		AgentID:     agentID,
		RequestedBy: by.ID,
		Path:        normPath,
		State:       FileFetchPending,
		CreatedAt:   now,
	}

	err = s.commit(ctx, func(ctx context.Context) error { return s.Store.InsertFileFetchRequest(ctx, req) },
		by.WorkspaceID, EventFileFetchRequested, by.ID, channelID, req.ID, FetchRequestedPayload{
			RequestID: req.ID.String(),
			AgentID:   agentID.String(),
		}, now)
	if err != nil {
		return FileFetchRequest{}, false, err
	}

	return req, true, nil
}

// GetFileFetch returns a file fetch request, failing expired ones with host_offline, and includes file metadata when done.
func (s *Service) GetFileFetch(ctx context.Context, by identity.Actor, id ids.ID) (FileFetchRequest, *File, error) {
	if by.Kind != identity.KindHuman {
		return FileFetchRequest{}, nil, ErrForbidden
	}

	req, err := s.Store.FileFetchRequestByID(ctx, id)
	if err != nil {
		return FileFetchRequest{}, nil, err
	}
	if req.WorkspaceID != by.WorkspaceID {
		return FileFetchRequest{}, nil, ErrNotFound
	}
	if !by.IsAdmin() && s.Actors != nil {
		// A file fetched from another person's agent's folder stays theirs.
		agent, err := s.Actors.ActorByID(ctx, req.AgentID)
		if err != nil {
			return FileFetchRequest{}, nil, err
		}
		if !by.SeesAgent(agent) {
			return FileFetchRequest{}, nil, ErrNotFound
		}
	}

	canRead, err := s.Conversation.CanRead(ctx, by, req.ChannelID)
	if err != nil {
		return FileFetchRequest{}, nil, err
	}
	if !canRead {
		return FileFetchRequest{}, nil, ErrForbidden
	}

	if req.State == FileFetchPending && s.Clock.Now().Sub(req.CreatedAt) >= fetchTimeout {
		if failed, err := s.expire(ctx, req); err == nil {
			req = failed
		}
	}

	if req.State == FileFetchDone && req.FileID != ids.Nil {
		f, err := s.Store.ByID(ctx, req.FileID)
		if err == nil {
			return req, &f, nil
		}
	}

	return req, nil, nil
}

// AgentPendingFileFetch contains the pending request data for an agent.
type AgentPendingFileFetch struct {
	ID            ids.ID
	MessageID     ids.ID
	ChannelID     ids.ID
	Path          string
	MaxImageBytes int64
	MaxFileBytes  int64
}

// AgentPendingFileFetches returns pending requests for the calling agent, including byte limits.
func (s *Service) AgentPendingFileFetches(ctx context.Context, by identity.Actor) ([]AgentPendingFileFetch, error) {
	if by.Kind != identity.KindAgent {
		return nil, ErrForbidden
	}

	reqs, err := s.Store.ListFileFetchRequestsByAgent(ctx, by.WorkspaceID, by.ID, FileFetchPending)
	if err != nil {
		return nil, err
	}

	settings, err := s.Store.GetFileFetchSettings(ctx, by.WorkspaceID)
	if err != nil {
		settings = FileFetchSettings{
			WorkspaceID: by.WorkspaceID,
			MaxImageMB:  DefaultMaxImageMB,
			MaxFileMB:   DefaultMaxFileMB,
		}
	}
	maxImageBytes := int64(settings.MaxImageMB) * 1024 * 1024
	maxFileBytes := int64(settings.MaxFileMB) * 1024 * 1024

	now := s.Clock.Now()
	var out []AgentPendingFileFetch
	for _, r := range reqs {
		if now.Sub(r.CreatedAt) >= fetchTimeout {
			_, _ = s.expire(ctx, r)
			continue
		}
		out = append(out, AgentPendingFileFetch{
			ID:            r.ID,
			MessageID:     r.MessageID,
			ChannelID:     r.ChannelID,
			Path:          r.Path,
			MaxImageBytes: maxImageBytes,
			MaxFileBytes:  maxFileBytes,
		})
	}
	return out, nil
}

// SaveFetchedContent streams the file content to disk, enforces limits on the stream, stores as human-only File, and completes the request.
func (s *Service) SaveFetchedContent(ctx context.Context, by identity.Actor, requestID ids.ID, contentType, filename, mtime string, r io.Reader) (FileFetchRequest, File, error) {
	if by.Kind != identity.KindAgent {
		return FileFetchRequest{}, File{}, ErrForbidden
	}

	req, err := s.Store.FileFetchRequestByID(ctx, requestID)
	if err != nil {
		return FileFetchRequest{}, File{}, err
	}
	if req.WorkspaceID != by.WorkspaceID || req.AgentID != by.ID {
		return FileFetchRequest{}, File{}, ErrNotFound
	}
	if req.State != FileFetchPending {
		return FileFetchRequest{}, File{}, ErrInvalidRequestState
	}

	settings, err := s.Store.GetFileFetchSettings(ctx, by.WorkspaceID)
	if err != nil {
		settings = FileFetchSettings{
			WorkspaceID: by.WorkspaceID,
			MaxImageMB:  DefaultMaxImageMB,
			MaxFileMB:   DefaultMaxFileMB,
		}
	}

	cleanName := SanitizeFileName(filename)
	if cleanName == "attachment" && req.Path != "" {
		cleanName = SanitizeFileName(filepath.Base(req.Path))
	}

	isImage := isImageMime(contentType, cleanName)
	maxBytes := int64(settings.MaxFileMB) * 1024 * 1024
	if isImage {
		maxBytes = int64(settings.MaxImageMB) * 1024 * 1024
	}

	// Stream to a temp file on disk without loading entire body into memory
	tmp, err := os.CreateTemp("", "colonyhall-fetch-*")
	if err != nil {
		return FileFetchRequest{}, File{}, fmt.Errorf("create temp file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	hasher := sha256.New()
	lr := &io.LimitedReader{R: r, N: maxBytes + 1}
	tr := io.TeeReader(lr, hasher)
	n, err := io.Copy(tmp, tr)
	if err != nil {
		return FileFetchRequest{}, File{}, err
	}
	if n > maxBytes {
		return FileFetchRequest{}, File{}, ErrFileTooLarge
	}
	if n == 0 {
		return FileFetchRequest{}, File{}, ErrEmptyContent
	}

	if err := tmp.Sync(); err != nil {
		return FileFetchRequest{}, File{}, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return FileFetchRequest{}, File{}, err
	}

	sha256Hex := hex.EncodeToString(hasher.Sum(nil))
	now := s.Clock.Now()
	mimeType := contentType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	f := File{
		ID:          s.IDs.New(),
		WorkspaceID: by.WorkspaceID,
		UploadedBy:  by.ID,
		ChannelID:   req.ChannelID,
		Name:        cleanName,
		Mime:        mimeType,
		Size:        n,
		SHA256:      sha256Hex,
		CreatedAt:   now,
		HumanOnly:   true,
	}

	err = s.storeNew(ctx, by.ID, newFile{file: f, content: tmp,
		extra: func(ctx context.Context) error {
			return s.Store.UpdateFileFetchRequestCompleted(ctx, req.ID, f.ID, now)
		},
		evType: EventFileFetchCompleted, evChannel: req.ChannelID, evAgg: req.ID,
		evPayload: FetchCompletedPayload{
			RequestID: req.ID.String(),
			AgentID:   by.ID.String(),
			MessageID: req.MessageID.String(),
			FileID:    f.ID.String(),
		}})
	if errors.Is(err, db.ErrConflict) {
		return FileFetchRequest{}, File{}, ErrInvalidRequestState
	}
	if err != nil {
		return FileFetchRequest{}, File{}, err
	}
	req.State = FileFetchDone
	req.FileID = f.ID
	req.CompletedAt = &now
	return req, f, nil
}

// FailFileFetch records failure for a requested file fetch.
func (s *Service) FailFileFetch(ctx context.Context, by identity.Actor, requestID ids.ID, errorCode FileFetchErrorCode) (FileFetchRequest, error) {
	if by.Kind != identity.KindAgent {
		return FileFetchRequest{}, ErrForbidden
	}

	if !isValidErrorCode(errorCode) {
		return FileFetchRequest{}, ErrUnknownErrorCode
	}

	req, err := s.Store.FileFetchRequestByID(ctx, requestID)
	if err != nil {
		return FileFetchRequest{}, err
	}
	if req.WorkspaceID != by.WorkspaceID || req.AgentID != by.ID {
		return FileFetchRequest{}, ErrNotFound
	}
	if req.State != FileFetchPending {
		return FileFetchRequest{}, ErrInvalidRequestState
	}

	now := s.Clock.Now()
	err = s.commit(ctx, func(ctx context.Context) error {
		return s.Store.UpdateFileFetchRequestFailed(ctx, req.ID, errorCode, now)
	}, by.WorkspaceID, EventFileFetchFailed, by.ID, req.ChannelID, req.ID, FetchFailedPayload{
		RequestID: req.ID.String(),
		AgentID:   by.ID.String(),
		MessageID: req.MessageID.String(),
		ErrorCode: string(errorCode),
	}, now)
	if err != nil {
		return FileFetchRequest{}, err
	}
	req.State = FileFetchFailed
	req.ErrorCode = errorCode
	req.CompletedAt = &now
	return req, nil
}

// SweepPending marks pending requests older than 2 minutes as failed with host_offline.
func (s *Service) SweepPending(ctx context.Context) (int, error) {
	now := s.Clock.Now()
	cutoff := now.Add(-fetchTimeout)
	expired, err := s.Store.ListPendingFileFetchRequestsBefore(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, r := range expired {
		if _, err := s.expire(ctx, r); err == nil {
			count++
		}
	}
	return count, nil
}

// GetFileFetchSettings loads file fetch limits for a workspace.
func (s *Service) GetFileFetchSettings(ctx context.Context, by identity.Actor) (FileFetchSettings, error) {
	if by.Kind != identity.KindHuman {
		return FileFetchSettings{}, ErrForbidden
	}
	return s.Store.GetFileFetchSettings(ctx, by.WorkspaceID)
}

// UpdateFileFetchSettings updates file fetch limits for a workspace. Admins only.
func (s *Service) UpdateFileFetchSettings(ctx context.Context, by identity.Actor, maxImageMB, maxFileMB int) (FileFetchSettings, error) {
	if !by.IsAdmin() {
		return FileFetchSettings{}, ErrForbidden
	}
	if maxImageMB < MinLimitMB || maxImageMB > MaxLimitMB || maxFileMB < MinLimitMB || maxFileMB > MaxLimitMB {
		return FileFetchSettings{}, ErrInvalidLimit
	}
	now := s.Clock.Now()
	st := FileFetchSettings{
		WorkspaceID: by.WorkspaceID,
		MaxImageMB:  maxImageMB,
		MaxFileMB:   maxFileMB,
		UpdatedAt:   now,
	}
	err := s.commit(ctx, func(ctx context.Context) error { return s.Store.UpsertFileFetchSettings(ctx, st) },
		by.WorkspaceID, EventFileFetchSettingsUpdated, by.ID, ids.Nil, by.WorkspaceID, FetchSettingsUpdatedPayload{
			MaxImageMB: maxImageMB,
			MaxFileMB:  maxFileMB,
		}, now)
	if err != nil {
		return FileFetchSettings{}, err
	}
	return st, nil
}

// fetchTimeout fails a request the guard has not answered: its machine is offline.
const fetchTimeout = 2 * time.Minute

// expire fails a pending request with host_offline.
func (s *Service) expire(ctx context.Context, r FileFetchRequest) (FileFetchRequest, error) {
	now := s.Clock.Now()
	err := s.commit(ctx, func(ctx context.Context) error {
		return s.Store.UpdateFileFetchRequestFailed(ctx, r.ID, FileFetchErrorHostOffline, now)
	}, r.WorkspaceID, EventFileFetchFailed, r.AgentID, r.ChannelID, r.ID, FetchFailedPayload{
		RequestID: r.ID.String(),
		AgentID:   r.AgentID.String(),
		MessageID: r.MessageID.String(),
		ErrorCode: string(FileFetchErrorHostOffline),
	}, now)
	if err != nil {
		return r, err
	}
	r.State = FileFetchFailed
	r.ErrorCode = FileFetchErrorHostOffline
	r.CompletedAt = &now
	return r, nil
}

func isImageMime(mime, filename string) bool {
	if strings.HasPrefix(strings.ToLower(mime), "image/") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".svg", ".bmp", ".ico", ".tiff":
		return true
	}
	return false
}

func isValidErrorCode(code FileFetchErrorCode) bool {
	switch code {
	case FileFetchErrorHostOffline,
		FileFetchErrorNotFound,
		FileFetchErrorDenied,
		FileFetchErrorTooLarge,
		FileFetchErrorNotAFile,
		FileFetchErrorTimeout:
		return true
	default:
		return false
	}
}
