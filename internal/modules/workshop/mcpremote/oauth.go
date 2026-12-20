// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package mcpremote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/egress"
)

func (c *Client) oauthHTTPClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return c.Policy.Client(egress.Options{Timeout: 30 * time.Second})
}

// GenerateVerifier implements workshop.OAuthClient using golang.org/x/oauth2.
func (c *Client) GenerateVerifier() string {
	return oauth2.GenerateVerifier()
}

// Discover implements workshop.OAuthClient: probes the MCP URL for a 401
// WWW-Authenticate resource_metadata header, falls back to RFC 9728 well-known
// protected-resource metadata, and then fetches RFC 8414 / OIDC authorization
// server metadata. Every request goes through the egress policy client.
func (c *Client) Discover(ctx context.Context, mcpURL string) (workshop.OAuthMetadata, error) {
	hc := c.oauthHTTPClient()
	parsed, err := url.Parse(mcpURL)
	if err != nil || parsed.Host == "" {
		return workshop.OAuthMetadata{}, errors.New("invalid connector address")
	}

	var rmURL string
	var challengeScopes []string

	// Step 1: Probe MCP URL for 401 WWW-Authenticate resource_metadata.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mcpURL, nil)
	if err != nil {
		return workshop.OAuthMetadata{}, err
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := hc.Do(req)
	if err != nil {
		return workshop.OAuthMetadata{}, clean(err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		if chs, err := oauthex.ParseWWWAuthenticate(resp.Header.Values("WWW-Authenticate")); err == nil {
			for _, ch := range chs {
				if v := ch.Params["resource_metadata"]; v != "" && rmURL == "" {
					rmURL = v
				}
				if s := ch.Params["scope"]; s != "" && len(challengeScopes) == 0 {
					challengeScopes = strings.Fields(s)
				}
			}
		}
	}

	// Step 2: Protected-resource metadata (RFC 9728).
	var prm *oauthex.ProtectedResourceMetadata
	candidates := protectedResourceCandidates(parsed, rmURL)
	for _, cand := range candidates {
		m, err := oauthex.GetProtectedResourceMetadata(ctx, cand, mcpURL, hc)
		if err != nil {
			if errors.Is(err, egress.ErrAddress) || errors.Is(err, egress.ErrScheme) {
				return workshop.OAuthMetadata{}, err
			}
			continue
		}
		if m != nil {
			prm = m
			break
		}
	}

	issuer := parsed.Scheme + "://" + parsed.Host
	var scopes []string
	if len(challengeScopes) > 0 {
		scopes = challengeScopes
	}
	if prm != nil {
		if len(prm.AuthorizationServers) > 0 {
			issuer = prm.AuthorizationServers[0]
		}
		if len(scopes) == 0 && len(prm.ScopesSupported) > 0 {
			scopes = prm.ScopesSupported
		}
	}

	// Step 3: Authorization-server metadata (RFC 8414 / OIDC fallback).
	var asm *oauthex.AuthServerMeta
	var lastErr error
	for _, cand := range authServerCandidates(issuer) {
		m, err := oauthex.GetAuthServerMeta(ctx, cand, issuer, hc)
		if err != nil {
			if errors.Is(err, egress.ErrAddress) || errors.Is(err, egress.ErrScheme) {
				return workshop.OAuthMetadata{}, err
			}
			lastErr = err
			continue
		}
		if m != nil {
			asm = m
			break
		}
	}
	if asm == nil {
		if lastErr != nil {
			return workshop.OAuthMetadata{}, fmt.Errorf("oauth discovery failed: %w", clean(lastErr))
		}
		return workshop.OAuthMetadata{}, errors.New("oauth discovery failed: authorization server metadata not found")
	}
	if asm.AuthorizationEndpoint == "" || asm.TokenEndpoint == "" {
		return workshop.OAuthMetadata{}, errors.New("oauth discovery failed: missing authorization or token endpoint")
	}
	// Validate endpoints against egress policy when not using a test HTTP client override.
	if c.HTTP == nil {
		if _, err := c.Policy.CheckURL(asm.AuthorizationEndpoint); err != nil {
			return workshop.OAuthMetadata{}, err
		}
		if _, err := c.Policy.CheckURL(asm.TokenEndpoint); err != nil {
			return workshop.OAuthMetadata{}, err
		}
		if asm.RegistrationEndpoint != "" {
			if _, err := c.Policy.CheckURL(asm.RegistrationEndpoint); err != nil {
				return workshop.OAuthMetadata{}, err
			}
		}
	}
	if len(scopes) == 0 && len(asm.ScopesSupported) > 0 {
		scopes = asm.ScopesSupported
	}
	return workshop.OAuthMetadata{
		Issuer:                asm.Issuer,
		AuthorizationEndpoint: asm.AuthorizationEndpoint,
		TokenEndpoint:         asm.TokenEndpoint,
		RegistrationEndpoint:  asm.RegistrationEndpoint,
		Scopes:                scopes,
	}, nil
}

func protectedResourceCandidates(u *url.URL, headerURL string) []string {
	var out []string
	if headerURL != "" {
		out = append(out, headerURL)
	}
	origin := u.Scheme + "://" + u.Host
	if p := strings.TrimSuffix(u.Path, "/"); p != "" {
		out = append(out, origin+"/.well-known/oauth-protected-resource"+p)
	}
	out = append(out, origin+"/.well-known/oauth-protected-resource")
	return out
}

func authServerCandidates(issuer string) []string {
	u, err := url.Parse(issuer)
	if err != nil || u.Host == "" {
		return nil
	}
	origin := u.Scheme + "://" + u.Host
	path := strings.TrimSuffix(u.Path, "/")
	if path == "" {
		return []string{
			origin + "/.well-known/oauth-authorization-server",
			origin + "/.well-known/openid-configuration",
		}
	}
	return []string{
		origin + "/.well-known/oauth-authorization-server" + path,
		origin + "/.well-known/openid-configuration" + path,
		origin + path + "/.well-known/openid-configuration",
	}
}

// Register implements workshop.OAuthClient using RFC 7591 dynamic client
// registration via go-sdk/oauthex.
func (c *Client) Register(ctx context.Context, registrationEndpoint, redirectURI, clientName string) (workshop.OAuthRegistration, error) {
	hc := c.oauthHTTPClient()
	meta := &oauthex.ClientRegistrationMetadata{
		RedirectURIs:  []string{redirectURI},
		GrantTypes:    []string{"authorization_code", "refresh_token"},
		ResponseTypes: []string{"code"},
		ClientName:    clientName,
	}
	resp, err := oauthex.RegisterClient(ctx, registrationEndpoint, meta, hc)
	if err != nil {
		return workshop.OAuthRegistration{}, clean(err)
	}
	if resp == nil || resp.ClientID == "" {
		return workshop.OAuthRegistration{}, errors.New("oauth dynamic client registration returned no client_id")
	}
	return workshop.OAuthRegistration{
		ClientID:     resp.ClientID,
		ClientSecret: resp.ClientSecret,
	}, nil
}

// AuthorizeURL implements workshop.OAuthClient using golang.org/x/oauth2 with
// PKCE S256 and RFC 8707 resource parameter.
func (c *Client) AuthorizeURL(meta workshop.OAuthMetadata, clientID, redirectURI, state, verifier, resource string, scopes []string) (string, error) {
	cfg := oauth2.Config{
		ClientID:    clientID,
		RedirectURL: redirectURI,
		Scopes:      scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:  meta.AuthorizationEndpoint,
			TokenURL: meta.TokenEndpoint,
		},
	}
	return cfg.AuthCodeURL(
		state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("resource", resource),
	), nil
}

func (c *Client) now() time.Time {
	if c.Clock != nil {
		return c.Clock.Now()
	}
	return time.Now()
}

func (c *Client) tokenExpiry(tok *oauth2.Token) time.Time {
	if raw := tok.Extra("expires_in"); raw != nil {
		if secs, ok := raw.(float64); ok && secs > 0 {
			return c.now().Add(time.Duration(secs) * time.Second)
		}
	}
	return tok.Expiry
}

// Exchange implements workshop.OAuthClient using golang.org/x/oauth2 with PKCE
// verifier and RFC 8707 resource parameter through the egress HTTP client.
func (c *Client) Exchange(ctx context.Context, tokenEndpoint, clientID, clientSecret, redirectURI, code, verifier, resource string) (workshop.OAuthToken, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.oauthHTTPClient())
	cfg := oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURI,
		Endpoint:     oauth2.Endpoint{TokenURL: tokenEndpoint},
	}
	tok, err := cfg.Exchange(
		ctx,
		code,
		oauth2.VerifierOption(verifier),
		oauth2.SetAuthURLParam("resource", resource),
	)
	if err != nil {
		return workshop.OAuthToken{}, clean(err)
	}
	return workshop.OAuthToken{
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		TokenType:    tok.TokenType,
		Expiry:       c.tokenExpiry(tok),
	}, nil
}

