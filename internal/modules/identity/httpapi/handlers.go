// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package httpapi exposes the identity module over REST.
// Request and response shapes come from api/openapi.yaml (internal/apispec).
package httpapi

import (
	"mime"
	"net/http"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/systext"
)

func init() {
	httpx.RegisterProblemType(http.StatusConflict, "agent_config_immutable", identity.ErrAgentConfigImmutable)
	httpx.RegisterValidation(identity.ErrNotAnAgent, identity.ErrInvalidOwner)
	httpx.RegisterValidation(identity.ErrInvalidHandle, identity.ErrInvalidKind, identity.ErrInvalidRole, identity.ErrInvalidAgentRole, identity.ErrWeakPassword,
		identity.ErrWorkspaceRequired, identity.ErrInvalidState, identity.ErrInvalidTimezone,
		identity.ErrInvalidDescription, identity.ErrInvalidStatusText, identity.ErrInvalidDisplayName, identity.ErrInvalidAvatarEmoji, identity.ErrInvalidColor, identity.ErrInvalidEmoji,
		identity.ErrInvalidLanguage)
	httpx.RegisterStatus(http.StatusUnauthorized, identity.ErrBadCredentials)
	httpx.RegisterStatus(http.StatusTooManyRequests, identity.ErrTooManyAttempts)
	httpx.RegisterForbidden(identity.ErrHalted, identity.ErrHumansOnly, identity.ErrEmojiForbidden)
	// Round 51: workspaces, invites and suspension.
	httpx.RegisterProblemType(http.StatusGone, "invite_invalid", identity.ErrInviteInvalid)
	httpx.RegisterProblemType(http.StatusGone, "break_glass_invalid", identity.ErrBreakGlassInvalid)
	httpx.RegisterProblemType(http.StatusConflict, "workspace_not_active", identity.ErrWorkspaceNotActive)
	httpx.RegisterProblemType(http.StatusConflict, "has_owner", identity.ErrHasOwner)
	httpx.RegisterProblemType(http.StatusConflict, "slug_taken", identity.ErrSlugTaken)
	httpx.RegisterValidation(identity.ErrInvalidSlug, identity.ErrInvalidWorkspaceName, identity.ErrInvalidReason)
}

func tokenToAPI(t identity.Token) apispec.Token {
	out := apispec.Token{Id: t.ID, ActorId: t.ActorID, Label: t.Label, CreatedAt: t.CreatedAt, RevokedAt: t.RevokedAt, LastUsedAt: t.LastUsedAt}
	if t.Prefix != "" {
		out.Prefix = &t.Prefix
	}
	return out
}

// WorkspaceStatus is the part of the status every actor sees.
func WorkspaceStatus(w identity.Workspace) apispec.AdminStatus {
	st := apispec.AdminStatus{EmergencyStop: apispec.EmergencyStop{Active: w.EmergencyStopAt != nil, Since: w.EmergencyStopAt}}
	if w.EmergencyStopAt != nil {
		st.EmergencyStop.By = &w.EmergencyStopBy
	}
	return st
}

// LanguageSettings is the API view of the workspace's chat text language.
func LanguageSettings(w identity.Workspace) apispec.LanguageSettings {
	return apispec.LanguageSettings{Language: apispec.WorkspaceLanguage(systext.Normalize(w.Language))}
}

// Options configures the identity routes.
type Options struct {
	// SecureCookies marks the session cookie Secure (HTTPS only).
	// Enable it everywhere except plain-HTTP local development.
	SecureCookies bool
}

