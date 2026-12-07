// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres implements identity.Store on Postgres. SQL lives in
// queries.sql; sqlcgen is generated from it by sqlc.
package postgres

import (
	"context"
	"errors"
	"time"

	"colonyhall/internal/platform/ptr"
	"colonyhall/internal/platform/textutil"

	"github.com/jackc/pgx/v5"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/identity/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements identity.Store.
type Store struct{ DB *db.Postgres }

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

// CreateWorkspace inserts a workspace.
func (s *Store) CreateWorkspace(ctx context.Context, w identity.Workspace) error {
	w = identity.WithDefaults(w)
	err := s.q(ctx).CreateWorkspace(ctx, sqlcgen.CreateWorkspaceParams{ID: w.ID, Name: w.Name, CreatedAt: w.CreatedAt, Slug: w.Slug, State: w.State})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

// CreateActor inserts an actor.
func (s *Store) CreateActor(ctx context.Context, a identity.Actor) error {
	tz := a.Timezone
	if tz == "" {
		tz = identity.DefaultTimezone
	}
	err := s.q(ctx).CreateActor(ctx, sqlcgen.CreateActorParams{
		ID:          a.ID,
		WorkspaceID: a.WorkspaceID,
		Kind:        string(a.Kind),
		Handle:      a.Handle,
		DisplayName: a.DisplayName,
		Role:        string(a.Role),
		State:       a.State,
		CreatedAt:   a.CreatedAt,
		Description: a.Description,
		AvatarEmoji: a.AvatarEmoji,
		Timezone:    tz,
		StatusText:  a.StatusText,
		Color:       textutil.EmptyAsNull(a.Color),
		OwnerID:     ids.NilAsNull(a.OwnerID),
		AgentRole:   roleOrGeneral(a.AgentRole),
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

// ActorByID loads one actor.
func (s *Store) ActorByID(ctx context.Context, id ids.ID) (identity.Actor, error) {
	return one(s.q(ctx).ActorByID(ctx, id))
}

// ActorByHandle loads one actor by @handle.
func (s *Store) ActorByHandle(ctx context.Context, workspaceID ids.ID, handle string) (identity.Actor, error) {
	return one(s.q(ctx).ActorByHandle(ctx, sqlcgen.ActorByHandleParams{WorkspaceID: workspaceID, Handle: handle}))
}

// ActorsByIDs loads several actors, sorted by handle; unknown IDs are skipped.
func (s *Store) ActorsByIDs(ctx context.Context, idList []ids.ID) ([]identity.Actor, error) {
	return many(s.q(ctx).ActorsByIDs(ctx, idList))
}

// ListActors lists every actor in the workspace, sorted by handle.
func (s *Store) ListActors(ctx context.Context, workspaceID ids.ID) ([]identity.Actor, error) {
	return many(s.q(ctx).ListActors(ctx, workspaceID))
}

// CreateToken stores a token hash.
func (s *Store) CreateToken(ctx context.Context, t identity.Token) error {
	return s.q(ctx).CreateToken(ctx, sqlcgen.CreateTokenParams{
		ID: t.ID, ActorID: t.ActorID, TokenHash: t.Hash, Label: t.Label, CreatedAt: t.CreatedAt,
		HostID: ids.NilAsNull(t.HostID), ExpiresAt: t.ExpiresAt, Prefix: textutil.EmptyAsNull(t.Prefix),
	})
}

// TouchToken records a token's use unless it was recorded after notBefore.
func (s *Store) TouchToken(ctx context.Context, hash []byte, at, notBefore time.Time) error {
	return s.q(ctx).TouchToken(ctx, sqlcgen.TouchTokenParams{TokenHash: hash, At: &at, NotBefore: &notBefore})
}

// TouchSession records a session's use unless it was recorded after notBefore.
func (s *Store) TouchSession(ctx context.Context, id ids.ID, at, notBefore time.Time) error {
	return s.q(ctx).TouchSession(ctx, sqlcgen.TouchSessionParams{ID: id, At: &at, NotBefore: &notBefore})
}

// ActorByTokenHash finds the actor owning a non-revoked token.
func (s *Store) ActorByTokenHash(ctx context.Context, hash []byte, now time.Time) (identity.Actor, error) {
	return one(s.q(ctx).ActorByTokenHash(ctx, sqlcgen.ActorByTokenHashParams{TokenHash: hash, Now: now}))
}

// RevokeHostTokens revokes a host's agent tokens.
func (s *Store) RevokeHostTokens(ctx context.Context, hostID, agentID ids.ID, at time.Time) error {
	return s.q(ctx).RevokeHostTokens(ctx, sqlcgen.RevokeHostTokensParams{At: &at, HostID: &hostID, AgentID: ids.NilAsNull(agentID)})
}

func toActor(r sqlcgen.Actor) identity.Actor {
	return identity.Actor{
		ID:          r.ID,
		WorkspaceID: r.WorkspaceID,
		Kind:        identity.Kind(r.Kind),
		Handle:      r.Handle,
		DisplayName: r.DisplayName,
		Role:        identity.Role(r.Role),
		State:       r.State,
		CreatedAt:   r.CreatedAt,
		Description: r.Description,
		AvatarEmoji: r.AvatarEmoji,
		Timezone:    r.Timezone,
		StatusText:  r.StatusText,
		Color:       ptr.Value(r.Color),
		ArchivedAt:  r.ArchivedAt,
		ArchivedBy:  derefID(r.ArchivedBy),
		OwnerID:     derefID(r.OwnerID),
		AgentRole:   r.AgentRole,
	}
}

func roleOrGeneral(r string) string {
	if r == "" {
		return "general"
	}
	return r
}

func derefID(id *ids.ID) ids.ID {
	if id == nil {
		return ids.Nil
	}
	return *id
}

// ListAllActors lists archived actors too.
func (s *Store) ListAllActors(ctx context.Context, workspaceID ids.ID) ([]identity.Actor, error) {
	rows, err := s.q(ctx).ListAllActors(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]identity.Actor, 0, len(rows))
	for _, r := range rows {
		out = append(out, toActor(r))
	}
	return out, nil
}

// ArchiveActor stops and archives the actor.
func (s *Store) ArchiveActor(ctx context.Context, id, by ids.ID, at time.Time) error {
	return s.q(ctx).ArchiveActor(ctx, sqlcgen.ArchiveActorParams{ID: id, By: &by, At: &at})
}

// RevokeActorTokens revokes every API token of the actor.
func (s *Store) RevokeActorTokens(ctx context.Context, actorID ids.ID, at time.Time) error {
	return s.q(ctx).RevokeActorTokens(ctx, sqlcgen.RevokeActorTokensParams{ActorID: actorID, At: &at})
}

func one(r sqlcgen.Actor, err error) (identity.Actor, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Actor{}, db.ErrNotFound
	}
	if err != nil {
		return identity.Actor{}, err
	}
	return toActor(r), nil
}

func many(rows []sqlcgen.Actor, err error) ([]identity.Actor, error) {
	if err != nil {
		return nil, err
	}
	out := make([]identity.Actor, 0, len(rows))
	for _, r := range rows {
		out = append(out, toActor(r))
	}
	return out, nil
}

// ActorsByHandle finds the handle in every workspace.
func (s *Store) ActorsByHandle(ctx context.Context, handle string) ([]identity.Actor, error) {
	return many(s.q(ctx).ActorsByHandle(ctx, handle))
}

// WorkspaceByName loads a workspace.
func (s *Store) WorkspaceByName(ctx context.Context, name string) (identity.Workspace, error) {
	w, err := s.q(ctx).WorkspaceByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Workspace{}, db.ErrNotFound
	}
	return toWorkspace(w), err
}

// Credential returns the actor's password hash.
func (s *Store) Credential(ctx context.Context, actorID ids.ID) (string, error) {
	h, err := s.q(ctx).Credential(ctx, actorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", db.ErrNotFound
	}
	return h, err
}

// SetCredential stores or replaces the actor's password hash.
func (s *Store) SetCredential(ctx context.Context, actorID ids.ID, hash string, at time.Time) error {
	return s.q(ctx).SetCredential(ctx, sqlcgen.SetCredentialParams{ActorID: actorID, PasswordHash: hash, UpdatedAt: at})
}

// CreateSession stores a session.
func (s *Store) CreateSession(ctx context.Context, x identity.Session) error {
	p := sqlcgen.CreateSessionParams{
		ID: x.ID, ActorID: x.ActorID, TokenHash: x.TokenHash, CsrfToken: x.CSRFToken,
		UserAgent: x.UserAgent, CreatedAt: x.CreatedAt, ExpiresAt: x.ExpiresAt,
	}
	if x.BreakGlassID != ids.Nil {
		id := x.BreakGlassID
		p.BreakGlassID = &id
	}
	return s.q(ctx).CreateSession(ctx, p)
}

// SessionByTokenHash returns a non-revoked session and its actor.
func (s *Store) SessionByTokenHash(ctx context.Context, hash []byte) (identity.Session, identity.Actor, error) {
	r, err := s.q(ctx).SessionByTokenHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Session{}, identity.Actor{}, db.ErrNotFound
	}
	if err != nil {
		return identity.Session{}, identity.Actor{}, err
	}
	x := r.Session
	sess := identity.Session{ID: x.ID, ActorID: x.ActorID, TokenHash: x.TokenHash, CSRFToken: x.CsrfToken,
		UserAgent: x.UserAgent, CreatedAt: x.CreatedAt, ExpiresAt: x.ExpiresAt, LastSeenAt: x.LastSeenAt}
	if x.BreakGlassID != nil {
		sess.BreakGlassID = *x.BreakGlassID
	}
	return sess, toActor(r.Actor), nil
}

// RevokeSession ends a session.
func (s *Store) RevokeSession(ctx context.Context, id ids.ID, at time.Time) error {
	return s.q(ctx).RevokeSession(ctx, sqlcgen.RevokeSessionParams{ID: id, RevokedAt: &at})
}

// RevokeSessionsForActor revokes every session of the actor except keep.
func (s *Store) RevokeSessionsForActor(ctx context.Context, actorID, keep ids.ID, at time.Time) error {
	return s.q(ctx).RevokeSessionsForActor(ctx, sqlcgen.RevokeSessionsForActorParams{At: at, ActorID: actorID, Keep: keep})
}

// MarkFocusStarted implements identity.Store.
func (s *Store) MarkFocusStarted(ctx context.Context, at time.Time) error {
	return s.q(ctx).MarkFocusStarted(ctx, &at)
}

func toWorkspace(w sqlcgen.Workspace) identity.Workspace {
	out := identity.Workspace{ID: w.ID, Name: w.Name, CreatedAt: w.CreatedAt, Slug: w.Slug, State: w.State, EmergencyStopAt: w.EmergencyStopAt,
		SuspendedAt: w.SuspendedAt, SuspendedReason: w.SuspendedReason, FocusStartedAt: w.FocusStartedAt, Language: w.Language}
	if w.EmergencyStopBy != nil {
		out.EmergencyStopBy = *w.EmergencyStopBy
	}
	return out
}

func toToken(t sqlcgen.ApiToken) identity.Token {
	out := identity.Token{ID: t.ID, ActorID: t.ActorID, Hash: t.TokenHash, Label: t.Label,
		CreatedAt: t.CreatedAt, RevokedAt: t.RevokedAt, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt}
	if t.Prefix != nil {
		out.Prefix = *t.Prefix
	}
	if t.HostID != nil {
		out.HostID = *t.HostID
	}
	return out
}

// ListTokens lists an actor's tokens, oldest first.
func (s *Store) ListTokens(ctx context.Context, actorID ids.ID) ([]identity.Token, error) {
	rows, err := s.q(ctx).ListTokens(ctx, actorID)
	if err != nil {
		return nil, err
	}
	out := make([]identity.Token, 0, len(rows))
	for _, r := range rows {
		out = append(out, toToken(r))
	}
	return out, nil
}

// TokenByID loads a token.
func (s *Store) TokenByID(ctx context.Context, id ids.ID) (identity.Token, error) {
	t, err := s.q(ctx).TokenByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Token{}, db.ErrNotFound
	}
	return toToken(t), err
}

