// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package httpapi exposes the conversation module over REST.
// Request and response shapes come from api/openapi.yaml (internal/apispec).
package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

func init() {
	httpx.RegisterValidation(conversation.ErrInvalidName, conversation.ErrInvalidDescription, conversation.ErrEmptyBody, conversation.ErrBodyTooLong,
		conversation.ErrInvalidClientID, conversation.ErrBadThread, conversation.ErrBadEmoji, conversation.ErrBadDM,
		conversation.ErrAgentTooLong, conversation.ErrTooManyMentions, conversation.ErrGroupMention,
		conversation.ErrNothingToAck)
	httpx.RegisterForbidden(conversation.ErrForbidden)
	httpx.RegisterStatus(http.StatusTooManyRequests, conversation.ErrConversationPaused)
	httpx.RegisterStatus(http.StatusConflict, conversation.ErrLastAdmin, conversation.ErrDMUnchangeable)
	httpx.RegisterProblemType(http.StatusConflict, "channel_locked", conversation.ErrChannelLocked)
	httpx.RegisterProblemType(http.StatusConflict, "channel_archived", conversation.ErrChannelArchived)
	httpx.RegisterProblemType(http.StatusConflict, "conversation_archived", conversation.ErrArchivedForYou)
	httpx.RegisterStatus(http.StatusConflict, conversation.ErrNotAgentDM)
	httpx.RegisterValidation(conversation.ErrBadBlocks, conversation.ErrUnknownAction)
	httpx.RegisterValidation(conversation.ErrNothingToUpdate, conversation.ErrBadMuteUntil, conversation.ErrBadChannelKind)
	httpx.RegisterStatus(http.StatusNotFound, conversation.ErrMemberNotFound)
	httpx.RegisterValidation(conversation.ErrPinRetracted, conversation.ErrImportantHumans, conversation.ErrBadNotifyLevel, conversation.ErrAlsoNeedsThread, conversation.ErrForwardRetracted)
	httpx.RegisterForbidden(conversation.ErrPinOwnOnly)
	httpx.RegisterStatus(http.StatusConflict, conversation.ErrPinLimit)
	httpx.RegisterStatus(http.StatusTooManyRequests, conversation.ErrAgentPinLimit)
}

// MessageToAPI converts a message to its API shape.
func MessageToAPI(m conversation.Message) apispec.Message {
	out := apispec.Message{Id: m.ID, ChannelId: m.ChannelID, AuthorId: m.AuthorID,
		ClientMsgId: httpx.Ptr(m.ClientMsgID), Kind: apispec.MessageKind(m.Kind), Body: m.Body,
		ReplyCount: m.ReplyCount, LastReplyAt: m.LastReplyAt, CreatedAt: m.CreatedAt,
		ThreadRootId: httpx.Ptr(m.ThreadRootID), Mentions: m.Mentions,
		DeletedAt: m.DeletedAt, DeletedBy: m.DeletedBy}
	if m.DeletedAt != nil {
		out.Body = "🗑 Visszavonva"
	}
	if m.CompactionID != ids.Nil {
		out.CompactionId = httpx.Ptr(m.CompactionID)
	}
	if m.OriginChannelID != ids.Nil && m.OriginThreadID != ids.Nil {
		out.Origin = &apispec.MessageOrigin{
			ChannelId: m.OriginChannelID,
			Channel:   m.OriginChannel,
			ThreadId:  m.OriginThreadID,
		}
	}
	if m.AnswersMessageID != ids.Nil && m.AnswersChannelID != ids.Nil {
		out.Answers = &apispec.MessageAnswers{
			MessageId: m.AnswersMessageID,
			ChannelId: m.AnswersChannelID,
			AuthorId:  m.AnswersAuthorID,
		}
	}
	if out.Mentions == nil {
		out.Mentions = []ids.ID{}
	}
	if m.Pinned && m.DeletedAt == nil {
		out.Pinned = httpx.Ptr(true)
	}
	if m.Important {
		out.Important = httpx.Ptr(true)
	}
	if len(m.Blocks) > 0 {
		var bs []apispec.MessageBlock
		raw, _ := json.Marshal(m.Blocks)
		if json.Unmarshal(raw, &bs) == nil {
			out.Blocks = &bs
		}
	}
	if m.AlsoInChannel {
		out.AlsoInChannel = httpx.Ptr(true)
	}
	if m.ForwardedFromID != ids.Nil {
		out.ForwardedFromId = httpx.Ptr(m.ForwardedFromID)
	}
	if len(m.ReplyParticipantIDs) > 0 {
		out.ReplyParticipantIds = &m.ReplyParticipantIDs
	}
	if len(m.Reactions) > 0 && m.DeletedAt == nil {
		rs := make([]apispec.ReactionSummary, 0, len(m.Reactions))
		for _, r := range m.Reactions {
			rs = append(rs, apispec.ReactionSummary{Emoji: r.Emoji, Count: r.Count, ActorIds: r.ActorIDs})
		}
		out.Reactions = &rs
	}
	if len(m.Attachments) > 0 && m.DeletedAt == nil {
		atts := make([]apispec.FileAttachment, 0, len(m.Attachments))
		for _, a := range m.Attachments {
			att := apispec.FileAttachment{
				Id:   a.ID,
				Name: a.Name,
				Mime: a.Mime,
				Size: a.Size,
			}
			if a.Deleted {
				att.Deleted = &a.Deleted
			}
			atts = append(atts, att)
		}
		out.Attachments = &atts
	}
	if len(m.LinkCards) > 0 && m.DeletedAt == nil {
		lcs := make([]apispec.LinkCard, 0, len(m.LinkCards))
		for _, lc := range m.LinkCards {
			lcs = append(lcs, apispec.LinkCard{
				Url:    lc.URL,
				Kind:   apispec.LinkCardKind(lc.Kind),
				Title:  lc.Title,
				State:  lc.State,
				Author: httpx.Ptr(lc.Author),
			})
		}
		out.LinkCards = &lcs
	}
	return out
}

