// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package httpapi exposes sessions over REST (§19.12).
package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/platform/ids"
)

func init() {
	httpx.RegisterForbidden(sessions.ErrForbidden)
	httpx.RegisterStatus(http.StatusNotFound, sessions.ErrNotFound, sessions.ErrThreadNotFound, sessions.ErrAgentNotFound)
	httpx.RegisterProblemType(http.StatusBadRequest, "invalid_name", sessions.ErrInvalidName)
	httpx.RegisterProblemType(http.StatusConflict, "name_taken", sessions.ErrNameTaken)
	httpx.RegisterProblemType(http.StatusBadRequest, "invalid_transition", sessions.ErrInvalidTransition)
	httpx.RegisterProblemType(http.StatusBadRequest, "missing_field", sessions.ErrMissingField)
	httpx.RegisterProblemType(http.StatusBadRequest, "invalid_field", sessions.ErrInvalidField)
	httpx.RegisterProblemType(http.StatusBadRequest, "secret_detected", sessions.ErrSecretDetected)
	httpx.RegisterProblemType(http.StatusConflict, "version_conflict", sessions.ErrVersionConflict)
	httpx.RegisterProblemType(http.StatusConflict, "status_owned_by_work", sessions.ErrStatusOwnedByWork)
	httpx.RegisterProblemType(http.StatusBadRequest, "goal_change_requires_log", sessions.ErrGoalChangeNeedsLog)
	httpx.RegisterProblemType(http.StatusBadRequest, "invalid_log", sessions.ErrInvalidLog)
	httpx.RegisterProblemType(http.StatusConflict, "promotion_handled", sessions.ErrPromotionHandled)
	httpx.RegisterProblemType(http.StatusConflict, "session_closed", sessions.ErrSessionClosed)
}

func uuidPtr(id *ids.ID) *uuid.UUID {
	if id == nil || *id == ids.Nil {
		return nil
	}
	u := uuid.UUID(*id)
	return &u
}

func toAPISession(s sessions.Session) apispec.Session {
	return apispec.Session{
		Id:                uuid.UUID(s.ID),
		WorkspaceId:       uuid.UUID(s.WorkspaceID),
		ThreadRootId:      uuid.UUID(s.ThreadRootID),
		OwnerAgentId:      uuid.UUID(s.OwnerAgentID),
		Name:              s.Name,
		Unnamed:           s.Unnamed,
		PlanId:            uuidPtr(s.PlanID),
		WorkItemId:        uuidPtr(s.WorkItemID),
		ProjectId:         uuidPtr(s.ProjectID),
		Status:            apispec.SessionStatus(s.Status),
		PreviousStatus:    httpx.Ptr(s.PreviousStatus),
		BlockerWaitingFor: httpx.Ptr(s.BlockerWaitingFor),
		BlockerRef:        httpx.Ptr(s.BlockerRef),
		Goal:              httpx.Ptr(s.Goal),
		CurrentVersion:    s.CurrentVersion,
		Stale:             s.Stale,
		HandoverFromId:    uuidPtr(s.HandoverFromID),
		HandoverToId:      uuidPtr(s.HandoverToID),
		HandoverPending:   s.HandoverPending,
		CreatedAt:         s.CreatedAt,
		UpdatedAt:         s.UpdatedAt,
	}
}

func toAPIState(st sessions.StateVersion) apispec.SessionStateVersion {
	var blocker *apispec.SessionBlocker
	if st.Blocker != nil {
		blocker = &apispec.SessionBlocker{
			Text:       st.Blocker.Text,
			WaitingFor: httpx.Ptr(st.Blocker.WaitingFor),
			Ref:        httpx.Ptr(st.Blocker.Ref),
		}
	}
	links := make([]apispec.SessionLink, len(st.Links))
	for i, l := range st.Links {
		links[i] = apispec.SessionLink{Kind: l.Kind, Ref: l.Ref}
	}
	prog := st.Progress
	if prog == nil {
		prog = []string{}
	}
	next := st.Next
	if next == nil {
		next = []string{}
	}
	return apispec.SessionStateVersion{
		Id:              uuid.UUID(st.ID),
		SessionId:       uuid.UUID(st.SessionID),
		Version:         st.Version,
		Goal:            st.Goal,
		Status:          apispec.SessionStateVersionStatus(st.Status),
		Progress:        prog,
		Blocker:         blocker,
		Next:            next,
		Links:           links,
		Notes:           st.Notes,
		RunId:           httpx.Ptr(st.RunID),
		UpdatedById:     uuid.UUID(st.UpdatedByID),
		UpdatedByHandle: st.UpdatedByHandle,
		CreatedAt:       st.CreatedAt,
	}
}