// RevokeToken revokes a token.
func (s *Store) RevokeToken(ctx context.Context, id ids.ID, at time.Time) error {
	return s.q(ctx).RevokeToken(ctx, sqlcgen.RevokeTokenParams{ID: id, RevokedAt: &at})
}

// SetActorState changes an actor's state.
func (s *Store) SetActorState(ctx context.Context, actorID ids.ID, state string) error {
	return s.q(ctx).SetActorState(ctx, sqlcgen.SetActorStateParams{ID: actorID, State: state})
}

// UpdateActorProfile updates an actor's profile fields.
func (s *Store) UpdateActorProfile(ctx context.Context, actorID ids.ID, displayName, desc, avatarEmoji, tz, statusText, color string) error {
	return s.q(ctx).UpdateActorProfile(ctx, sqlcgen.UpdateActorProfileParams{
		ID:          actorID,
		Description: desc,
		AvatarEmoji: avatarEmoji,
		Timezone:    tz,
		StatusText:  statusText,
		DisplayName: displayName,
		Color:       textutil.EmptyAsNull(color),
	})
}

// WorkspaceByID loads a workspace.
func (s *Store) WorkspaceByID(ctx context.Context, id ids.ID) (identity.Workspace, error) {
	w, err := s.q(ctx).WorkspaceByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Workspace{}, db.ErrNotFound
	}
	return toWorkspace(w), err
}