func channelToAPI(c conversation.ChannelView) apispec.Channel {
	var desc *string
	if c.Description != "" {
		desc = &c.Description
	}
	out := apispec.Channel{
		Id:                     c.ID,
		Kind:                   apispec.ChannelKind(c.Kind),
		Name:                   c.Name,
		Description:            desc,
		CompactThresholdTokens: c.CompactThresholdTokens,
		IsMember:               c.IsMember,
		Unread:                 c.Unread,
		Mentions:               c.Mentions,
	}
	if c.MemberIDs != nil {
		out.MemberIds = &c.MemberIDs
	}
	out.ArchivedAt = c.ArchivedAt
	out.AgentLockedAt = c.AgentLockedAt
	out.MemberArchivedAt = c.MemberArchivedAt
	if c.Muted {
		out.Muted = httpx.Ptr(true)
		out.MutedUntil = c.MutedUntil
	}
	if c.NotifyLevel != "" {
		out.NotifyLevel = httpx.Ptr(apispec.NotifyLevel(c.NotifyLevel))
	}
	return out
}

func agentDMToAPI(dm conversation.AgentDM) apispec.AgentDm {
	members := dm.MemberIDs
	if members == nil {
		members = []ids.ID{}
	}
	return apispec.AgentDm{ChannelId: dm.Channel.ID, MemberIds: members, ArchivedAt: dm.ArchivedAt}
}

// ChannelToAPI converts a domain Channel to an OpenAPI Channel.
func ChannelToAPI(c conversation.Channel) apispec.Channel {
	var desc *string
	if c.Description != "" {
		desc = &c.Description
	}
	return apispec.Channel{
		Id:                     c.ID,
		Kind:                   apispec.ChannelKind(c.Kind),
		Name:                   c.Name,
		Description:            desc,
		CompactThresholdTokens: c.CompactThresholdTokens,
		ArchivedAt:             c.ArchivedAt,
		AgentLockedAt:          c.AgentLockedAt,
	}
}

// SendResultToAPI converts a send outcome.
func SendResultToAPI(r conversation.SendResult) apispec.SendResult {
	var out apispec.SendResult
	if r.Message != nil {
		m := MessageToAPI(*r.Message)
		out.Message = &m
	}
	if c := r.ConvertedToReaction; c != nil {
		out.ConvertedToReaction = &apispec.Reaction{MessageId: c.MessageID, ActorId: c.ActorID, Emoji: c.Emoji}
	}
	return out
}