func toAPILog(e sessions.LogEntry) apispec.SessionLogEntry {
	refs := e.Refs
	if refs == nil {
		refs = []string{}
	}
	return apispec.SessionLogEntry{
		Id:                 uuid.UUID(e.ID),
		SessionId:          uuid.UUID(e.SessionID),
		Seq:                e.Seq,
		Kind:               apispec.SessionLogEntryKind(e.Kind),
		Decision:           e.Decision,
		Rationale:          e.Rationale,
		Alternatives:       e.Alternatives,
		Refs:               refs,
		ByActorId:          uuidPtr(e.ByActorID),
		ByLabel:            e.ByLabel,
		Promote:            e.Promote,
		PromotionState:     e.PromotionState,
		PromotedDecisionId: uuidPtr(e.PromotedDecisionID),
		CreatedAt:          e.CreatedAt,
	}
}

func toAPINameHistory(h sessions.NameHistory) apispec.SessionNameHistory {
	return apispec.SessionNameHistory{
		Id:          uuid.UUID(h.ID),
		SessionId:   uuid.UUID(h.SessionID),
		OldName:     h.OldName,
		NewName:     h.NewName,
		ChangedById: uuid.UUID(h.ChangedByID),
		CreatedAt:   h.CreatedAt,
	}
}