// SetEmergencyStop turns the emergency stop on or off.
func (s *Store) SetEmergencyStop(ctx context.Context, workspaceID ids.ID, at *time.Time, by ids.ID) error {
	var byPtr *ids.ID
	if at != nil {
		byPtr = &by
	}
	return s.q(ctx).SetEmergencyStop(ctx, sqlcgen.SetEmergencyStopParams{At: at, By: byPtr, ID: workspaceID})
}

// SetWorkspaceLanguage sets the language of the chat texts the server writes.
func (s *Store) SetWorkspaceLanguage(ctx context.Context, workspaceID ids.ID, language string) error {
	return s.q(ctx).SetWorkspaceLanguage(ctx, sqlcgen.SetWorkspaceLanguageParams{Language: language, ID: workspaceID})
}

// SessionStats counts each person's sessions alive at now, and their last login.
func (s *Store) SessionStats(ctx context.Context, workspaceID ids.ID, now time.Time) (map[ids.ID]identity.SessionStat, error) {
	rows, err := s.q(ctx).SessionStats(ctx, sqlcgen.SessionStatsParams{WorkspaceID: workspaceID, NowAt: now})
	if err != nil {
		return nil, err
	}
	out := make(map[ids.ID]identity.SessionStat, len(rows))
	for _, r := range rows {
		last, seen := r.LastLogin, r.LastSeen
		out[r.ActorID] = identity.SessionStat{Active: int(r.Active), LastLogin: &last, LastSeen: &seen}
	}
	return out, nil
}

