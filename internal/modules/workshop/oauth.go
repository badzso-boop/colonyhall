// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/secrets"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/secretbox"
)

// OAuthMetadata holds the discovered endpoints and scopes for an OAuth MCP server.
type OAuthMetadata struct {
	Issuer                string
	AuthorizationEndpoint string
	TokenEndpoint         string
	RegistrationEndpoint  string
	Scopes                []string
}

// OAuthRegistration is the result of Dynamic Client Registration (RFC 7591).
type OAuthRegistration struct {
	ClientID     string
	ClientSecret string
}

// OAuthToken is the JSON structure stored inside an OAuth connector's
// workspace_secret (oauth_token_secret_id). It is never returned by any API.
type OAuthToken struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	Expiry       time.Time `json:"expiry,omitempty"`
}

// OAuthClient performs outbound OAuth 2.0 discovery, DCR, PKCE URL building,
// code exchange and token refresh (adapter: mcpremote).
type OAuthClient interface {
	GenerateVerifier() string
	Discover(ctx context.Context, mcpURL string) (OAuthMetadata, error)
	Register(ctx context.Context, registrationEndpoint, redirectURI, clientName string) (OAuthRegistration, error)
	AuthorizeURL(meta OAuthMetadata, clientID, redirectURI, state, verifier, resource string, scopes []string) (string, error)
	Exchange(ctx context.Context, tokenEndpoint, clientID, clientSecret, redirectURI, code, verifier, resource string) (OAuthToken, error)
	Refresh(ctx context.Context, tokenEndpoint, clientID, clientSecret, refreshToken, resource string) (OAuthToken, error)
}

// OAuthAvailable reports whether the server can run OAuth flows (COLONY_PUBLIC_URL
// and COLONY_SECRET_KEYS are both configured).
func (s *Service) OAuthAvailable() bool {
	return s.PublicURL != "" && s.Secrets != nil && s.Secrets.Available() && s.OAuth != nil
}

func oauthPendingAAD(id, workspaceID, connectorID ids.ID) []byte {
	return secretbox.AAD("workshop_oauth_pending", id.String(), workspaceID.String(), connectorID.String())
}

func randomOAuthState() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func hashOAuthState(state string) []byte {
	h := sha256.Sum256([]byte(state))
	return h[:]
}

// StartOAuth discovers the connector's OAuth metadata, registers a client via
// DCR when needed, stores a short-lived PKCE pending row, and returns the
// authorization URL the browser should navigate to.
func (s *Service) StartOAuth(ctx context.Context, by identity.Actor, connectorID ids.ID) (string, error) {
	if err := admin(by); err != nil {
		return "", err
	}
	if !s.OAuthAvailable() {
		return "", ErrOAuthUnavailable
	}
	c, err := s.Store.GetConnector(ctx, by.WorkspaceID, connectorID)
	if err != nil {
		return "", notFound(err)
	}
	if c.Auth != AuthOAuth {
		return "", ErrNotOAuth
	}
	meta, err := s.OAuth.Discover(ctx, c.BaseURL)
	if err != nil {
		return "", err
	}
	redirectURI := strings.TrimRight(s.PublicURL, "/") + "/api/v1/workshop/oauth/callback"
	var reg *OAuthRegistration
	if c.OAuthClientID == "" {
		if meta.RegistrationEndpoint == "" {
			return "", errors.New("this OAuth server does not offer dynamic registration: enter a client ID in the connector settings")
		}
		r, err := s.OAuth.Register(ctx, meta.RegistrationEndpoint, redirectURI, "Colonyhall")
		if err != nil {
			return "", err
		}
		reg = &r
	}
	scopes := strings.Fields(c.OAuthScopes)
	if len(scopes) == 0 {
		scopes = meta.Scopes
	}
	state, err := randomOAuthState()
	if err != nil {
		return "", err
	}
	verifier := s.OAuth.GenerateVerifier()
	now := s.Clock.Now()
	pendingID := s.IDs.New()
	sealedVerifier, err := s.Secrets.Keys.Seal([]byte(verifier), oauthPendingAAD(pendingID, by.WorkspaceID, c.ID))
	if err != nil {
		return "", err
	}
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if reg != nil {
			c.OAuthClientID = reg.ClientID
			if reg.ClientSecret != "" {
				if c.OAuthClientSecretID != ids.Nil {
					if _, err := s.Secrets.Replace(ctx, by, c.OAuthClientSecretID, reg.ClientSecret); err != nil {
						return err
					}
				} else {
					sec, err := s.Secrets.Create(ctx, by, secrets.KindConnectorOAuthClient, "connector "+c.Slug+" oauth client", reg.ClientSecret)
					if err != nil {
						return err
					}
					c.OAuthClientSecretID = sec.ID
				}
			}
		}
		c.OAuthIssuer = meta.Issuer
		c.OAuthTokenEndpoint = meta.TokenEndpoint
		if len(scopes) > 0 && c.OAuthScopes == "" {
			c.OAuthScopes = strings.Join(scopes, " ")
		}
		c.UpdatedAt = now
		if err := s.Store.UpdateConnector(ctx, c); err != nil {
			return notFound(err)
		}
		if err := s.Store.SetConnectorState(ctx, c.WorkspaceID, c.ID, StateOK, "", false, now); err != nil {
			return notFound(err)
		}
		return s.Store.InsertOAuthPending(ctx, OAuthPending{
			ID:             pendingID,
			WorkspaceID:    by.WorkspaceID,
			ConnectorID:    c.ID,
			ActorID:        by.ID,
			StateHash:      hashOAuthState(state),
			VerifierSealed: sealedVerifier,
			TokenEndpoint:  meta.TokenEndpoint,
			Scopes:         strings.Join(scopes, " "),
			Issuer:         meta.Issuer,
			RedirectURI:    redirectURI,
			ExpiresAt:      now.Add(OAuthPendingTTL),
			CreatedAt:      now,
		})
	})
	if err != nil {
		return "", err
	}
	return s.OAuth.AuthorizeURL(meta, c.OAuthClientID, redirectURI, state, verifier, c.BaseURL, scopes)
}