// Register mounts the sessions REST endpoints on mux. When enabled is false, routes still
// require authentication (so cross-tenant checks return 401) and answer 404 Not Found.
func Register(mux *http.ServeMux, svc *sessions.Service, auth identity.RequestAuthenticator, enabled bool) {
	wrap := func(h http.HandlerFunc) http.Handler {
		return httpx.RequireAuth(auth, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !enabled {
				httpx.Error(w, r, sessions.ErrNotFound)
				return
			}
			h(w, r)
		}))
	}

	mux.Handle("GET /api/v1/sessions", wrap(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		status := strings.TrimSpace(q.Get("status"))
		if !sessions.ValidateStatusFilter(status) {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid status filter"})
			return
		}
		filter := sessions.ListFilter{
			Status:       status,
			Query:        q.Get("q"),
			IncludeClose: q.Get("include_closed") == "true",
		}
		if v := strings.TrimSpace(q.Get("agent_id")); v != "" {
			id, err := ids.Parse(v)
			if err != nil {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid agent_id"})
				return
			}
			filter.AgentID = &id
		}
		if v := strings.TrimSpace(q.Get("project_id")); v != "" {
			id, err := ids.Parse(v)
			if err != nil {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid project_id"})
				return
			}
			filter.ProjectID = &id
		}
		if v := strings.TrimSpace(q.Get("plan_id")); v != "" {
			id, err := ids.Parse(v)
			if err != nil {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid plan_id"})
				return
			}
			filter.PlanID = &id
		}
		if v := strings.TrimSpace(q.Get("limit")); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 200 {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "limit must be 1..200"})
				return
			}
			filter.Limit = n
		}
		list, err := svc.ListSessions(r.Context(), httpx.Actor(r), filter)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.SessionListResponse{Sessions: make([]apispec.Session, len(list))}
		for i, s := range list {
			out.Sessions[i] = toAPISession(s)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/sessions/context", wrap(func(w http.ResponseWriter, r *http.Request) {
		threadStr := strings.TrimSpace(r.URL.Query().Get("thread"))
		threadID, err := ids.Parse(threadStr)
		if err != nil {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "thread must be a UUID"})
			return
		}
		gctx, err := svc.GuardContextForThread(r.Context(), httpx.Actor(r), threadID, r.URL.Query().Get("run"))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		recent := make([]apispec.SessionLogEntry, len(gctx.RecentLog))
		for i, e := range gctx.RecentLog {
			recent[i] = toAPILog(e)
		}
		since := gctx.Since
		if since == nil {
			since = []string{}
		}
		var latest *apispec.SessionStateVersion
		if gctx.LatestState != nil {
			v := toAPIState(*gctx.LatestState)
			latest = &v
		}
		httpx.JSON(w, http.StatusOK, apispec.SessionContextResponse{
			Session:     toAPISession(gctx.Session),
			LatestState: latest,
			RecentLog:   recent,
			TotalLog:    gctx.TotalLog,
			Since:       since,
			PromptBlock: gctx.PromptBlock,
			ReadOnlyMd:  gctx.ReadOnlyMD,
		})
	}))

	mux.Handle("POST /api/v1/sessions/ensure", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.EnsureSessionRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		sess, created, err := svc.EnsureForThread(r.Context(), httpx.Actor(r), ids.ID(in.ThreadRootId), httpx.Deref(in.Goal, ""))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.EnsureSessionResponse{
			Session: toAPISession(sess),
			Created: created,
		})
	}))

	mux.Handle("GET /api/v1/threads/{threadId}/sessions", wrap(func(w http.ResponseWriter, r *http.Request) {
		threadID, ok := httpx.PathID(w, r, "threadId")
		if !ok {
			return
		}
		list, err := svc.ListByThread(r.Context(), httpx.Actor(r), threadID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.SessionListResponse{Sessions: make([]apispec.Session, len(list))}
		for i, s := range list {
			out.Sessions[i] = toAPISession(s)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/sessions/{sessionId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		d, err := svc.GetDetail(r.Context(), httpx.Actor(r), sessID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		versions := make([]apispec.SessionStateVersion, len(d.Versions))
		for i, v := range d.Versions {
			versions[i] = toAPIState(v)
		}
		logs := make([]apispec.SessionLogEntry, len(d.Log))
		for i, e := range d.Log {
			logs[i] = toAPILog(e)
		}
		hist := make([]apispec.SessionNameHistory, len(d.NameHistory))
		for i, h := range d.NameHistory {
			hist[i] = toAPINameHistory(h)
		}
		var latest *apispec.SessionStateVersion
		if d.LatestState != nil {
			v := toAPIState(*d.LatestState)
			latest = &v
		}
		httpx.JSON(w, http.StatusOK, apispec.SessionDetail{
			Session:     toAPISession(d.Session),
			LatestState: latest,
			Versions:    versions,
			Log:         logs,
			NameHistory: hist,
		})
	}))

	mux.Handle("GET /api/v1/sessions/{sessionId}/log", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		var since *time.Time
		if v := strings.TrimSpace(r.URL.Query().Get("since")); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid since timestamp"})
				return
			}
			since = &t
		}
		limit := 0
		if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 500 {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "limit must be 1..500"})
				return
			}
			limit = n
		}
		entries, err := svc.ReadLog(r.Context(), httpx.Actor(r), &sessID, nil, since, limit)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.SessionLogResponse{Entries: make([]apispec.SessionLogEntry, len(entries))}
		for i, e := range entries {
			out.Entries[i] = toAPILog(e)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/sessions/{sessionId}/since", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		lines, err := svc.Since(r.Context(), httpx.Actor(r), sessID, r.URL.Query().Get("run"))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		if lines == nil {
			lines = []string{}
		}
		httpx.JSON(w, http.StatusOK, apispec.SessionSinceResponse{Lines: lines})
	}))

	mux.Handle("PATCH /api/v1/sessions/{sessionId}/name", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		var in apispec.RenameSessionRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		sess, err := svc.Rename(r.Context(), httpx.Actor(r), sessID, in.Name)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toAPISession(sess))
	}))

	mux.Handle("POST /api/v1/sessions/{sessionId}/handover", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		var in apispec.HandoverSessionRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		oldS, newS, err := svc.Handover(r.Context(), httpx.Actor(r), &sessID, nil, ids.ID(in.ToAgentId), httpx.Deref(in.Note, ""))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.HandoverSessionResponse{
			OldSession: toAPISession(oldS),
			NewSession: toAPISession(newS),
		})
	}))

	mux.Handle("POST /api/v1/sessions/{sessionId}/pause", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		pause := true
		if r.ContentLength > 0 {
			var in apispec.PauseSessionRequest
			if err := httpx.Decode(r, &in); err != nil {
				httpx.Error(w, r, err)
				return
			}
			if in.Pause != nil {
				pause = *in.Pause
			}
		}
		sess, err := svc.Pause(r.Context(), httpx.Actor(r), sessID, pause)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toAPISession(sess))
	}))

	mux.Handle("POST /api/v1/sessions/{sessionId}/takeover", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		b, err := svc.TakeOver(r.Context(), httpx.Actor(r), sessID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.TakeoverSessionResponse{
			Session:  toAPISession(b.Session),
			Markdown: b.Markdown,
		})
	}))

	mux.Handle("POST /api/v1/sessions/{sessionId}/stale", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		sess, err := svc.MarkStale(r.Context(), httpx.Actor(r), sessID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toAPISession(sess))
	}))

	mux.Handle("POST /api/v1/sessions/{sessionId}/run-failed", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		var errorID string
		if r.ContentLength > 0 {
			var in apispec.RunFailedSessionRequest
			if err := httpx.Decode(r, &in); err != nil {
				httpx.Error(w, r, err)
				return
			}
			errorID = httpx.Deref(in.ErrorId, "")
		}
		entry, err := svc.RecordRunFailed(r.Context(), httpx.Actor(r), sessID, errorID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toAPILog(entry))
	}))

	mux.Handle("POST /api/v1/sessions/{sessionId}/log/{entryId}/promote", wrap(func(w http.ResponseWriter, r *http.Request) {
		sessID, ok := httpx.PathID(w, r, "sessionId")
		if !ok {
			return
		}
		entryID, ok := httpx.PathID(w, r, "entryId")
		if !ok {
			return
		}
		var in apispec.PromoteSessionLogRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		entry, err := svc.PromoteLogEntry(r.Context(), httpx.Actor(r), sessID, entryID, in.Approve)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toAPILog(entry))
	}))
}