// SetActorRole changes an actor's role.
func (s *Store) SetActorRole(ctx context.Context, id ids.ID, role identity.Role) error {
	return s.q(ctx).SetActorRole(ctx, sqlcgen.SetActorRoleParams{ID: id, Role: string(role)})
}

// SetActorOwner sets or clears an agent's owner.
func (s *Store) SetActorOwner(ctx context.Context, id, ownerID ids.ID) error {
	return s.q(ctx).SetActorOwner(ctx, sqlcgen.SetActorOwnerParams{ID: id, OwnerID: ids.NilAsNull(ownerID)})
}

// deleteBatch is how many rows one cleanup statement removes, so a first
// sweep over thousands of rows never holds its locks for long.
const deleteBatch = 1000

// DeleteExpiredHostTokens deletes ended guard tokens, one batch per statement.
func (s *Store) DeleteExpiredHostTokens(ctx context.Context, before time.Time) (int64, error) {
	return deleteInBatches(func() (int64, error) {
		return s.q(ctx).DeleteExpiredHostTokens(ctx, sqlcgen.DeleteExpiredHostTokensParams{Before: before, Batch: deleteBatch})
	})
}

// DeleteEndedSessions deletes ended sessions, one batch per statement.
func (s *Store) DeleteEndedSessions(ctx context.Context, before time.Time) (int64, error) {
	return deleteInBatches(func() (int64, error) {
		return s.q(ctx).DeleteEndedSessions(ctx, sqlcgen.DeleteEndedSessionsParams{Before: before, Batch: deleteBatch})
	})
}