// CompleteOAuth finishes the browser OAuth callback: verifies state and actor,
// deletes the pending row in all cases, exchanges the code with the PKCE
// verifier, stores the token, marks the connector ok, and refreshes its tools.
//
// When state is missing, expired, or belongs to another actor, connectorID is
// ids.Nil and the returned error is ErrOAuthState or ErrForbidden (the HTTP
// layer refuses the request with 4xx). When the state was valid for this actor
// but the provider returned an error or token exchange failed, connectorID is
// set so the HTTP layer can redirect back to the Workshop with oauth=error.
func (s *Service) CompleteOAuth(ctx context.Context, by identity.Actor, state, code, oauthErr string) (ids.ID, error) {
	if err := admin(by); err != nil {
		return ids.Nil, err
	}
	if !s.OAuthAvailable() {
		return ids.Nil, ErrOAuthUnavailable
	}
	if state == "" {
		return ids.Nil, ErrOAuthState
	}
	p, err := s.Store.GetOAuthPendingByHash(ctx, by.WorkspaceID, hashOAuthState(state))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ids.Nil, ErrOAuthState
		}
		return ids.Nil, err
	}
	// Delete the pending row in every outcome so a state can never be reused.
	if err := s.Store.DeleteOAuthPending(ctx, by.WorkspaceID, p.ID); err != nil && !errors.Is(err, db.ErrNotFound) {
		return ids.Nil, err
	}
	if p.ActorID != by.ID {
		return ids.Nil, ErrForbidden
	}
	if s.Clock.Now().After(p.ExpiresAt) {
		return ids.Nil, ErrOAuthState
	}
	if oauthErr != "" {
		return p.ConnectorID, fmt.Errorf("oauth authorization failed: %s", oauthErr)
	}
	if code == "" {
		return p.ConnectorID, errors.New("oauth callback missing authorization code")
	}
	verifierBytes, err := s.Secrets.Keys.Open(p.VerifierSealed, oauthPendingAAD(p.ID, p.WorkspaceID, p.ConnectorID))
	if err != nil {
		return p.ConnectorID, err
	}
	c, err := s.Store.GetConnector(ctx, by.WorkspaceID, p.ConnectorID)
	if err != nil {
		return p.ConnectorID, notFound(err)
	}
	var clientSecret string
	if c.OAuthClientSecretID != ids.Nil {
		clientSecret, err = s.Secrets.Reveal(ctx, c.WorkspaceID, c.OAuthClientSecretID)
		if err != nil {
			return c.ID, err
		}
	}
	tok, err := s.OAuth.Exchange(ctx, p.TokenEndpoint, c.OAuthClientID, clientSecret, p.RedirectURI, code, string(verifierBytes), c.BaseURL)
	if err != nil {
		return c.ID, err
	}
	tokJSON, err := json.Marshal(tok)
	if err != nil {
		return c.ID, err
	}
	var seq int64
	now := s.Clock.Now()
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if c.OAuthTokenSecretID != ids.Nil {
			if _, err := s.Secrets.Replace(ctx, by, c.OAuthTokenSecretID, string(tokJSON)); err != nil {
				return err
			}
		} else {
			sec, err := s.Secrets.Create(ctx, by, secrets.KindConnectorOAuthToken, "connector "+c.Slug+" oauth token", string(tokJSON))
			if err != nil {
				return err
			}
			c.OAuthTokenSecretID = sec.ID
		}
		c.OAuthIssuer = cmp.Or(p.Issuer, c.OAuthIssuer)
		c.OAuthTokenEndpoint = cmp.Or(p.TokenEndpoint, c.OAuthTokenEndpoint)
		if p.Scopes != "" {
			c.OAuthScopes = p.Scopes
		}
		c.State = StateOK
		c.LastError = ""
		c.OAuthNotified = false
		c.UpdatedAt = now
		if err := s.Store.UpdateConnector(ctx, c); err != nil {
			return notFound(err)
		}
		if err := s.Store.SetConnectorState(ctx, c.WorkspaceID, c.ID, StateOK, "", false, now); err != nil {
			return notFound(err)
		}
		seq, err = s.emit(ctx, by, EventConnectorOAuthConnected, "connector", c.ID, ConnectorChanged{ConnectorID: c.ID.String(), Slug: c.Slug, Kind: c.Kind})
		return err
	})
	if err != nil {
		return c.ID, err
	}
	s.notify(seq)
	if c.Kind == KindMCP {
		_, _ = s.refresh(ctx, c)
	}
	return c.ID, nil
}

