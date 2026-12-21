// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/extrunner"
	"colonyhall/internal/modules/approval"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/secrets"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Endpoint is where a connector's request goes, with its authentication
// headers already set (they hold the secret: never log them).
type Endpoint struct {
	URL    string
	Header map[string]string
	// secrets are the values Redact hides: the connector's secret and the
	// header built from it.
	secrets []string
}

// minRedact: a shorter secret is not searched for (it would hide ordinary
// text); real credentials are far longer.
const minRedact = 6

// redactedSecret replaces a connector's secret in what a tool returns.
const redactedSecret = "[secret]"

// Redact hides the connector's secret in an answer: a service may echo the
// credential (httpbin's /bearer does; live test, 2026-11-18), and it must
// reach neither an agent nor extension code.
//
// JSON is decoded too: an escaped secret (\u0066ake…) does not match the
// raw text but is the secret again once a model or code decodes it
// (security review, 2026-11-18). A JSON answer with the secret in any
// string is marshalled again with it hidden.
func (ep Endpoint) Redact(text string) string {
	if len(ep.secrets) == 0 {
		return text
	}
	text = ep.redactPlain(text)
	var doc any
	if json.Unmarshal([]byte(text), &doc) != nil {
		return text
	}
	if red, changed := ep.redactValue(doc); changed {
		if b, err := json.Marshal(red); err == nil {
			return string(b)
		}
		return redactedSecret
	}
	return text
}

// RedactBytes is Redact for a body.
func (ep Endpoint) RedactBytes(b []byte) []byte {
	if len(ep.secrets) == 0 {
		return b
	}
	return []byte(ep.Redact(string(b)))
}