func deleteInBatches(step func() (int64, error)) (int64, error) {
	var total int64
	for {
		n, err := step()
		total += n
		if err != nil || n < deleteBatch {
			return total, err
		}
	}
}

// WorkspaceBySlug loads a workspace by its subdomain name.
func (s *Store) WorkspaceBySlug(ctx context.Context, slug string) (identity.Workspace, error) {
	w, err := s.q(ctx).WorkspaceBySlugAnywhere(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Workspace{}, db.ErrNotFound
	}
	return identity.Workspace{ID: w.ID, Name: w.Name, CreatedAt: w.CreatedAt, Slug: w.Slug, State: w.State}, err
}

// WorkspaceOfToken finds the workspace of a token, in any scope.
func (s *Store) WorkspaceOfToken(ctx context.Context, hash []byte) (ids.ID, error) {
	return lookup(s.q(ctx).WorkspaceOfToken(ctx, hash))
}

// WorkspaceOfSession finds the workspace of a session, in any scope.
func (s *Store) WorkspaceOfSession(ctx context.Context, hash []byte) (ids.ID, error) {
	return lookup(s.q(ctx).WorkspaceOfSession(ctx, hash))
}

// HandleWorkspaces lists the workspaces that have the handle, in any scope.
func (s *Store) HandleWorkspaces(ctx context.Context, handle string) ([]identity.Workspace, error) {
	rows, err := s.q(ctx).HandleWorkspaces(ctx, handle)
	if err != nil {
		return nil, err
	}
	out := make([]identity.Workspace, 0, len(rows))
	for _, r := range rows {
		out = append(out, identity.Workspace{ID: r.ID, Name: r.Name})
	}
	return out, nil
}

func lookup(id ids.ID, err error) (ids.ID, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return ids.Nil, db.ErrNotFound
	}
	return id, err
}

// SetWorkspaceSlug renames a workspace's subdomain.
func (s *Store) SetWorkspaceSlug(ctx context.Context, id ids.ID, slug string) error {
	n, err := s.q(ctx).SetWorkspaceSlug(ctx, sqlcgen.SetWorkspaceSlugParams{ID: id, Slug: slug})
	switch {
	case db.IsUniqueViolation(err):
		return db.ErrConflict
	case err != nil:
		return err
	case n == 0:
		return db.ErrNotFound
	}
	return nil
}

// RevokeTokenByHash revokes a token by its hash and returns it.
func (s *Store) RevokeTokenByHash(ctx context.Context, hash []byte, at time.Time) (identity.Token, error) {
	t, err := s.q(ctx).RevokeTokenByHash(ctx, sqlcgen.RevokeTokenByHashParams{At: at, TokenHash: hash})
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Token{}, db.ErrNotFound
	}
	return toToken(t), err
}

// SetWorkspaceState suspends or reactivates a workspace.
func (s *Store) SetWorkspaceState(ctx context.Context, id ids.ID, state, reason string, at *time.Time) error {
	n, err := s.q(ctx).SetWorkspaceState(ctx, sqlcgen.SetWorkspaceStateParams{ID: id, State: state, Reason: reason, At: at})
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}

// RecordEmojiUse counts one use of an emoji and keeps the actor's newest
// keep distinct emoji. Run it in a transaction (the service does).
func (s *Store) RecordEmojiUse(ctx context.Context, workspaceID, actorID ids.ID, emoji string, at time.Time, keep int) error {
	q := s.q(ctx)
	if err := q.RecordEmojiUse(ctx, sqlcgen.RecordEmojiUseParams{WorkspaceID: workspaceID, ActorID: actorID, Emoji: emoji, At: at}); err != nil {
		return err
	}
	return q.PruneEmojiUse(ctx, sqlcgen.PruneEmojiUseParams{ActorID: actorID, Keep: int32(keep)})
}