// Refresh implements workshop.OAuthClient through the egress HTTP client,
// including the RFC 8707 resource parameter required by the MCP authorization spec.
func (c *Client) Refresh(ctx context.Context, tokenEndpoint, clientID, clientSecret, refreshToken, resource string) (workshop.OAuthToken, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	if resource != "" {
		form.Set("resource", resource)
	}
	if clientID != "" && clientSecret == "" {
		form.Set("client_id", clientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return workshop.OAuthToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if clientID != "" && clientSecret != "" {
		req.SetBasicAuth(url.QueryEscape(clientID), url.QueryEscape(clientSecret))
	}
	resp, err := c.oauthHTTPClient().Do(req)
	if err != nil {
		return workshop.OAuthToken{}, clean(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return workshop.OAuthToken{}, clean(err)
	}
	var payload struct {
		AccessToken      string  `json:"access_token"`
		RefreshToken     string  `json:"refresh_token"`
		TokenType        string  `json:"token_type"`
		ExpiresIn        float64 `json:"expires_in"`
		Error            string  `json:"error"`
		ErrorDescription string  `json:"error_description"`
	}
	_ = json.Unmarshal(body, &payload)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if payload.Error != "" {
			if payload.ErrorDescription != "" {
				return workshop.OAuthToken{}, fmt.Errorf("oauth refresh failed: %s (%s)", payload.Error, payload.ErrorDescription)
			}
			return workshop.OAuthToken{}, fmt.Errorf("oauth refresh failed: %s", payload.Error)
		}
		return workshop.OAuthToken{}, fmt.Errorf("oauth refresh failed: status %d", resp.StatusCode)
	}
	if payload.AccessToken == "" {
		return workshop.OAuthToken{}, errors.New("oauth refresh returned empty access_token")
	}
	var expiry time.Time
	if payload.ExpiresIn > 0 {
		expiry = c.now().Add(time.Duration(payload.ExpiresIn) * time.Second)
	}
	return workshop.OAuthToken{
		AccessToken:  payload.AccessToken,
		RefreshToken: payload.RefreshToken,
		TokenType:    payload.TokenType,
		Expiry:       expiry,
	}, nil
}