// ToAPI converts an actor to its API shape.
func ToAPI(a identity.Actor) apispec.Actor {
	var desc, emoji, tz, status *string
	if a.Description != "" {
		desc = &a.Description
	}
	if a.AvatarEmoji != "" {
		emoji = &a.AvatarEmoji
	}
	if a.Timezone != "" {
		tz = &a.Timezone
	}
	if a.StatusText != "" {
		status = &a.StatusText
	}
	var owner *ids.ID
	if a.OwnerID != ids.Nil {
		o := a.OwnerID
		owner = &o
	}
	var agentRole *apispec.FocusAgentRole
	if a.Kind == identity.KindAgent && a.AgentRole != "" && a.AgentRole != "general" {
		r := apispec.FocusAgentRole(a.AgentRole)
		agentRole = &r
	}
	return apispec.Actor{
		OwnerId:        owner,
		Id:             a.ID,
		Kind:           apispec.ActorKind(a.Kind),
		Handle:         a.Handle,
		DisplayName:    a.DisplayName,
		Role:           apispec.Role(a.Role),
		AgentRole:      agentRole,
		State:          a.State,
		CreatedAt:      a.CreatedAt,
		Description:    desc,
		AvatarEmoji:    emoji,
		Timezone:       tz,
		StatusText:     status,
		Color:          hue(a.Color),
		EffectiveColor: hue(a.EffectiveColor),
		ArchivedAt:     a.ArchivedAt,
	}
}

func hue(c string) *apispec.Hue {
	if c == "" {
		return nil
	}
	h := apispec.Hue(c)
	return &h
}

// meToAPI is ToAPI plus the computed halted flag, which is only known for
// the actor making the request.
func meToAPI(a identity.Actor) apispec.Actor {
	out := ToAPI(a)
	out.Halted = &a.Halted
	return out
}