// EmojiUsage returns the actor's recent and frequent emoji, at most limit each.
func (s *Store) EmojiUsage(ctx context.Context, actorID ids.ID, limit int) (recent, frequent []string, err error) {
	q := s.q(ctx)
	if recent, err = q.RecentEmoji(ctx, sqlcgen.RecentEmojiParams{ActorID: actorID, Lim: int32(limit)}); err != nil {
		return nil, nil, err
	}
	if frequent, err = q.FrequentEmoji(ctx, sqlcgen.FrequentEmojiParams{ActorID: actorID, Lim: int32(limit)}); err != nil {
		return nil, nil, err
	}
	return recent, frequent, nil
}

// CreateInvite stores an invite.
func (s *Store) CreateInvite(ctx context.Context, i identity.Invite) error {
	var by *ids.ID
	if i.CreatedByOperator != ids.Nil {
		by = &i.CreatedByOperator
	}
	return s.q(ctx).CreateInvite(ctx, sqlcgen.CreateInviteParams{ID: i.ID, WorkspaceID: i.WorkspaceID, TokenHash: i.TokenHash,
		Role: string(i.Role), CreatedByOperator: by, CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt})
}

// RevokeOpenInvites revokes the workspace's open invites.
func (s *Store) RevokeOpenInvites(ctx context.Context, workspaceID ids.ID, at time.Time) error {
	return s.q(ctx).RevokeOpenInvites(ctx, sqlcgen.RevokeOpenInvitesParams{WorkspaceID: workspaceID, At: &at})
}

// InviteByTokenHash finds an invite by its token hash.
func (s *Store) InviteByTokenHash(ctx context.Context, hash []byte) (identity.Invite, error) {
	r, err := s.q(ctx).InviteByTokenHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Invite{}, db.ErrNotFound
	}
	return toInvite(r), err
}

// UseInvite marks an open invite used.
func (s *Store) UseInvite(ctx context.Context, id ids.ID, at time.Time) (bool, error) {
	n, err := s.q(ctx).UseInvite(ctx, sqlcgen.UseInviteParams{ID: id, At: &at})
	return n == 1, err
}

// SetInviteUsedBy records the owner the invite created.
func (s *Store) SetInviteUsedBy(ctx context.Context, id, actorID ids.ID) error {
	return s.q(ctx).SetInviteUsedBy(ctx, sqlcgen.SetInviteUsedByParams{ID: id, ActorID: &actorID})
}

// LatestInvite is the workspace's newest invite.
func (s *Store) LatestInvite(ctx context.Context, workspaceID ids.ID) (identity.Invite, error) {
	r, err := s.q(ctx).LatestInvite(ctx, workspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Invite{}, db.ErrNotFound
	}
	return toInvite(r), err
}

func toInvite(r sqlcgen.WorkspaceInvite) identity.Invite {
	out := identity.Invite{ID: r.ID, WorkspaceID: r.WorkspaceID, TokenHash: r.TokenHash, Role: identity.Role(r.Role),
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, UsedAt: r.UsedAt, RevokedAt: r.RevokedAt}
	if r.CreatedByOperator != nil {
		out.CreatedByOperator = *r.CreatedByOperator
	}
	if r.UsedBy != nil {
		out.UsedBy = *r.UsedBy
	}
	return out
}

// ListWorkspaces lists every workspace (system mode).
func (s *Store) ListWorkspaces(ctx context.Context) ([]identity.Workspace, error) {
	list, err := s.q(ctx).ListWorkspaces(ctx)
	out := make([]identity.Workspace, 0, len(list))
	for _, w := range list {
		out = append(out, toWorkspace(w))
	}
	return out, err
}

// Round 51b: break-glass access.