func (ep Endpoint) redactPlain(text string) string {
	for _, v := range ep.secrets {
		if v != "" && strings.Contains(text, v) {
			text = strings.ReplaceAll(text, v, redactedSecret)
		}
	}
	// A JSON string with escapes anywhere in the text (NDJSON, JSON in
	// HTML, a document that does not parse as a whole) is decoded on its
	// own (security review, 2026-11-18). What a service encodes otherwise
	// (base64, reversed) it has the secret for anyway.
	if strings.Contains(text, `\`) {
		text = jsonStringRe.ReplaceAllStringFunc(text, func(lit string) string {
			if !strings.Contains(lit, `\`) {
				return lit
			}
			var dec string
			if json.Unmarshal([]byte(lit), &dec) != nil {
				return lit
			}
			for _, v := range ep.secrets {
				if v != "" && strings.Contains(dec, v) {
					b, _ := json.Marshal(ep.redactPlain(dec))
					return string(b)
				}
			}
			return lit
		})
	}
	return text
}

// jsonStringRe matches a JSON string literal.
var jsonStringRe = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// redactValue hides the secret in every string (keys too) of a decoded
// JSON value and reports whether it found one.
func (ep Endpoint) redactValue(v any) (any, bool) {
	switch x := v.(type) {
	case string:
		r := ep.redactPlain(x)
		return r, r != x
	case []any:
		changed := false
		for i, e := range x {
			var c bool
			x[i], c = ep.redactValue(e)
			changed = changed || c
		}
		return x, changed
	case map[string]any:
		changed := false
		out := make(map[string]any, len(x))
		for k, e := range x {
			rk := ep.redactPlain(k)
			re, c := ep.redactValue(e)
			out[rk] = re
			changed = changed || c || rk != k
		}
		return out, changed
	}
	return v, false
}

// Result is a tool's answer.
type Result struct {
	Text    string
	IsError bool
}

// Remote talks to external MCP servers (adapter: mcpremote).
type Remote interface {
	ListTools(ctx context.Context, ep Endpoint) ([]ToolInfo, error)
	CallTool(ctx context.Context, ep Endpoint, name string, args json.RawMessage) (Result, error)
}

// Approvals asks a human before a write or external call (the approval
// module).
type Approvals interface {
	CreateRequest(ctx context.Context, by identity.Actor, in approval.CreateInput) (approval.ApprovalRequest, error)
	WaitForDecision(ctx context.Context, req approval.ApprovalRequest, current func(ctx context.Context) (identity.Actor, error)) (approval.ApprovalRequest, error)
}

// Service holds the Workshop's use cases.
type Service struct {
	Store       Store
	Secrets     *secrets.Service
	Remote      Remote
	Stdio       StdioRelay
	Hosts       HostLookup
	Archives    ArchiveStore
	Multitenant bool
	OAuth       OAuthClient
	PublicURL   string
	Approvals   Approvals
	Directory   interface {
		ActorByID(ctx context.Context, id ids.ID) (identity.Actor, error)
	}
	// Actors loads an actor with its live state (including workspace emergency
	// stop and suspension), used when automations run as their creator.
	Actors interface {
		Current(ctx context.Context, actorID ids.ID) (identity.Actor, error)
	}
	Events eventlog.Store
	Bus    bus.Bus
	Tx     db.TxRunner
	IDs    ids.Generator
	Clock  clock.Clock
	Logger *slog.Logger

	// Round 56b: the extensions. Engine runs code tools (nil: no runner);
	// Compiler builds them; Fetcher is their outbound HTTP; Bots creates
	// their bots; Core calls Colonyhall's own tools; Budget is the plan's
	// monthly call budget; Limits are COLONY_EXT_*.
	Engine   extrunner.Engine
	Compiler Compiler
	Fetcher  Fetcher
	Bots     Bots
	Core     CoreTool
	Budget   CallBudget
	Limits   Limits
	// Channels: the routines' posts and the bots' channels (round 56c).
	Channels Channels
	// Wiki: the extensions' build logs (round 56d).
	Wiki Wiki

	slotsMu sync.Mutex
	slots   map[ids.ID]chan struct{}
}

func admin(by identity.Actor) error {
	if !by.IsActiveAdmin() {
		return ErrForbidden
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

func (s *Service) emit(ctx context.Context, by identity.Actor, typ, aggregate string, id ids.ID, payload any) (int64, error) {
	ev, err := eventlog.NewEvent(s.IDs.New(), by.WorkspaceID, typ, by.ID, ids.Nil, aggregate, id, payload, s.Clock.Now())
	if err != nil {
		return 0, err
	}
	if err := s.Events.Append(ctx, &ev); err != nil {
		return 0, err
	}
	return ev.Seq, nil
}

func (s *Service) notify(seq int64) {
	if s.Bus != nil && seq > 0 {
		s.Bus.Notify(seq)
	}
}

// ConnectorInput creates or changes a connector. On update, nil fields stay.
type ConnectorInput struct {
	Slug       string
	Title      *string
	Kind       string
	BaseURL    *string
	Auth       *string
	HeaderName *string
	// Secret: a new value (stored encrypted); never returned.
	Secret *string
	// OAuth settings (AuthOAuth only; client ID and secret are optional when DCR is supported).
	OAuthClientID     *string
	OAuthClientSecret *string
	OAuthScopes       *string
	// Stdio settings (KindStdio only, #106, #107).
	HostID        *ids.ID
	Command       *string
	Args          *[]string
	Env           *map[string]string
	SecretEnv     *map[string]string // write-only: empty value deletes that key
	Sandbox       *bool
	Network       *[]string
	CustomProject *bool
}

func secretKind(auth string) string {
	switch auth {
	case AuthHeader:
		return secrets.KindConnectorHeader
	case AuthBasic:
		return secrets.KindConnectorBasic
	}
	return secrets.KindConnectorToken
}

func (c *Connector) apply(in ConnectorInput) error {
	if in.Title != nil {
		c.Title = strings.TrimSpace(*in.Title)
	}
	if in.BaseURL != nil {
		c.BaseURL = strings.TrimSpace(*in.BaseURL)
	}
	if in.Auth != nil {
		c.Auth = *in.Auth
	}
	if in.HeaderName != nil {
		c.HeaderName = strings.TrimSpace(*in.HeaderName)
	}
	if in.OAuthClientID != nil {
		c.OAuthClientID = strings.TrimSpace(*in.OAuthClientID)
	}
	if in.OAuthScopes != nil {
		c.OAuthScopes = strings.Join(strings.Fields(*in.OAuthScopes), " ")
	}
	if c.Title == "" || utf8.RuneCountInString(c.Title) > 80 {
		return ErrBadTitle
	}
	if c.Kind == KindStdio {
		if in.HostID != nil {
			c.HostID = *in.HostID
		}
		if in.Command != nil {
			c.Command = *in.Command
		}
		if in.Args != nil {
			c.Args = append([]string{}, (*in.Args)...)
		}
		if in.Env != nil {
			c.Env = make(map[string]string, len(*in.Env))
			for k, v := range *in.Env {
				c.Env[k] = v
			}
		}
		if in.Sandbox != nil {
			c.Sandbox = *in.Sandbox
		}
		if in.Network != nil {
			c.Network = append([]string{}, (*in.Network)...)
		}
		if in.CustomProject != nil {
			c.CustomProject = *in.CustomProject
		}
		c.BaseURL = ""
		c.Auth = AuthNone
		c.HeaderName = ""
		return validateStdio(c)
	}
	if err := checkBaseURL(c.BaseURL); err != nil {
		return err
	}
	if !validAuth(c.Auth) {
		return ErrBadAuth
	}
	if c.Auth == AuthHeader {
		if !headerRe.MatchString(c.HeaderName) || strings.EqualFold(c.HeaderName, "host") {
			return ErrBadHeader
		}
	} else {
		c.HeaderName = ""
	}
	return nil
}

// CreateConnector adds a connector (and its secret) and, for an MCP
// server, fetches its tools. A failed fetch keeps the connector in the
// error state; it can be refreshed later.
func (s *Service) CreateConnector(ctx context.Context, by identity.Actor, in ConnectorInput) (Connector, error) {
	if err := admin(by); err != nil {
		return Connector{}, err
	}
	if !ValidSlug(in.Slug) {
		return Connector{}, ErrBadSlug
	}
	if in.Kind != KindMCP && in.Kind != KindHTTP && in.Kind != KindStdio {
		return Connector{}, ErrBadKind
	}
	now := s.Clock.Now()
	c := Connector{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, Slug: in.Slug, Kind: in.Kind, Auth: AuthNone,
		Sandbox: true, Args: []string{}, Env: map[string]string{}, SecretEnv: map[string]ids.ID{}, Network: []string{},
		RiskOverrides: map[string]string{}, State: StateNew, CreatedBy: by.ID, CreatedAt: now, UpdatedAt: now}
	if err := c.apply(in); err != nil {
		return Connector{}, err
	}
	if c.Kind == KindStdio {
		if c.CustomProject {
			if err := s.checkCustomMCPHost(ctx, by, c.HostID); err != nil {
				return Connector{}, err
			}
		} else if err := s.requireHostOwner(ctx, by, c.HostID); err != nil {
			return Connector{}, err
		}
		if in.SecretEnv != nil {
			for k := range *in.SecretEnv {
				if !envKeyRe.MatchString(k) {
					return Connector{}, ErrBadEnvKey
				}
			}
		}
	}
	hasSecret := in.Secret != nil && *in.Secret != ""
	hasOAuthClientSecret := in.OAuthClientSecret != nil && *in.OAuthClientSecret != ""
	if c.Auth == AuthOAuth {
		if !s.OAuthAvailable() {
			return Connector{}, ErrOAuthUnavailable
		}
		c.State = StateNeedsLogin
	} else if c.Kind != KindStdio && c.Auth != AuthNone && !hasSecret {
		return Connector{}, ErrSecretNeeded
	}
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		if c.Kind == KindStdio && in.SecretEnv != nil {
			for k, v := range *in.SecretEnv {
				if v == "" {
					continue
				}
				sec, err := s.Secrets.Create(ctx, by, secrets.KindConnectorEnv, "connector "+c.Slug+" "+k, v)
				if err != nil {
					return err
				}
				c.SecretEnv[k] = sec.ID
			}
		} else if c.Auth == AuthOAuth {
			if hasOAuthClientSecret {
				sec, err := s.Secrets.Create(ctx, by, secrets.KindConnectorOAuthClient, "connector "+c.Slug+" oauth client", *in.OAuthClientSecret)
				if err != nil {
					return err
				}
				c.OAuthClientSecretID = sec.ID
			}
		} else if hasSecret && c.Auth != AuthNone {
			sec, err := s.Secrets.Create(ctx, by, secretKind(c.Auth), "connector "+c.Slug, *in.Secret)
			if err != nil {
				return err
			}
			c.SecretID = sec.ID
		}
		if err := s.Store.InsertConnector(ctx, c); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return ErrSlugTaken
			}
			return err
		}
		var err error
		seq, err = s.emit(ctx, by, EventConnectorCreated, "connector", c.ID, ConnectorChanged{ConnectorID: c.ID.String(), Slug: c.Slug, Kind: c.Kind})
		return err
	})
	if err != nil {
		return Connector{}, err
	}
	s.notify(seq)
	if c.Kind == KindMCP && c.Auth != AuthOAuth {
		if fresh, err := s.refresh(ctx, c); err == nil {
			c = fresh
		}
	}
	return c, nil
}

// UpdateConnector changes a connector's title, address, authentication or
// secret. A changed address or secret fetches the tools again.
func (s *Service) UpdateConnector(ctx context.Context, by identity.Actor, id ids.ID, in ConnectorInput) (Connector, error) {
	if err := admin(by); err != nil {
		return Connector{}, err
	}
	var c Connector
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		var err error
		c, err = s.Store.GetConnector(ctx, by.WorkspaceID, id)
		if err != nil {
			return notFound(err)
		}
		oldAuth, oldURL, oldHost := c.Auth, c.BaseURL, c.HostID
		if err := c.apply(in); err != nil {
			return err
		}
		if c.Kind == KindStdio {
			if err := s.requireHostOwner(ctx, by, oldHost); err != nil {
				return err
			}
			if c.HostID != oldHost {
				if err := s.requireHostOwner(ctx, by, c.HostID); err != nil {
					return err
				}
			}
			if in.SecretEnv != nil {
				if c.SecretEnv == nil {
					c.SecretEnv = map[string]ids.ID{}
				}
				for k, v := range *in.SecretEnv {
					if !envKeyRe.MatchString(k) {
						return ErrBadEnvKey
					}
					existingID := c.SecretEnv[k]
					if v == "" {
						if existingID != ids.Nil {
							if err := s.Secrets.Delete(ctx, by, existingID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
								return err
							}
							delete(c.SecretEnv, k)
						}
						continue
					}
					if existingID != ids.Nil {
						if _, err := s.Secrets.Replace(ctx, by, existingID, v); err != nil {
							return err
						}
					} else {
						sec, err := s.Secrets.Create(ctx, by, secrets.KindConnectorEnv, "connector "+c.Slug+" "+k, v)
						if err != nil {
							return err
						}
						c.SecretEnv[k] = sec.ID
					}
				}
			}
			c.UpdatedAt = s.Clock.Now()
			if err := s.Store.UpdateConnector(ctx, c); err != nil {
				return notFound(err)
			}
			seq, err = s.emit(ctx, by, EventConnectorUpdated, "connector", c.ID, ConnectorChanged{ConnectorID: c.ID.String(), Slug: c.Slug})
			return err
		}
		newSecret := in.Secret != nil && *in.Secret != ""
		newOAuthSecret := in.OAuthClientSecret != nil && *in.OAuthClientSecret != ""
		originChanged := origin(oldURL) != origin(c.BaseURL)
		// The stored secret was given for one server: a new origin
		// (scheme and host) needs it again, so an address change never
		// sends it somewhere else.
		if c.Auth != AuthOAuth && c.SecretID != ids.Nil && c.Auth != AuthNone && !newSecret && originChanged {
			return ErrSecretAgain
		}
		if c.Auth != AuthOAuth {
			if c.OAuthTokenSecretID != ids.Nil {
				if err := s.Secrets.Delete(ctx, by, c.OAuthTokenSecretID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
					return err
				}
				c.OAuthTokenSecretID = ids.Nil
			}
			if c.OAuthClientSecretID != ids.Nil {
				if err := s.Secrets.Delete(ctx, by, c.OAuthClientSecretID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
					return err
				}
				c.OAuthClientSecretID = ids.Nil
			}
			c.OAuthClientID, c.OAuthScopes, c.OAuthIssuer, c.OAuthTokenEndpoint, c.OAuthNotified = "", "", "", "", false
		}
		switch {
		case c.Auth == AuthOAuth:
			if !s.OAuthAvailable() {
				return ErrOAuthUnavailable
			}
			if c.SecretID != ids.Nil {
				if err := s.Secrets.Delete(ctx, by, c.SecretID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
					return err
				}
				c.SecretID = ids.Nil
			}
			if oldAuth != AuthOAuth || originChanged {
				if c.OAuthTokenSecretID != ids.Nil {
					if err := s.Secrets.Delete(ctx, by, c.OAuthTokenSecretID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
						return err
					}
					c.OAuthTokenSecretID = ids.Nil
				}
				c.OAuthIssuer, c.OAuthTokenEndpoint, c.OAuthNotified = "", "", false
				c.State, c.LastError = StateNeedsLogin, ""
				if originChanged && in.OAuthClientID == nil {
					c.OAuthClientID = ""
				}
				if originChanged && !newOAuthSecret && c.OAuthClientSecretID != ids.Nil {
					if err := s.Secrets.Delete(ctx, by, c.OAuthClientSecretID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
						return err
					}
					c.OAuthClientSecretID = ids.Nil
				}
			}
			if newOAuthSecret {
				if c.OAuthClientSecretID != ids.Nil {
					if _, err := s.Secrets.Replace(ctx, by, c.OAuthClientSecretID, *in.OAuthClientSecret); err != nil {
						return err
					}
				} else {
					sec, err := s.Secrets.Create(ctx, by, secrets.KindConnectorOAuthClient, "connector "+c.Slug+" oauth client", *in.OAuthClientSecret)
					if err != nil {
						return err
					}
					c.OAuthClientSecretID = sec.ID
				}
			}
		case c.Auth == AuthNone:
			if c.SecretID != ids.Nil {
				if err := s.Secrets.Delete(ctx, by, c.SecretID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
					return err
				}
				c.SecretID = ids.Nil
			}
		case newSecret && c.SecretID != ids.Nil && oldAuth == c.Auth:
			if _, err := s.Secrets.Replace(ctx, by, c.SecretID, *in.Secret); err != nil {
				return err
			}
		case newSecret:
			if c.SecretID != ids.Nil {
				if err := s.Secrets.Delete(ctx, by, c.SecretID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
					return err
				}
			}
			sec, err := s.Secrets.Create(ctx, by, secretKind(c.Auth), "connector "+c.Slug, *in.Secret)
			if err != nil {
				return err
			}
			c.SecretID = sec.ID
		case c.SecretID == ids.Nil || oldAuth != c.Auth:
			return ErrSecretNeeded
		}
		c.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateConnector(ctx, c); err != nil {
			return notFound(err)
		}
		if c.Auth == AuthOAuth && (oldAuth != AuthOAuth || originChanged) {
			if err := s.Store.SetConnectorState(ctx, c.WorkspaceID, c.ID, StateNeedsLogin, "", false, c.UpdatedAt); err != nil {
				return notFound(err)
			}
		}
		seq, err = s.emit(ctx, by, EventConnectorUpdated, "connector", c.ID, ConnectorChanged{ConnectorID: c.ID.String(), Slug: c.Slug})
		return err
	})
	if err != nil {
		return Connector{}, err
	}
	s.notify(seq)
	if c.Kind == KindMCP && (in.BaseURL != nil || in.Secret != nil || in.Auth != nil) && (c.Auth != AuthOAuth || c.OAuthTokenSecretID != ids.Nil) {
		if fresh, err := s.refresh(ctx, c); err == nil {
			c = fresh
		}
	}
	return c, nil
}

// SetApprovalOff switches the approval of write and external calls off
// (or on again) for one connector. Only the owner (decision, 2026-11-17).
func (s *Service) SetApprovalOff(ctx context.Context, by identity.Actor, id ids.ID, off bool) (Connector, error) {
	if by.Kind != identity.KindHuman || by.Role != identity.RoleOwner || by.Halted {
		return Connector{}, ErrForbidden
	}
	var c Connector
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		var err error
		if c, err = s.Store.GetConnector(ctx, by.WorkspaceID, id); err != nil {
			return notFound(err)
		}
		if c.ApprovalOff == off {
			return nil
		}
		c.ApprovalOff, c.UpdatedAt = off, s.Clock.Now()
		if err := s.Store.UpdateConnector(ctx, c); err != nil {
			return err
		}
		seq, err = s.emit(ctx, by, EventApprovalOffChanged, "connector", c.ID, ConnectorChanged{ConnectorID: c.ID.String(), Slug: c.Slug, ApprovalOff: &off})
		return err
	})
	if err == nil {
		s.notify(seq)
	}
	return c, err
}

func riskRank(r string) int {
	switch r {
	case RiskRead:
		return 0
	case RiskWrite:
		return 1
	}
	return 2
}

// SetRisk overrides a tool's risk ("" removes the override). Raising a
// risk is for the owner and the admins; lowering it skips the approval
// like switching the approval off, so it is the owner's alone.
func (s *Service) SetRisk(ctx context.Context, by identity.Actor, id ids.ID, tool, risk string) (Connector, error) {
	if err := admin(by); err != nil {
		return Connector{}, err
	}
	if risk != "" && !validRisk(risk) {
		return Connector{}, ErrBadRisk
	}
	var c Connector
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		var err error
		if c, err = s.Store.GetConnector(ctx, by.WorkspaceID, id); err != nil {
			return notFound(err)
		}
		info, ok := c.Tool(tool)
		if !ok {
			return ErrUnknownTool
		}
		before := c.EffectiveRisk(info)
		after := risk
		if after == "" {
			after = info.Risk
			if after == "" {
				after = RiskWrite
			}
		}
		if riskRank(after) < riskRank(before) && by.Role != identity.RoleOwner {
			return ErrOwnerOnly
		}
		if risk == "" {
			delete(c.RiskOverrides, tool)
		} else {
			c.RiskOverrides[tool] = risk
		}
		c.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateConnector(ctx, c); err != nil {
			return err
		}
		seq, err = s.emit(ctx, by, EventRiskOverridden, "connector", c.ID, ConnectorChanged{ConnectorID: c.ID.String(), Slug: c.Slug, Tool: tool, Risk: risk})
		return err
	})
	if err == nil {
		s.notify(seq)
	}
	return c, err
}

// DeleteConnector removes a connector, its secret and every grant to it.
func (s *Service) DeleteConnector(ctx context.Context, by identity.Actor, id ids.ID) error {
	if err := admin(by); err != nil {
		return err
	}
	var seq int64
	var archiveSHAs []string
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		c, err := s.Store.GetConnector(ctx, by.WorkspaceID, id)
		if err != nil {
			return notFound(err)
		}
		if c.CustomProject {
			if vs, err := s.Store.ListConnectorVersions(ctx, by.WorkspaceID, c.ID); err == nil {
				for _, v := range vs {
					if v.ArchiveSHA256 != "" {
						archiveSHAs = append(archiveSHAs, v.ArchiveSHA256)
					}
				}
			}
		}
		now := s.Clock.Now()
		for _, sid := range []ids.ID{c.SecretID, c.OAuthClientSecretID, c.OAuthTokenSecretID} {
			if sid != ids.Nil {
				if err := s.Secrets.Delete(ctx, by, sid); err != nil && !errors.Is(err, secrets.ErrNotFound) {
					return err
				}
			}
		}
		for _, sid := range c.SecretEnv {
			if sid != ids.Nil {
				if err := s.Secrets.Delete(ctx, by, sid); err != nil && !errors.Is(err, secrets.ErrNotFound) {
					return err
				}
			}
		}
		if err := s.Store.RevokeGrantsForTarget(ctx, by.WorkspaceID, TargetConnector, c.ID, now); err != nil {
			return err
		}
		if err := s.Store.DeleteConnector(ctx, by.WorkspaceID, c.ID, now); err != nil {
			return err
		}
		seq, err = s.emit(ctx, by, EventConnectorDeleted, "connector", c.ID, ConnectorChanged{ConnectorID: c.ID.String(), Slug: c.Slug})
		return err
	})
	if err == nil {
		s.notify(seq)
		if s.Archives != nil {
			for _, sha := range archiveSHAs {
				if n, err := s.Store.CountArchiveRefs(ctx, sha); err == nil && n == 0 {
					_ = s.Archives.Delete(ctx, sha)
				}
			}
		}
	}
	return err
}

// ConnectorView is a connector as the Workshop shows it: the secret only
// by its hint.
type ConnectorView struct {
	Connector
	SecretHint           string
	HasSecret            bool
	HasOAuthClientSecret bool
	OAuthConnected       bool
	HostName             string
	SecretEnvKeys        []string
	StdioState           string // building, starting, running, build_failed, crashed, refused
	StdioError           string
	StdioStderr          []string
	StdioBuildOutput     []string
	StdioActiveVersion   int
}

// ListConnectors returns the workspace's connectors (owner and admins).
func (s *Service) ListConnectors(ctx context.Context, by identity.Actor) ([]ConnectorView, error) {
	if err := admin(by); err != nil {
		return nil, err
	}
	cs, err := s.Store.ListConnectors(ctx, by.WorkspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]ConnectorView, len(cs))
	for i, c := range cs {
		out[i] = s.view(ctx, c)
	}
	return out, nil
}

// GetConnector returns one connector (owner and admins).
func (s *Service) GetConnector(ctx context.Context, by identity.Actor, id ids.ID) (ConnectorView, error) {
	if err := admin(by); err != nil {
		return ConnectorView{}, err
	}
	c, err := s.Store.GetConnector(ctx, by.WorkspaceID, id)
	if err != nil {
		return ConnectorView{}, notFound(err)
	}
	return s.view(ctx, c), nil
}

func (s *Service) view(ctx context.Context, c Connector) ConnectorView {
	v := ConnectorView{
		Connector:            c,
		HasOAuthClientSecret: c.OAuthClientSecretID != ids.Nil,
		OAuthConnected:       c.OAuthTokenSecretID != ids.Nil && c.State != StateNeedsLogin,
	}
	if c.SecretID != ids.Nil {
		v.HasSecret = true
		if info, err := s.Secrets.Info(ctx, c.WorkspaceID, c.SecretID); err == nil {
			v.SecretHint = info.Hint
		}
	}
	if c.Kind == KindStdio {
		v.SecretEnvKeys = make([]string, 0, len(c.SecretEnv))
		for k := range c.SecretEnv {
			v.SecretEnvKeys = append(v.SecretEnvKeys, k)
		}
		sort.Strings(v.SecretEnvKeys)
		if s.Hosts != nil && c.HostID != ids.Nil {
			if h, err := s.Hosts.HostInfo(ctx, c.WorkspaceID, c.HostID); err == nil {
				v.HostName = h.Name
				if h.LocalMCP == "disabled" {
					v.StdioState = "refused"
					v.StdioError = ErrLocalMCPRefused.Error()
				} else if c.CustomProject && h.CustomMCP == "disabled" {
					v.StdioState = "refused"
					v.StdioError = "custom MCP uploads are disabled in guard.yaml"
				} else if st, ok := h.MCPStates[c.ID.String()]; ok {
					v.StdioState = st.State
					v.StdioError = st.Error
					v.StdioStderr = append([]string{}, st.Stderr...)
					v.StdioBuildOutput = append([]string{}, st.BuildOutput...)
					v.StdioActiveVersion = st.ActiveVersion
				}
			}
		}
	}
	return v
}

func (s *Service) requireHostOwner(ctx context.Context, by identity.Actor, hostID ids.ID) error {
	if s.Hosts == nil {
		return ErrBadHost
	}
	h, err := s.Hosts.HostInfo(ctx, by.WorkspaceID, hostID)
	if err != nil {
		return notFound(err)
	}
	if h.OwnerID == ids.Nil || h.OwnerID != by.ID {
		return ErrHostOwnerOnly
	}
	return nil
}

// TestConnectorResult is the outcome of testing a connector before saving it.
type TestConnectorResult struct {
	OK    bool
	Tools []ToolInfo
	Error string
}

// TestConnector checks connectivity and lists tools for a connector input
// without persisting the connector or its secret (#105).
func (s *Service) TestConnector(ctx context.Context, by identity.Actor, in ConnectorInput) (TestConnectorResult, error) {
	if err := admin(by); err != nil {
		return TestConnectorResult{}, err
	}
	kind := in.Kind
	if kind == "" {
		kind = KindMCP
	}
	if kind != KindMCP && kind != KindHTTP {
		return TestConnectorResult{}, ErrBadKind
	}
	title := "test"
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" {
		title = strings.TrimSpace(*in.Title)
	}
	c := Connector{Kind: kind, Auth: AuthNone, Title: title}
	if err := c.apply(in); err != nil {
		return TestConnectorResult{}, err
	}
	if c.Auth == AuthOAuth {
		return TestConnectorResult{}, ErrOAuthTestAfterLogin
	}
	var secretVal string
	if c.Auth != AuthNone {
		if in.Secret == nil || *in.Secret == "" {
			return TestConnectorResult{}, ErrSecretNeeded
		}
		secretVal = *in.Secret
	}
	if kind != KindMCP {
		return TestConnectorResult{OK: true, Tools: []ToolInfo{}}, nil
	}
	ep := buildAuthEndpoint(c, secretVal)
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tools, rerr := s.Remote.ListTools(cctx, ep)
	if rerr != nil {
		return TestConnectorResult{OK: false, Tools: []ToolInfo{}, Error: errText(errors.New(ep.Redact(rerr.Error())))}, nil
	}
	kept := make([]ToolInfo, 0, len(tools))
	for _, t := range tools {
		if ValidToolName(t.Name) && validRisk(t.Risk) {
			kept = append(kept, t)
		}
	}
	return TestConnectorResult{OK: true, Tools: kept}, nil
}

// ListCatalog returns the built-in remote MCP server catalog (owner and admins).
func (s *Service) ListCatalog(by identity.Actor) ([]CatalogEntry, error) {
	if err := admin(by); err != nil {
		return nil, err
	}
	return Catalog(), nil
}

// RefreshTools fetches an MCP connector's tool list again.
func (s *Service) RefreshTools(ctx context.Context, by identity.Actor, id ids.ID) (ConnectorView, error) {
	if err := admin(by); err != nil {
		return ConnectorView{}, err
	}
	c, err := s.Store.GetConnector(ctx, by.WorkspaceID, id)
	if err != nil {
		return ConnectorView{}, notFound(err)
	}
	if c.Kind != KindMCP && c.Kind != KindStdio {
		return s.view(ctx, c), nil
	}
	c, err = s.refresh(ctx, c)
	if err != nil {
		return ConnectorView{}, err
	}
	return s.view(ctx, c), nil
}

// refresh fetches the tools and stores them with the state. Tools whose
// names do not fit the gateway are left out.
func (s *Service) refresh(ctx context.Context, c Connector) (Connector, error) {
	if c.Kind == KindStdio {
		return s.refreshStdio(ctx, c)
	}
	ep, usedTok, err := s.endpointWithToken(ctx, c)
	if err != nil {
		return c, err
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	now := s.Clock.Now()
	tools, rerr := s.Remote.ListTools(cctx, ep)
	if rerr != nil && c.Auth == AuthOAuth && errors.Is(rerr, ErrUnauthorized) {
		if ep2, _, err := s.oauthEndpoint(ctx, c, true, usedTok); err == nil {
			ep = ep2
			tools, rerr = s.Remote.ListTools(cctx, ep)
		} else {
			return c, err
		}
	}
	state, lastErr := StateOK, ""
	if rerr != nil {
		state, lastErr, tools = StateError, errText(errors.New(ep.Redact(rerr.Error()))), c.Tools
	} else {
		kept := tools[:0]
		for _, t := range tools {
			if ValidToolName(t.Name) && validRisk(t.Risk) {
				kept = append(kept, t)
			}
		}
		tools = kept
	}
	if err := s.Store.SetConnectorTools(ctx, c.WorkspaceID, c.ID, tools, now, state, lastErr); err != nil {
		return c, err
	}
	c.Tools, c.ToolsCachedAt, c.State, c.LastError = tools, &now, state, lastErr
	return c, nil
}

func (s *Service) refreshStdio(ctx context.Context, c Connector) (Connector, error) {
	now := s.Clock.Now()
	if err := s.checkStdioHostStatus(ctx, c); err != nil {
		_ = s.Store.SetConnectorTools(ctx, c.WorkspaceID, c.ID, c.Tools, now, StateError, errText(err))
		c.State, c.LastError = StateError, errText(err)
		return c, nil
	}
	if s.Stdio == nil {
		return c, ErrHostOffline
	}
	ep := s.stdioRedactEndpoint(ctx, c)
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tools, rerr := s.Stdio.ListTools(cctx, c.WorkspaceID, c.HostID, c.ID)
	state, lastErr := StateOK, ""
	if rerr != nil {
		state, lastErr, tools = StateError, errText(errors.New(ep.Redact(rerr.Error()))), c.Tools
	} else {
		kept := tools[:0]
		for _, t := range tools {
			if ValidToolName(t.Name) && validRisk(t.Risk) {
				kept = append(kept, t)
			}
		}
		tools = kept
	}
	if err := s.Store.SetConnectorTools(ctx, c.WorkspaceID, c.ID, tools, now, state, lastErr); err != nil {
		return c, err
	}
	c.Tools, c.ToolsCachedAt, c.State, c.LastError = tools, &now, state, lastErr
	return c, nil
}

func errText(err error) string {
	msg := err.Error()
	if utf8.RuneCountInString(msg) > 300 {
		msg = string([]rune(msg)[:300])
	}
	return msg
}

// endpoint builds the request target with the authentication header.
func (s *Service) endpoint(ctx context.Context, c Connector) (Endpoint, error) {
	ep, _, err := s.endpointWithToken(ctx, c)
	return ep, err
}

func (s *Service) endpointWithToken(ctx context.Context, c Connector) (Endpoint, string, error) {
	ep := Endpoint{URL: c.BaseURL, Header: map[string]string{}}
	if c.Auth == AuthNone {
		return ep, "", nil
	}
	if c.Auth == AuthOAuth {
		return s.oauthEndpoint(ctx, c, false, "")
	}
	if c.SecretID == ids.Nil {
		return ep, "", ErrSecretNeeded
	}
	v, err := s.Secrets.Reveal(ctx, c.WorkspaceID, c.SecretID)
	if err != nil {
		return ep, "", err
	}
	return buildAuthEndpoint(c, v), "", nil
}

func buildAuthEndpoint(c Connector, v string) Endpoint {
	ep := Endpoint{URL: c.BaseURL, Header: map[string]string{}}
	if c.Auth == AuthNone {
		return ep
	}
	switch c.Auth {
	case AuthBearer:
		ep.Header["Authorization"] = "Bearer " + v
	case AuthHeader:
		ep.Header[c.HeaderName] = v
	case AuthBasic:
		enc := base64.StdEncoding.EncodeToString([]byte(v))
		ep.Header["Authorization"] = "Basic " + enc
		ep.secrets = append(ep.secrets, enc)
		if _, pw, ok := strings.Cut(v, ":"); ok && len(pw) >= minRedact {
			ep.secrets = append(ep.secrets, pw)
		}
	}
	addRedact(&ep, v)
	// Longest first: a value inside another is not left half-hidden.
	sort.Slice(ep.secrets, func(i, j int) bool { return len(ep.secrets[i]) > len(ep.secrets[j]) })
	return ep
}

// GrantView is a grant with the names the Workshop shows.
type GrantView struct {
	Grant
	AgentHandle string
	TargetName  string
}

// AddGrant lets an agent use a connector (or the Workshop's meta-tools).
func (s *Service) AddGrant(ctx context.Context, by identity.Actor, agentID ids.ID, kind string, targetID ids.ID) (Grant, error) {
	if err := admin(by); err != nil {
		return Grant{}, err
	}
	agent, err := s.Directory.ActorByID(ctx, agentID)
	if err != nil || agent.WorkspaceID != by.WorkspaceID {
		return Grant{}, ErrNotFound
	}
	if agent.Kind != identity.KindAgent {
		return Grant{}, ErrNotAgent
	}
	switch kind {
	case TargetConnector:
		if _, err := s.Store.GetConnector(ctx, by.WorkspaceID, targetID); err != nil {
			return Grant{}, notFound(err)
		}
	case TargetExtension:
		if _, err := s.Store.GetExtension(ctx, by.WorkspaceID, targetID); err != nil {
			return Grant{}, notFound(err)
		}
	case TargetWorkshop:
		targetID = ids.Nil
	default:
		return Grant{}, ErrNotFound
	}
	g := Grant{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, AgentID: agentID, TargetKind: kind, TargetID: targetID,
		GrantedBy: by.ID, CreatedAt: s.Clock.Now()}
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertGrant(ctx, g); err != nil {
			return err
		}
		var err error
		seq, err = s.emit(ctx, by, EventGrantAdded, "grant", g.ID, grantPayload(g))
		return err
	})
	if errors.Is(err, db.ErrConflict) {
		return s.existingGrant(ctx, g)
	}
	if err != nil {
		return Grant{}, err
	}
	s.notify(seq)
	return g, nil
}

func (s *Service) existingGrant(ctx context.Context, g Grant) (Grant, error) {
	gs, err := s.Store.GrantsForAgent(ctx, g.WorkspaceID, g.AgentID)
	if err != nil {
		return Grant{}, err
	}
	for _, x := range gs {
		if x.TargetKind == g.TargetKind && x.TargetID == g.TargetID {
			return x, nil
		}
	}
	return Grant{}, db.ErrConflict
}

func grantPayload(g Grant) GrantChanged {
	p := GrantChanged{GrantID: g.ID.String(), AgentID: g.AgentID.String(), TargetKind: g.TargetKind}
	if g.TargetID != ids.Nil {
		p.TargetID = g.TargetID.String()
	}
	return p
}

// RevokeGrant takes a grant back.
func (s *Service) RevokeGrant(ctx context.Context, by identity.Actor, id ids.ID) error {
	if err := admin(by); err != nil {
		return err
	}
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		gs, err := s.Store.ListGrants(ctx, by.WorkspaceID)
		if err != nil {
			return err
		}
		var g *Grant
		for i := range gs {
			if gs[i].ID == id {
				g = &gs[i]
			}
		}
		if g == nil {
			return ErrNotFound
		}
		if err := s.Store.RevokeGrant(ctx, by.WorkspaceID, id, s.Clock.Now()); err != nil {
			return notFound(err)
		}
		seq, err = s.emit(ctx, by, EventGrantRevoked, "grant", id, grantPayload(*g))
		return err
	})
	if err == nil {
		s.notify(seq)
	}
	return err
}

// ListGrants returns the live grants with names (owner and admins).
func (s *Service) ListGrants(ctx context.Context, by identity.Actor) ([]GrantView, error) {
	if err := admin(by); err != nil {
		return nil, err
	}
	gs, err := s.Store.ListGrants(ctx, by.WorkspaceID)
	if err != nil {
		return nil, err
	}
	cs, err := s.Store.ListConnectors(ctx, by.WorkspaceID)
	if err != nil {
		return nil, err
	}
	names := map[ids.ID]string{}
	for _, c := range cs {
		names[c.ID] = c.Slug
	}
	es, err := s.Store.ListExtensions(ctx, by.WorkspaceID)
	if err != nil {
		return nil, err
	}
	for _, e := range es {
		names[e.ID] = e.Slug
	}
	out := make([]GrantView, 0, len(gs))
	for _, g := range gs {
		v := GrantView{Grant: g, TargetName: names[g.TargetID]}
		if g.TargetKind == TargetWorkshop {
			v.TargetName = "workshop"
		}
		if a, err := s.Directory.ActorByID(ctx, g.AgentID); err == nil {
			v.AgentHandle = a.Handle
		}
		out = append(out, v)
	}
	return out, nil
}

// ListCalls returns the call log, newest first (owner and admins).
func (s *Service) ListCalls(ctx context.Context, by identity.Actor, targetID *ids.ID, before *time.Time, limit int) ([]ToolCall, error) {
	if err := admin(by); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.Store.ListToolCalls(ctx, by.WorkspaceID, targetID, before, limit)
}

// GatewayTool is one tool an agent sees in the gateway.
type GatewayTool struct {
	Name        string // <slug>__<tool>
	Description string
	InputSchema json.RawMessage
	Risk        string
}

// ToolsFor returns the connector tools the agent may use: the live
// connectors it has a grant for, with their cached tools.
func (s *Service) ToolsFor(ctx context.Context, agent identity.Actor) ([]GatewayTool, error) {
	if agent.Kind != identity.KindAgent {
		return nil, nil
	}
	gs, err := s.Store.GrantsForAgent(ctx, agent.WorkspaceID, agent.ID)
	if err != nil || len(gs) == 0 {
		return nil, err
	}
	var out []GatewayTool
	for _, g := range gs {
		if g.TargetKind == TargetExtension {
			out = append(out, s.extensionTools(ctx, agent, g.TargetID)...)
			continue
		}
		if g.TargetKind != TargetConnector {
			continue
		}
		c, err := s.Store.GetConnector(ctx, agent.WorkspaceID, g.TargetID)
		if err != nil {
			continue
		}
		if (c.Kind == KindMCP || c.Kind == KindStdio) && c.ToolsCachedAt == nil && c.State != StateNeedsLogin {
			if fresh, err := s.refresh(ctx, c); err == nil {
				c = fresh
			}
		}
		for _, t := range c.Tools {
			desc := t.Description
			risk := c.EffectiveRisk(t)
			if risk != RiskRead && !c.ApprovalOff {
				desc = strings.TrimSpace(desc + " (Needs a human's approval: the call waits for it.)")
			}
			out = append(out, GatewayTool{Name: GatewayName(c.Slug, t.Name), Description: fmt.Sprintf("[%s] %s", c.Title, desc),
				InputSchema: t.InputSchema, Risk: risk})
		}
	}
	return out, nil
}

// CallInput is one gateway call.
type CallInput struct {
	Name string // <slug>__<tool>
	Args json.RawMessage
	// ChannelID and ThreadRootID: the conversation of the agent's run (the
	// guard's X-Colonyhall-Channel / -Thread headers), where an approval
	// card goes.
	ChannelID    ids.ID
	ThreadRootID ids.ID
	// Current returns the caller's up-to-date state (emergency stop, pause).
	Current func(ctx context.Context) (identity.Actor, error)
	// OnApprovalPending is called once an approval request is created and the
	// call begins waiting for a human decision (used by automations to mark the
	// run awaiting_approval).
	OnApprovalPending func(approvalID ids.ID)
}

// Call runs one connector tool for an agent: grant, risk, approval, the
// call itself with a time limit, and the call log.
func (s *Service) Call(ctx context.Context, in CallInput) (Result, error) {
	caller, err := in.Current(ctx)
	if err != nil {
		return Result{}, err
	}
	if caller.Halted || caller.State != identity.StateActive {
		return Result{}, identity.ErrHalted
	}
	if strings.HasPrefix(in.Name, GatewayPrefix) {
		return s.callExtension(ctx, caller, in)
	}
	slug, tool, ok := SplitGatewayName(in.Name)
	if !ok {
		return Result{}, ErrUnknownTool
	}
	release, err := s.acquire(caller.WorkspaceID)
	if err != nil {
		return Result{}, err
	}
	defer release()
	if err := s.checkBudget(ctx, caller.WorkspaceID); err != nil {
		return Result{}, err
	}
	c, err := s.connectorBySlug(ctx, caller.WorkspaceID, slug)
	if err != nil {
		return Result{}, ErrUnknownTool
	}
	if caller.Kind == identity.KindHuman {
		// Workspace owners and admins manage connectors and may call them from
		// their automations; regular members cannot use run_tool (docs/25 13.8).
		if !caller.IsAdmin() {
			return Result{}, ErrForbidden
		}
	} else if !s.granted(ctx, caller, TargetConnector, c.ID) {
		return Result{}, ErrNoGrant
	}
	info, ok := c.Tool(tool)
	if !ok {
		return Result{}, ErrUnknownTool
	}
	risk := c.EffectiveRisk(info)
	start := s.Clock.Now()
	call := ToolCall{ID: s.IDs.New(), WorkspaceID: caller.WorkspaceID, ActorID: caller.ID, TargetKind: TargetConnector,
		TargetID: c.ID, Tool: tool, Risk: risk, StartedAt: start, InBytes: len(in.Args)}
	logCall := func(outcome, msg string, out int) {
		call.Outcome, call.Error, call.OutBytes = outcome, msg, out
		call.DurationMS = int(s.Clock.Now().Sub(start) / time.Millisecond)
		if call.DurationMS < 0 {
			call.DurationMS = 0
		}
		if err := s.Store.InsertToolCall(ctx, call); err != nil && s.Logger != nil {
			s.Logger.Warn("workshop: call log", "err", err)
		}
	}

	if risk != RiskRead && !c.ApprovalOff {
		if in.ChannelID == ids.Nil {
			logCall(OutcomeDenied, "no conversation for the approval", 0)
			return Result{}, ErrNoChannel
		}
		req, err := s.Approvals.CreateRequest(ctx, caller, approval.CreateInput{ChannelID: in.ChannelID,
			ThreadRootID: in.ThreadRootID, ToolName: in.Name, Input: string(in.Args),
			AllowHuman: caller.Kind == identity.KindHuman})
		if err != nil {
			logCall(OutcomeDenied, errText(err), 0)
			return Result{}, err
		}
		call.ApprovalID = req.ID
		if in.OnApprovalPending != nil {
			in.OnApprovalPending(req.ID)
		}
		decided, err := s.Approvals.WaitForDecision(ctx, req, in.Current)
		if err != nil {
			logCall(OutcomeDenied, errText(err), 0)
			return Result{}, err
		}
		if decided.State != approval.StateAllowed {
			logCall(OutcomeDenied, decided.State, 0)
			if caller.Kind == identity.KindHuman {
				reason := decided.State
				if strings.TrimSpace(decided.DecisionMessage) != "" {
					reason += ": " + strings.TrimSpace(decided.DecisionMessage)
				}
				return Result{}, fmt.Errorf("%w (%s)", ErrCallNotApproved, reason)
			}
			return Result{Text: "The call was not approved (" + decided.State + "). Do not retry it unless a person asks you to.", IsError: true}, nil
		}
		// Re-check after the wait: the grant/role and the connector may have
		// gone, the caller may have been stopped (security review).
		if _, err := s.Store.GetConnector(ctx, caller.WorkspaceID, c.ID); err != nil {
			logCall(OutcomeDenied, "changed while waiting for the approval", 0)
			return Result{}, ErrNoGrant
		}
		fresh, err := in.Current(ctx)
		if err != nil || fresh.Halted || fresh.State != identity.StateActive {
			logCall(OutcomeDenied, "halted while waiting for the approval", 0)
			return Result{}, identity.ErrHalted
		}
		if fresh.Kind == identity.KindHuman {
			if !fresh.IsAdmin() {
				logCall(OutcomeDenied, "changed while waiting for the approval", 0)
				return Result{}, ErrForbidden
			}
		} else if !s.granted(ctx, fresh, TargetConnector, c.ID) {
			logCall(OutcomeDenied, "changed while waiting for the approval", 0)
			return Result{}, ErrNoGrant
		}
	}

	if c.Kind == KindStdio {
		if err := s.checkStdioHostStatus(ctx, c); err != nil {
			logCall(OutcomeError, errText(err), 0)
			return Result{}, err
		}
		if s.Stdio == nil {
			logCall(OutcomeError, errText(ErrHostOffline), 0)
			return Result{}, ErrHostOffline
		}
		ep := s.stdioRedactEndpoint(ctx, c)
		cctx, cancel := context.WithTimeout(ctx, CallTimeout)
		defer cancel()
		res, err := s.Stdio.CallTool(cctx, c.WorkspaceID, c.HostID, c.ID, tool, in.Args)
		if err != nil {
			outcome := OutcomeError
			if errors.Is(err, context.DeadlineExceeded) {
				outcome = OutcomeTimeout
			}
			msg := errText(errors.New(ep.Redact(err.Error())))
			logCall(outcome, msg, 0)
			return Result{}, fmt.Errorf("%s: %s", in.Name, msg)
		}
		res.Text = ep.Redact(res.Text)
		size := len(res.Text)
		res = cutResult(res)
		outcome := OutcomeOK
		if res.IsError {
			outcome = OutcomeError
		}
		logCall(outcome, "", size)
		return res, nil
	}

	ep, usedTok, err := s.endpointWithToken(ctx, c)
	if err != nil {
		logCall(OutcomeError, errText(err), 0)
		return Result{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	res, err := s.Remote.CallTool(cctx, ep, tool, in.Args)
	if err != nil && c.Auth == AuthOAuth && errors.Is(err, ErrUnauthorized) {
		ep2, _, rerr := s.oauthEndpoint(ctx, c, true, usedTok)
		if rerr != nil {
			logCall(OutcomeError, errText(rerr), 0)
			return Result{}, rerr
		}
		ep = ep2
		res, err = s.Remote.CallTool(cctx, ep, tool, in.Args)
	}
	if err != nil {
		outcome := OutcomeError
		if errors.Is(err, context.DeadlineExceeded) {
			outcome = OutcomeTimeout
		}
		msg := errText(errors.New(ep.Redact(err.Error()))) // hidden first, then cut
		logCall(outcome, msg, 0)
		return Result{}, fmt.Errorf("%s: %s", in.Name, msg)
	}
	res.Text = ep.Redact(res.Text)
	size := len(res.Text)
	res = cutResult(res)
	outcome := OutcomeOK
	if res.IsError {
		outcome = OutcomeError
	}
	logCall(outcome, "", size)
	return res, nil
}

func (s *Service) connectorBySlug(ctx context.Context, workspaceID ids.ID, slug string) (Connector, error) {
	cs, err := s.Store.ListConnectors(ctx, workspaceID)
	if err != nil {
		return Connector{}, err
	}
	for _, c := range cs {
		if c.Slug == slug {
			return c, nil
		}
	}
	return Connector{}, ErrNotFound
}

func (s *Service) granted(ctx context.Context, agent identity.Actor, kind string, targetID ids.ID) bool {
	gs, err := s.Store.GrantsForAgent(ctx, agent.WorkspaceID, agent.ID)
	if err != nil {
		return false
	}
	for _, g := range gs {
		if g.TargetKind == kind && g.TargetID == targetID {
			return true
		}
	}
	return false
}

// origin returns scheme://host of a URL ("" if it does not parse).
func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// cutResult keeps a tool's answer within what the model gets.
func cutResult(res Result) Result {
	size := len(res.Text)
	if size <= MaxResult {
		return res
	}
	cut := MaxResult
	for cut > 0 && !utf8.RuneStart(res.Text[cut]) {
		cut--
	}
	res.Text = res.Text[:cut] + fmt.Sprintf("\n… +%d bytes cut", size-cut)
	return res
}