// SweepOAuthPending removes expired pending OAuth rows across all workspaces
// (called by the maintenance loop in system scope).
func (s *Service) SweepOAuthPending(ctx context.Context) (int64, error) {
	return s.Store.DeleteExpiredOAuthPending(ctx, s.Clock.Now())
}

func (s *Service) readOAuthToken(ctx context.Context, c Connector) (OAuthToken, error) {
	if c.OAuthTokenSecretID == ids.Nil {
		return OAuthToken{}, ErrSignInAgain
	}
	raw, err := s.Secrets.Reveal(ctx, c.WorkspaceID, c.OAuthTokenSecretID)
	if err != nil {
		return OAuthToken{}, err
	}
	var tok OAuthToken
	if err := json.Unmarshal([]byte(raw), &tok); err != nil || tok.AccessToken == "" {
		return OAuthToken{}, ErrSignInAgain
	}
	return tok, nil
}

// oauthEndpoint returns a bearer Endpoint for an OAuth connector, refreshing
// the access token under a per-connector lock if it is expiring within 60 s
// (or forceRefresh is true after a 401).
func (s *Service) oauthEndpoint(ctx context.Context, c Connector, forceRefresh bool, failedAccessToken string) (Endpoint, string, error) {
	ep := Endpoint{URL: c.BaseURL, Header: map[string]string{}}
	if c.OAuthTokenSecretID == ids.Nil {
		return ep, "", ErrSignInAgain
	}
	tok, err := s.readOAuthToken(ctx, c)
	if err != nil {
		if errors.Is(err, ErrSignInAgain) {
			s.markNeedsLogin(ctx, c)
		}
		return ep, "", err
	}
	needsRefresh := forceRefresh || (!tok.Expiry.IsZero() && !tok.Expiry.After(s.Clock.Now().Add(OAuthRefreshMargin)))
	if needsRefresh {
		if s.OAuth == nil {
			s.markNeedsLogin(ctx, c)
			return ep, "", ErrSignInAgain
		}
		var refreshed OAuthToken
		var notifySeq int64
		var signInErr error
		lockErr := s.Store.WithConnectorLock(ctx, c.WorkspaceID, c.ID, func(ctx context.Context, locked Connector) error {
			cur, err := s.readOAuthToken(ctx, locked)
			if err != nil {
				notifySeq = s.markNeedsLoginLocked(ctx, locked)
				signInErr = ErrSignInAgain
				return nil
			}
			// Double-check after taking the lock: another instance or goroutine
			// may have refreshed the token while we waited.
			if !forceRefresh && (cur.Expiry.IsZero() || cur.Expiry.After(s.Clock.Now().Add(OAuthRefreshMargin))) {
				refreshed = cur
				return nil
			}
			if forceRefresh && failedAccessToken != "" && cur.AccessToken != failedAccessToken {
				refreshed = cur
				return nil
			}
			if cur.RefreshToken == "" {
				notifySeq = s.markNeedsLoginLocked(ctx, locked)
				signInErr = ErrSignInAgain
				return nil
			}
			var clientSecret string
			if locked.OAuthClientSecretID != ids.Nil {
				clientSecret, err = s.Secrets.Reveal(ctx, locked.WorkspaceID, locked.OAuthClientSecretID)
				if err != nil {
					return err
				}
			}
			tokenEndpoint := locked.OAuthTokenEndpoint
			if tokenEndpoint == "" {
				meta, err := s.OAuth.Discover(ctx, locked.BaseURL)
				if err != nil {
					notifySeq = s.markNeedsLoginLocked(ctx, locked)
					signInErr = ErrSignInAgain
					return nil
				}
				tokenEndpoint = meta.TokenEndpoint
				locked.OAuthTokenEndpoint = tokenEndpoint
				locked.OAuthIssuer = cmp.Or(locked.OAuthIssuer, meta.Issuer)
			}
			nextTok, err := s.OAuth.Refresh(ctx, tokenEndpoint, locked.OAuthClientID, clientSecret, cur.RefreshToken, locked.BaseURL)
			if err != nil || nextTok.AccessToken == "" {
				notifySeq = s.markNeedsLoginLocked(ctx, locked)
				signInErr = ErrSignInAgain
				return nil
			}
			if nextTok.RefreshToken == "" {
				nextTok.RefreshToken = cur.RefreshToken
			}
			if nextTok.TokenType == "" {
				nextTok.TokenType = cur.TokenType
			}
			b, err := json.Marshal(nextTok)
			if err != nil {
				return err
			}
			if err := s.Secrets.ReplaceInternal(ctx, locked.WorkspaceID, locked.OAuthTokenSecretID, string(b)); err != nil {
				return err
			}
			if locked.OAuthTokenEndpoint != c.OAuthTokenEndpoint {
				locked.UpdatedAt = s.Clock.Now()
				if err := s.Store.UpdateConnector(ctx, locked); err != nil {
					return err
				}
			}
			if locked.State == StateNeedsLogin || locked.OAuthNotified {
				if err := s.Store.SetConnectorState(ctx, locked.WorkspaceID, locked.ID, StateOK, "", false, s.Clock.Now()); err != nil {
					return err
				}
			}
			refreshed = nextTok
			return nil
		})
		s.notify(notifySeq)
		if lockErr != nil {
			return ep, "", lockErr
		}
		if signInErr != nil {
			return ep, "", signInErr
		}
		tok = refreshed
	}
	ep.Header["Authorization"] = "Bearer " + tok.AccessToken
	addRedact(&ep, tok.AccessToken)
	addRedact(&ep, tok.RefreshToken)
	sort.Slice(ep.secrets, func(i, j int) bool { return len(ep.secrets[i]) > len(ep.secrets[j]) })
	return ep, tok.AccessToken, nil
}