// CreateBreakGlass stores an access.
func (s *Store) CreateBreakGlass(ctx context.Context, b identity.BreakGlass) error {
	return s.q(ctx).CreateBreakGlass(ctx, sqlcgen.CreateBreakGlassParams{ID: b.ID, WorkspaceID: b.WorkspaceID, OperatorID: b.OperatorID,
		OperatorHandle: b.OperatorHandle, ActorID: b.ActorID, Reason: b.Reason, DevMode: b.DevMode, OpenedAt: b.OpenedAt,
		ExpiresAt: b.ExpiresAt, HandoffHash: b.HandoffHash, HandoffExpiresAt: b.HandoffExpiresAt})
}

// BreakGlassByID reads an access.
func (s *Store) BreakGlassByID(ctx context.Context, id ids.ID) (identity.BreakGlass, error) {
	r, err := s.q(ctx).BreakGlassByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.BreakGlass{}, db.ErrNotFound
	}
	return toBreakGlass(r), err
}

// BreakGlassByHandoffHash finds an access by its handoff token.
func (s *Store) BreakGlassByHandoffHash(ctx context.Context, hash []byte) (identity.BreakGlass, error) {
	r, err := s.q(ctx).BreakGlassByHandoffHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.BreakGlass{}, db.ErrNotFound
	}
	return toBreakGlass(r), err
}

// UseBreakGlassHandoff marks the handoff used.
func (s *Store) UseBreakGlassHandoff(ctx context.Context, id ids.ID, at time.Time) (bool, error) {
	n, err := s.q(ctx).UseBreakGlassHandoff(ctx, sqlcgen.UseBreakGlassHandoffParams{ID: id, At: &at})
	return n == 1, err
}

// CloseBreakGlass closes an open access.
func (s *Store) CloseBreakGlass(ctx context.Context, id ids.ID, by string, at time.Time) (bool, error) {
	n, err := s.q(ctx).CloseBreakGlass(ctx, sqlcgen.CloseBreakGlassParams{ID: id, ClosedBy: &by, At: &at})
	return n == 1, err
}

// ListBreakGlass lists the workspace's accesses, newest first.
func (s *Store) ListBreakGlass(ctx context.Context, workspaceID ids.ID, limit int) ([]identity.BreakGlass, error) {
	rows, err := s.q(ctx).ListBreakGlass(ctx, sqlcgen.ListBreakGlassParams{WorkspaceID: workspaceID, MaxRows: int32(limit)})
	return breakGlassList(rows, err)
}

// OverdueBreakGlass lists the open accesses whose time is up.
func (s *Store) OverdueBreakGlass(ctx context.Context, now time.Time) ([]identity.BreakGlass, error) {
	rows, err := s.q(ctx).OverdueBreakGlass(ctx, now)
	return breakGlassList(rows, err)
}

// BreakGlassActor is the workspace's operator actor.
func (s *Store) BreakGlassActor(ctx context.Context, workspaceID ids.ID) (ids.ID, error) {
	id, err := s.q(ctx).BreakGlassActor(ctx, workspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ids.Nil, db.ErrNotFound
	}
	return id, err
}

// IsBreakGlassActor reports whether the actor is an operator actor.
func (s *Store) IsBreakGlassActor(ctx context.Context, actorID ids.ID) (bool, error) {
	return s.q(ctx).IsBreakGlassActor(ctx, actorID)
}

func breakGlassList(rows []sqlcgen.BreakGlass, err error) ([]identity.BreakGlass, error) {
	if err != nil {
		return nil, err
	}
	out := make([]identity.BreakGlass, len(rows))
	for i, r := range rows {
		out[i] = toBreakGlass(r)
	}
	return out, nil
}

func toBreakGlass(r sqlcgen.BreakGlass) identity.BreakGlass {
	b := identity.BreakGlass{ID: r.ID, WorkspaceID: r.WorkspaceID, OperatorID: r.OperatorID, OperatorHandle: r.OperatorHandle,
		ActorID: r.ActorID, Reason: r.Reason, DevMode: r.DevMode, OpenedAt: r.OpenedAt, ExpiresAt: r.ExpiresAt,
		HandoffHash: r.HandoffHash, HandoffExpiresAt: r.HandoffExpiresAt, HandoffUsedAt: r.HandoffUsedAt, ClosedAt: r.ClosedAt}
	if r.ClosedBy != nil {
		b.ClosedBy = *r.ClosedBy
	}
	return b
}