// Register mounts the conversation routes on mux. Every route requires auth.
func Register(mux *http.ServeMux, svc *conversation.Service, auth identity.RequestAuthenticator) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(auth, h) }

	mux.Handle("GET /api/v1/channels", wrap(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		list, err := svc.ListChannels(r.Context(), httpx.Actor(r), q.Get("archived") == "true")
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		if q.Get("include_member_archived") != "true" {
			list = conversation.ActiveOnly(list)
		}
		out := apispec.ChannelList{Channels: make([]apispec.Channel, 0, len(list))}
		for _, c := range list {
			out.Channels = append(out.Channels, channelToAPI(c))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/channels", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.CreateChannelRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		kind := conversation.ChannelKind(httpx.Deref(in.Kind, apispec.Public))
		var desc string
		if in.Description != nil {
			desc = *in.Description
		}
		by := httpx.Actor(r)
		members := httpx.Deref(in.MemberIds, nil)
		// Adding members is for admins; refuse before creating anything.
		if len(members) > 0 && !by.IsAdmin() {
			httpx.Error(w, r, conversation.ErrForbidden)
			return
		}
		c, err := svc.CreateChannel(r.Context(), by, in.Name, desc, kind)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		if len(members) > 0 {
			if err := svc.AddMembers(r.Context(), by, c.ID, members, true); err != nil {
				httpx.Error(w, r, err)
				return
			}
		}
		httpx.JSON(w, http.StatusCreated, channelToAPI(conversation.ChannelView{Channel: c, IsMember: true}))
	}))

	mux.Handle("GET /api/v1/channels/{id}", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		v, err := svc.GetChannel(r.Context(), httpx.Actor(r), channelID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, channelToAPI(v))
	}))

	mux.Handle("PATCH /api/v1/channels/{id}", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.UpdateChannelRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		by := httpx.Actor(r)
		if _, err := svc.UpdateChannel(r.Context(), by, channelID, conversation.ChannelUpdate{Name: in.Name, Description: in.Description}); err != nil {
			httpx.Error(w, r, err)
			return
		}
		writeChannel(w, r, svc, channelID)
	}))

	archive := func(on bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			channelID, ok := httpx.PathID(w, r, "id")
			if !ok {
				return
			}
			var err error
			if on {
				_, err = svc.ArchiveChannel(r.Context(), httpx.Actor(r), channelID)
			} else {
				_, err = svc.UnarchiveChannel(r.Context(), httpx.Actor(r), channelID)
			}
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			writeChannel(w, r, svc, channelID)
		}
	}
	mux.Handle("POST /api/v1/channels/{id}/archive", wrap(archive(true)))
	mux.Handle("POST /api/v1/channels/{id}/unarchive", wrap(archive(false)))
	lock := func(on bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			channelID, ok := httpx.PathID(w, r, "id")
			if !ok {
				return
			}
			do := svc.UnlockChannel
			if on {
				do = svc.LockChannel
			}
			if _, err := do(r.Context(), httpx.Actor(r), channelID); err != nil {
				httpx.Error(w, r, err)
				return
			}
			writeChannel(w, r, svc, channelID)
		}
	}
	mux.Handle("POST /api/v1/channels/{id}/lock", wrap(lock(true)))
	mux.Handle("POST /api/v1/channels/{id}/unlock", wrap(lock(false)))

	mux.Handle("PUT /api/v1/channels/{id}/mute", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.MuteRequest
		if r.ContentLength != 0 {
			if err := httpx.Decode(r, &in); err != nil {
				httpx.Error(w, r, err)
				return
			}
		}
		if err := svc.Mute(r.Context(), httpx.Actor(r), channelID, in.Until); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	memberArchive := func(on bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			channelID, ok := httpx.PathID(w, r, "id")
			if !ok {
				return
			}
			do := svc.UnarchiveForMe
			if on {
				do = svc.ArchiveForMe
			}
			v, err := do(r.Context(), httpx.Actor(r), channelID)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusOK, channelToAPI(v))
		}
	}
	mux.Handle("PUT /api/v1/channels/{id}/member-archive", wrap(memberArchive(true)))
	mux.Handle("DELETE /api/v1/channels/{id}/member-archive", wrap(memberArchive(false)))

	mux.Handle("GET /api/v1/agent-dms", wrap(func(w http.ResponseWriter, r *http.Request) {
		dms, err := svc.AgentDMs(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.AgentDmList{Dms: make([]apispec.AgentDm, 0, len(dms))}
		for _, dm := range dms {
			out.Dms = append(out.Dms, agentDMToAPI(dm))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))
	agentDMArchive := func(on bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			channelID, ok := httpx.PathID(w, r, "id")
			if !ok {
				return
			}
			do := svc.UnarchiveAgentDM
			if on {
				do = svc.ArchiveAgentDM
			}
			dm, err := do(r.Context(), httpx.Actor(r), channelID)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusOK, agentDMToAPI(dm))
		}
	}
	mux.Handle("POST /api/v1/agent-dms/{id}/archive", wrap(agentDMArchive(true)))
	mux.Handle("POST /api/v1/agent-dms/{id}/unarchive", wrap(agentDMArchive(false)))

	mux.Handle("PUT /api/v1/channels/{id}/notify", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.NotifyLevelRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if err := svc.SetNotifyLevel(r.Context(), httpx.Actor(r), channelID, conversation.NotifyLevel(in.Level)); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("POST /api/v1/me/channels/read", wrap(func(w http.ResponseWriter, r *http.Request) {
		n, err := svc.MarkAllRead(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.MarkedCount{Marked: n})
	}))

	mux.Handle("DELETE /api/v1/channels/{id}/mute", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		if err := svc.Unmute(r.Context(), httpx.Actor(r), channelID); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("GET /api/v1/me/threads", wrap(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var after *conversation.ThreadCursor
		if c := q.Get("cursor"); c != "" {
			cur, err := parseThreadCursor(c)
			if err != nil {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "cursor is not a next_cursor value"})
				return
			}
			after = &cur
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		page, err := svc.MyThreads(r.Context(), httpx.Actor(r), after, limit, q.Get("unread") == "true")
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.MyThreadPage{Threads: make([]apispec.MyThread, 0, len(page.Threads)), UnreadThreads: page.UnreadThreads}
		for _, t := range page.Threads {
			item := apispec.MyThread{
				Root: MessageToAPI(t.Root), ChannelId: t.Channel.ID, ChannelName: t.Channel.Name,
				ChannelKind: httpx.Ptr(apispec.ChannelKind(t.Channel.Kind)), LastReadAt: t.LastReadAt,
				UnreadReplies: t.UnreadReplies, Mentioned: t.Mentioned,
				LatestReplies: make([]apispec.Message, 0, len(t.LatestReplies)),
			}
			for _, m := range t.LatestReplies {
				item.LatestReplies = append(item.LatestReplies, MessageToAPI(m))
			}
			out.Threads = append(out.Threads, item)
		}
		if page.Next != nil {
			out.NextCursor = httpx.Ptr(formatThreadCursor(*page.Next))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/me/threads/read", wrap(func(w http.ResponseWriter, r *http.Request) {
		n, err := svc.MarkAllThreadsRead(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.MarkedCount{Marked: n})
	}))

	mux.Handle("POST /api/v1/messages/{id}/thread/read", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		if err := svc.MarkThreadRead(r.Context(), httpx.Actor(r), id); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("GET /api/v1/channels/{id}/members", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		members, err := svc.ListMembers(r.Context(), httpx.Actor(r), channelID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ChannelMemberList{
			Members: make([]apispec.ChannelMember, len(members)),
		}
		for i, m := range members {
			out.Members[i] = apispec.ChannelMember{
				ActorId:     m.ActorID,
				Handle:      m.Handle,
				DisplayName: httpx.Ptr(m.DisplayName),
				Kind:        apispec.ActorKind(m.Kind),
				CanWrite:    m.CanWrite,
			}
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/channels/{id}/members", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.AddMemberRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		var actorIDs []ids.ID
		if in.ActorId != nil {
			actorIDs = append(actorIDs, *in.ActorId)
		}
		if in.ActorIds != nil {
			actorIDs = append(actorIDs, *in.ActorIds...)
		}
		if len(actorIDs) == 0 {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "give actor_id or actor_ids"})
			return
		}
		if err := svc.AddMembers(r.Context(), httpx.Actor(r), channelID, actorIDs, httpx.Deref(in.CanWrite, true)); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("PATCH /api/v1/channels/{id}/members/{actorId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		actorID, ok := httpx.PathID(w, r, "actorId")
		if !ok {
			return
		}
		// apispec.UpdateMemberRequest has a plain bool: a missing field
		// must not silently mean "read-only".
		var in struct {
			CanWrite *bool `json:"can_write"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if in.CanWrite == nil {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "can_write is required"})
			return
		}
		m, err := svc.UpdateMember(r.Context(), httpx.Actor(r), channelID, actorID, *in.CanWrite)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.ChannelMember{
			ActorId:     m.ActorID,
			Handle:      m.Handle,
			DisplayName: httpx.Ptr(m.DisplayName),
			Kind:        apispec.ActorKind(m.Kind),
			CanWrite:    m.CanWrite,
		})
	}))

	mux.Handle("DELETE /api/v1/channels/{id}/members/{actorId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		actorID, ok := httpx.PathID(w, r, "actorId")
		if !ok {
			return
		}
		if err := svc.RemoveChannelMember(r.Context(), httpx.Actor(r), channelID, actorID); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("GET /api/v1/channels/{id}/messages", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		before := ids.Nil
		if b := r.URL.Query().Get("before"); b != "" {
			var err error
			if before, err = ids.Parse(b); err != nil {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "before must be a message ID"})
				return
			}
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		msgs, err := svc.ListMessages(r.Context(), httpx.Actor(r), channelID, before, limit)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.MessageList{Messages: make([]apispec.Message, 0, len(msgs))}
		for _, m := range msgs {
			out.Messages = append(out.Messages, MessageToAPI(m))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/channels/{id}/messages", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in struct {
			apispec.SendMessageRequest
			Silent *bool `json:"silent,omitempty"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		actor := httpx.Actor(r)
		if in.Silent != nil && *in.Silent && actor.Kind == identity.KindAgent {
			httpx.Error(w, r, identity.ErrForbidden)
			return
		}
		var fileIDs []ids.ID
		if in.FileIds != nil {
			fileIDs = *in.FileIds
		}
		silent := in.Silent != nil && *in.Silent && actor.Kind != identity.KindAgent
		res, err := svc.SendMessage(r.Context(), actor, conversation.SendInput{
			ChannelID: channelID, ThreadRootID: httpx.Deref(in.ThreadRootId, ids.Nil),
			ClientMsgID: httpx.Deref(in.ClientMsgId, ""), Body: in.Body, Elaborate: httpx.Deref(in.Elaborate, false), Important: httpx.Deref(in.Important, false), AlsoInChannel: httpx.Deref(in.AlsoInChannel, false),
			FileIDs: fileIDs, Silent: silent,
			AnswersMessageID: httpx.Deref(in.AnswersMessageId, ids.Nil),
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		status := http.StatusCreated
		if res.Message == nil {
			status = http.StatusOK
		}
		httpx.JSON(w, status, SendResultToAPI(res))
	}))

	mux.Handle("POST /api/v1/agent/terminal-start", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.TerminalStartRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		actor := httpx.Actor(r)
		if actor.Kind != identity.KindAgent {
			httpx.Error(w, r, identity.ErrForbidden)
			return
		}
		if !terminalName.MatchString(in.Name) {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid terminal name"})
			return
		}
		chID := in.ChannelId
		threadRootID := httpx.Deref(in.ThreadRootId, ids.Nil)
		// The server builds the text: a silent message must not carry free text
		// from an agent.
		body := fmt.Sprintf("🖥 %s elindult", in.Name)
		if cmd := firstLine(httpx.Deref(in.Command, "")); cmd != "" {
			body += ": `" + inertCode(cmd) + "`"
		}
		_, err := svc.SendMessage(r.Context(), actor, conversation.SendInput{
			ChannelID:    chID,
			ThreadRootID: threadRootID,
			Body:         body,
			Silent:       true,
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("POST /api/v1/agent/retract-note", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.RetractNoteRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		actor := httpx.Actor(r)
		if actor.Kind != identity.KindAgent {
			httpx.Error(w, r, identity.ErrForbidden)
			return
		}
		threadRootID := httpx.Deref(in.ThreadRootId, ids.Nil)
		_, err := svc.SendMessage(r.Context(), actor, conversation.SendInput{
			ChannelID:    in.ChannelId,
			ThreadRootID: threadRootID,
			Body:         RetractNoteText,
			Silent:       true,
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("POST /api/v1/agent/ratelimit-note", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.RateLimitNoteRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		actor := httpx.Actor(r)
		if actor.Kind != identity.KindAgent {
			httpx.Error(w, r, identity.ErrForbidden)
			return
		}
		loc, err := time.LoadLocation("Europe/Budapest")
		if err != nil {
			loc = time.UTC
		}
		resetTime := in.ResetsAt.In(loc).Format("15:04")
		var body string
		switch in.Window {
		case apispec.FiveHour:
			body = fmt.Sprintf("⏸ A Claude 5 órás kerete %d%%-on, %s-kor folytatom.", in.Utilization, resetTime)
		case apispec.SevenDay:
			dayNames := map[time.Weekday]string{
				time.Monday:    "hétfőn",
				time.Tuesday:   "kedden",
				time.Wednesday: "szerdán",
				time.Thursday:  "csütörtökön",
				time.Friday:    "pénteken",
				time.Saturday:  "szombaton",
				time.Sunday:    "vasárnap",
			}
			dayName := dayNames[in.ResetsAt.In(loc).Weekday()]
			body = fmt.Sprintf("⏸ A Claude heti kerete %d%%-on, %s %s-kor folytatom.", in.Utilization, dayName, resetTime)
		case apispec.MachineBusy:
			body = "⏳ sorban állok, a gép most foglalt"
		case apispec.AgyQuota, apispec.AgyQuotaRetry:
			model := strings.Map(func(r rune) rune {
				if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
					return -1
				}
				return r
			}, httpx.Deref(in.Model, ""))
			if len([]rune(model)) > 80 || model == "" {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "model must be 1-80 characters"})
				return
			}
			if in.Window == apispec.AgyQuota {
				body = fmt.Sprintf("⏸ Az Antigravity kerete (%s) elfogyott, %s-kor folytatom.", model, resetTime)
			} else {
				body = fmt.Sprintf("⏸ Az Antigravity kerete (%s) elfogyott, %s-kor újrapróbálom.", model, resetTime)
			}
		default:
			body = fmt.Sprintf("⏸ A Claude kerete %d%%-on, %s-kor folytatom.", in.Utilization, resetTime)
		}
		threadRootID := httpx.Deref(in.ThreadRootId, ids.Nil)
		_, err = svc.SendMessage(r.Context(), actor, conversation.SendInput{
			ChannelID:    in.ChannelId,
			ThreadRootID: threadRootID,
			Body:         body,
			Silent:       true,
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("POST /api/v1/dms", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.OpenDMRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		by := httpx.Actor(r)
		c, err := svc.OpenDM(r.Context(), by, in.ActorIds)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		members, err := svc.MemberIDs(r.Context(), c.ID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, channelToAPI(conversation.ChannelView{Channel: c, IsMember: true, MemberIDs: members}))
	}))

	mux.Handle("GET /api/v1/messages/{id}/thread", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		root, replies, err := svc.Thread(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.Thread{Root: MessageToAPI(root), Replies: make([]apispec.Message, 0, len(replies))}
		for _, m := range replies {
			out.Replies = append(out.Replies, MessageToAPI(m))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	reaction := func(add bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id, ok := httpx.PathID(w, r, "id")
			if !ok {
				return
			}
			emoji := r.PathValue("emoji")
			var err error
			if add {
				err = svc.React(r.Context(), httpx.Actor(r), id, emoji)
			} else {
				err = svc.Unreact(r.Context(), httpx.Actor(r), id, emoji)
			}
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}
	pin := func(on bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id, ok := httpx.PathID(w, r, "id")
			if !ok {
				return
			}
			var err error
			if on {
				err = svc.Pin(r.Context(), httpx.Actor(r), id)
			} else {
				err = svc.Unpin(r.Context(), httpx.Actor(r), id)
			}
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}
	mux.Handle("POST /api/v1/messages/{id}/actions", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, err := ids.Parse(r.PathValue("id"))
		if err != nil {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "messageId must be a UUID"})
			return
		}
		var in apispec.MessageActionRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		a, label, err := svc.RecordAction(r.Context(), httpx.Actor(r), id, in.ActionId, httpx.Deref(in.Value, ""))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.MessageActionResult{Id: a.ID, Label: label})
	}))

	mux.Handle("POST /api/v1/messages/{id}/forward", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.ForwardRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		res, err := svc.ForwardMessage(r.Context(), httpx.Actor(r), id, conversation.ForwardInput{ChannelID: in.ChannelId,
			ThreadRootID: httpx.Deref(in.ThreadRootId, ids.Nil), Comment: httpx.Deref(in.Comment, ""), ClientMsgID: httpx.Deref(in.ClientMsgId, "")})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.SendResult{}
		if res.Message != nil {
			m := MessageToAPI(*res.Message)
			out.Message = &m
		}
		httpx.JSON(w, http.StatusCreated, out)
	}))

	mux.Handle("PUT /api/v1/messages/{id}/pin", wrap(pin(true)))
	mux.Handle("DELETE /api/v1/messages/{id}/pin", wrap(pin(false)))

	mux.Handle("GET /api/v1/channels/{id}/pins", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		pins, err := svc.ListPins(r.Context(), httpx.Actor(r), channelID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.PinList{Pins: make([]apispec.PinnedMessage, len(pins))}
		for i, p := range pins {
			out.Pins[i] = apispec.PinnedMessage{Message: MessageToAPI(p.Message), PinnedBy: p.Pin.PinnedBy, PinnedAt: p.Pin.PinnedAt}
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("PUT /api/v1/messages/{id}/reactions/{emoji}", wrap(reaction(true)))
	mux.Handle("DELETE /api/v1/messages/{id}/reactions/{emoji}", wrap(reaction(false)))

	mux.Handle("POST /api/v1/channels/{id}/read", wrap(func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		if err := svc.MarkRead(r.Context(), httpx.Actor(r), channelID); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("POST /api/v1/messages/{id}/retract", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		if err := svc.RetractMessage(r.Context(), httpx.Actor(r), id); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// writeChannel answers with the channel as the caller now sees it.
func writeChannel(w http.ResponseWriter, r *http.Request, svc *conversation.Service, channelID ids.ID) {
	v, err := svc.GetChannel(r.Context(), httpx.Actor(r), channelID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, channelToAPI(v))
}

// A thread cursor is "<last reply, unix nanoseconds>_<root id>".
func formatThreadCursor(c conversation.ThreadCursor) string {
	return strconv.FormatInt(c.LastReplyAt.UnixNano(), 10) + "_" + c.RootID.String()
}

func parseThreadCursor(s string) (conversation.ThreadCursor, error) {
	at, id, ok := strings.Cut(s, "_")
	if !ok {
		return conversation.ThreadCursor{}, fmt.Errorf("bad cursor")
	}
	n, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return conversation.ThreadCursor{}, err
	}
	root, err := ids.Parse(id)
	if err != nil {
		return conversation.ThreadCursor{}, err
	}
	return conversation.ThreadCursor{LastReplyAt: time.Unix(0, n).UTC(), RootID: root}, nil
}

// RetractNoteText is the only text of the guard's note after a retracted
// message stopped a run.
const RetractNoteText = "⏹ Leállítottam: az üzenetet visszavonták."

var terminalName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// firstLine keeps the first line of s, at most 200 characters.
func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}

// inertCode makes agent-supplied text safe inside an inline code span: no
// backtick can close the span, and no @ can become a mention.
func inertCode(s string) string {
	s = strings.ReplaceAll(s, "`", "'")
	return strings.ReplaceAll(s, "@", "@\u200b")
}