func addRedact(ep *Endpoint, v string) {
	if len(v) < minRedact {
		return
	}
	ep.secrets = append(ep.secrets, v)
	if q, err := json.Marshal(v); err == nil && string(q[1:len(q)-1]) != v {
		ep.secrets = append(ep.secrets, string(q[1:len(q)-1]))
	}
}

func (s *Service) markNeedsLogin(ctx context.Context, c Connector) {
	var seq int64
	_ = s.Store.WithConnectorLock(ctx, c.WorkspaceID, c.ID, func(ctx context.Context, locked Connector) error {
		seq = s.markNeedsLoginLocked(ctx, locked)
		return nil
	})
	s.notify(seq)
}

func (s *Service) markNeedsLoginLocked(ctx context.Context, c Connector) int64 {
	alreadyNotified := c.OAuthNotified
	now := s.Clock.Now()
	var seq int64
	_ = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.SetConnectorState(ctx, c.WorkspaceID, c.ID, StateNeedsLogin, "sign in again", true, now); err != nil {
			return err
		}
		if alreadyNotified {
			return nil
		}
		by := identity.Actor{ID: c.CreatedBy, WorkspaceID: c.WorkspaceID}
		var err error
		seq, err = s.emit(ctx, by, EventConnectorNeedsLogin, "connector", c.ID, ConnectorNeedsLogin{
			ConnectorID: c.ID.String(),
			Slug:        c.Slug,
			CreatedBy:   c.CreatedBy.String(),
		})
		return err
	})
	return seq
}