// Register mounts the identity routes on mux.
func Register(mux *http.ServeMux, svc *identity.Service, opt Options) {
	auth := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(svc, h) }

	// No Domain attribute: the cookie belongs to this host (subdomain) only.
	setCookie := func(w http.ResponseWriter, r *http.Request, value string, expires time.Time) {
		http.SetCookie(w, &http.Cookie{
			Name: httpx.SessionCookieName(r), Value: value, Path: "/", Expires: expires,
			HttpOnly: true, Secure: opt.SecureCookies, SameSite: http.SameSiteLaxMode,
		})
	}

	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		// Requiring JSON blocks cross-site HTML form posts (login CSRF).
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "Content-Type must be application/json"})
			return
		}
		var in apispec.LoginRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		a, sess, secret, err := svc.Login(r.Context(), identity.LoginInput{
			Handle: in.Handle, Password: in.Password, Workspace: httpx.Deref(in.Workspace, ""), UserAgent: r.UserAgent(),
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		setCookie(w, r, secret, sess.ExpiresAt)
		httpx.JSON(w, http.StatusOK, apispec.SessionInfo{Actor: ToAPI(a), CsrfToken: sess.CSRFToken})
	})

	// Round 51: the owner's one-time invite (multi-tenant mode). The token
	// comes in the body; the service checks it belongs to this subdomain.
	mux.HandleFunc("POST /api/v1/invites/lookup", func(w http.ResponseWriter, r *http.Request) {
		var in apispec.InviteTokenRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		ws, inv, err := svc.InviteInfo(r.Context(), in.Token)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.InviteInfo{WorkspaceName: ws.Name, ExpiresAt: inv.ExpiresAt})
	})
	mux.HandleFunc("POST /api/v1/invites/accept", func(w http.ResponseWriter, r *http.Request) {
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "Content-Type must be application/json"})
			return
		}
		var in apispec.AcceptInviteRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		a, sess, secret, err := svc.AcceptInvite(r.Context(), in.Token, identity.AcceptInviteInput{Handle: in.Handle,
			DisplayName: httpx.Deref(in.DisplayName, ""), Password: in.Password, UserAgent: r.UserAgent()})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		setCookie(w, r, secret, sess.ExpiresAt)
		httpx.JSON(w, http.StatusOK, apispec.SessionInfo{Actor: ToAPI(a), CsrfToken: sess.CSRFToken})
	})

	// Round 51b: the operator's break-glass access, from the customer's side.
	mux.HandleFunc("POST /api/v1/break-glass/redeem", func(w http.ResponseWriter, r *http.Request) {
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "Content-Type must be application/json"})
			return
		}
		var in apispec.RedeemBreakGlassRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		a, sess, secret, err := svc.RedeemBreakGlass(r.Context(), in.Token, r.UserAgent())
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		setCookie(w, r, secret, sess.ExpiresAt)
		httpx.JSON(w, http.StatusOK, sessionInfo(a, sess.CSRFToken))
	})

	mux.Handle("GET /api/v1/workspace/break-glass", auth(func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.ListBreakGlass(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, BreakGlassListToAPI(list, svc.Clock.Now()))
	}))

	mux.Handle("DELETE /api/v1/workspace/break-glass/{breakGlassId}", auth(func(w http.ResponseWriter, r *http.Request) {
		id, err := ids.Parse(r.PathValue("breakGlassId"))
		if err != nil {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "breakGlassId must be a UUID"})
			return
		}
		by := httpx.Actor(r)
		if err := svc.CloseBreakGlass(r.Context(), &by, by.WorkspaceID, id); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("POST /api/v1/auth/logout", auth(func(w http.ResponseWriter, r *http.Request) {
		if sess, ok := httpx.Session(r); ok {
			if err := svc.Logout(r.Context(), sess.ID); err != nil {
				httpx.Error(w, r, err)
				return
			}
		}
		setCookie(w, r, "", time.Unix(0, 0))
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("GET /api/v1/auth/session", auth(func(w http.ResponseWriter, r *http.Request) {
		csrf := ""
		if sess, ok := httpx.Session(r); ok {
			csrf = sess.CSRFToken
		}
		httpx.JSON(w, http.StatusOK, sessionInfo(httpx.Actor(r), csrf))
	}))

	mux.Handle("GET /api/v1/me", auth(func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, meToAPI(httpx.Actor(r)))
	}))

	// Round 55, part C: the emoji picker's recent and frequent.
	mux.Handle("GET /api/v1/me/emoji", auth(func(w http.ResponseWriter, r *http.Request) {
		recent, frequent, err := svc.EmojiUsage(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.EmojiUsage{Recent: recent, Frequent: frequent})
	}))

	mux.Handle("POST /api/v1/me/emoji", auth(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.EmojiUseRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if err := svc.RecordEmojiUse(r.Context(), httpx.Actor(r), in.Emoji); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("GET /api/v1/actors", auth(func(w http.ResponseWriter, r *http.Request) {
		list := svc.ListActors
		if r.URL.Query().Get("archived") == "true" {
			list = svc.ListActorsWithArchived
		}
		actors, err := list(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ActorList{Actors: make([]apispec.Actor, 0, len(actors))}
		for _, a := range actors {
			out.Actors = append(out.Actors, ToAPI(a))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/actors", auth(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.CreateActorRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		role := identity.Role(httpx.Deref(in.Role, apispec.Member))
		if role == identity.RoleOwner {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "role owner cannot be assigned"})
			return
		}
		a, secret, err := svc.CreateActor(r.Context(), httpx.Actor(r), identity.NewActorInput{
			Kind: identity.Kind(in.Kind), Handle: in.Handle, DisplayName: httpx.Deref(in.DisplayName, ""), Role: role, Password: httpx.Deref(in.Password, ""),
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, apispec.CreateActorResponse{Actor: ToAPI(a), Token: secret})
	}))

	mux.Handle("GET /api/v1/actors/{id}/tokens", auth(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		list, err := svc.ListTokens(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.TokenList{Tokens: make([]apispec.Token, 0, len(list))}
		for _, t := range list {
			out.Tokens = append(out.Tokens, tokenToAPI(t))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/actors/{id}/tokens", auth(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.IssueTokenRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		t, secret, err := svc.IssueToken(r.Context(), httpx.Actor(r), id, httpx.Deref(in.Label, ""))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, apispec.IssueTokenResponse{Token: tokenToAPI(t), Secret: secret})
	}))

	mux.Handle("DELETE /api/v1/tokens/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		if err := svc.RevokeToken(r.Context(), httpx.Actor(r), id); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("PUT /api/v1/actors/{id}/state", auth(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.SetStateRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if err := svc.SetActorState(r.Context(), httpx.Actor(r), id, string(in.State)); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("PATCH /api/v1/actors/{id}/profile", auth(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.UpdateActorProfileRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		updated, err := svc.UpdateProfile(r.Context(), httpx.Actor(r), id, identity.UpdateProfileInput{
			DisplayName: in.DisplayName,
			Description: in.Description,
			AvatarEmoji: in.AvatarEmoji,
			Timezone:    in.Timezone,
			StatusText:  in.StatusText,
			Color:       in.Color,
		})
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, ToAPI(updated))
	}))

	mux.Handle("POST /api/v1/admin/emergency-stop", auth(func(w http.ResponseWriter, r *http.Request) {
		by := httpx.Actor(r)
		if err := svc.EmergencyStop(r.Context(), by); err != nil {
			httpx.Error(w, r, err)
			return
		}
		ws, err := svc.Workspace(r.Context(), by)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, WorkspaceStatus(ws))
	}))

	mux.Handle("GET /api/v1/settings/language", auth(func(w http.ResponseWriter, r *http.Request) {
		ws, err := svc.Workspace(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, LanguageSettings(ws))
	}))

	mux.Handle("PUT /api/v1/settings/language", auth(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.SetLanguageRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		ws, err := svc.SetLanguage(r.Context(), httpx.Actor(r), string(in.Language))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, LanguageSettings(ws))
	}))

	mux.Handle("POST /api/v1/admin/emergency-clear", auth(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.EmergencyClearRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		by := httpx.Actor(r)
		if err := svc.ClearEmergency(r.Context(), by, in.Password); err != nil {
			httpx.Error(w, r, err)
			return
		}
		ws, err := svc.Workspace(r.Context(), by)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, WorkspaceStatus(ws))
	}))

	mux.Handle("PUT /api/v1/actors/{id}/role", auth(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "id")
		if !ok {
			return
		}
		var in apispec.SetRoleRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if err := svc.SetActorRole(r.Context(), httpx.Actor(r), id, identity.Role(in.Role)); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("GET /api/v1/admin/users", auth(func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.ListUsers(r.Context(), httpx.Actor(r))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.UserList{Users: make([]apispec.UserRow, 0, len(list))}
		for _, u := range list {
			out.Users = append(out.Users, apispec.UserRow{Actor: ToAPI(u.Actor), ActiveSessions: u.ActiveSessions, LastLoginAt: u.LastLoginAt, LastActiveAt: u.LastActiveAt})
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("PUT /api/v1/actors/{id}/password", auth(func(w http.ResponseWriter, r *http.Request) {
		id, err := ids.Parse(r.PathValue("id"))
		if err != nil {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "id must be a UUID"})
			return
		}
		var in apispec.SetPasswordRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		var current ids.ID
		if sess, ok := httpx.Session(r); ok {
			current = sess.ID
		}
		if err := svc.SetPassword(r.Context(), httpx.Actor(r), current, id, httpx.Deref(in.CurrentPassword, ""), in.NewPassword); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// sessionInfo is the caller and, for a break-glass session (round 51b),
// the access the app shows in its banner.
func sessionInfo(a identity.Actor, csrf string) apispec.SessionInfo {
	info := apispec.SessionInfo{Actor: ToAPI(a), CsrfToken: csrf}
	if bg := a.BreakGlass; bg != nil {
		info.BreakGlass = &apispec.BreakGlassSession{Id: bg.ID, ExpiresAt: bg.ExpiresAt, OperatorHandle: bg.OperatorHandle}
	}
	return info
}

// BreakGlassListToAPI converts break-glass accesses (the operator API uses
// it too).
func BreakGlassListToAPI(list []identity.BreakGlass, now time.Time) apispec.BreakGlassList {
	out := apispec.BreakGlassList{BreakGlass: make([]apispec.BreakGlass, 0, len(list))}
	for _, b := range list {
		out.BreakGlass = append(out.BreakGlass, BreakGlassToAPI(b, now))
	}
	return out
}

// BreakGlassToAPI converts one access.
func BreakGlassToAPI(b identity.BreakGlass, now time.Time) apispec.BreakGlass {
	x := apispec.BreakGlass{Id: b.ID, OperatorHandle: b.OperatorHandle, Reason: b.Reason, DevMode: b.DevMode,
		OpenedAt: b.OpenedAt, ExpiresAt: b.ExpiresAt, Open: b.Open(now), ClosedAt: b.ClosedAt}
	if b.ClosedBy != "" {
		x.ClosedBy = &b.ClosedBy
	}
	return x
}
