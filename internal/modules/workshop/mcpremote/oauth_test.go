// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package mcpremote

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/egress"
)

type fakeOAuthMCP struct {
	srv          *httptest.Server
	mcpURL       string
	mu           sync.Mutex
	clientID     string
	clientSecret string
	codes        map[string]codeRecord
	accessToken  string
	refreshToken string
	tokenSeq     int
	failRefresh  bool
	requests     []string
}

type codeRecord struct {
	challenge   string
	redirectURI string
	resource    string
	clientID    string
}

func newFakeOAuthMCP(t *testing.T) *fakeOAuthMCP {
	t.Helper()
	f := &fakeOAuthMCP{codes: map[string]codeRecord{}}
	type qIn struct {
		Q string `json:"q"`
	}
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		s := mcp.NewServer(&mcp.Implementation{Name: "fake-oauth-mcp"}, nil)
		mcp.AddTool(s, &mcp.Tool{Name: "ping", Description: "Ping", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(_ context.Context, _ *mcp.CallToolRequest, in qIn) (*mcp.CallToolResult, any, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong: " + in.Q}}}, nil, nil
			})
		return s
	}, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		f.record("prm")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":              f.mcpURL,
			"authorization_servers": []string{f.srv.URL},
			"scopes_supported":      []string{"mcp:read", "mcp:write"},
		})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		f.record("asm")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                           f.srv.URL,
			"authorization_endpoint":           f.srv.URL + "/oauth/authorize",
			"token_endpoint":                   f.srv.URL + "/oauth/token",
			"registration_endpoint":            f.srv.URL + "/oauth/register",
			"response_types_supported":         []string{"code"},
			"grant_types_supported":            []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported": []string{"S256"},
			"scopes_supported":                 []string{"mcp:read", "mcp:write"},
		})
	})
	mux.HandleFunc("/oauth/register", func(w http.ResponseWriter, r *http.Request) {
		f.record("register")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.clientID = "dcr-client-1"
		f.clientSecret = "test-dcr-secret"
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"client_id":     "dcr-client-1",
			"client_secret": "test-dcr-secret",
			"redirect_uris": body["redirect_uris"],
		})
	})
	mux.HandleFunc("/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		f.record("authorize")
		q := r.URL.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("resource") != f.mcpURL {
			http.Error(w, "missing pkce or resource", http.StatusBadRequest)
			return
		}
		code := "auth-code-1"
		f.mu.Lock()
		f.codes[code] = codeRecord{
			challenge:   q.Get("code_challenge"),
			redirectURI: q.Get("redirect_uri"),
			resource:    q.Get("resource"),
			clientID:    q.Get("client_id"),
		}
		f.mu.Unlock()
		cb, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "bad redirect_uri", http.StatusBadRequest)
			return
		}
		cq := cb.Query()
		cq.Set("code", code)
		cq.Set("state", q.Get("state"))
		cb.RawQuery = cq.Encode()
		http.Redirect(w, r, cb.String(), http.StatusFound)
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		f.record("token")
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			rec, ok := f.codes[r.Form.Get("code")]
			if !ok {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			delete(f.codes, r.Form.Get("code"))
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != rec.challenge {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			f.tokenSeq++
			f.accessToken = fmt.Sprintf("oauth-access-token-%d-secretvalue", f.tokenSeq)
			f.refreshToken = fmt.Sprintf("oauth-refresh-token-%d-secretvalue", f.tokenSeq)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  f.accessToken,
				"refresh_token": f.refreshToken,
				"token_type":    "Bearer",
				"expires_in":    300,
			})
		case "refresh_token":
			if f.failRefresh || r.Form.Get("refresh_token") != f.refreshToken || r.Form.Get("resource") != f.mcpURL {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			f.tokenSeq++
			f.accessToken = fmt.Sprintf("oauth-access-token-%d-secretvalue", f.tokenSeq)
			f.refreshToken = fmt.Sprintf("oauth-refresh-token-%d-secretvalue", f.tokenSeq)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  f.accessToken,
				"refresh_token": f.refreshToken,
				"token_type":    "Bearer",
				"expires_in":    300,
			})
		default:
			http.Error(w, `{"error":"unsupported_grant_type"}`, http.StatusBadRequest)
		}
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		f.record("mcp")
		f.mu.Lock()
		want := f.accessToken
		f.mu.Unlock()
		if want == "" || r.Header.Get("Authorization") != "Bearer "+want {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource"`, f.srv.URL))
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mcpHandler.ServeHTTP(w, r)
	})

	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	f.mcpURL = f.srv.URL + "/mcp"
	return f
}

func (f *fakeOAuthMCP) record(step string) {
	f.mu.Lock()
	f.requests = append(f.requests, step)
	f.mu.Unlock()
}

func TestOAuthFlowDiscoverDCRExchangeRefreshAndCall(t *testing.T) {
	f := newFakeOAuthMCP(t)
	pol, _ := egress.ParsePolicy("127.0.0.1")
	fc := clock.NewManual(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	c := &Client{Policy: pol, Clock: fc}
	ctx := context.Background()

	// Unauthenticated MCP call reports ErrUnauthorized.
	if _, err := c.ListTools(ctx, workshop.Endpoint{URL: f.mcpURL}); !errors.Is(err, workshop.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized without bearer token, got %v", err)
	}

	meta, err := c.Discover(ctx, f.mcpURL)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if meta.Issuer != f.srv.URL || meta.RegistrationEndpoint == "" || len(meta.Scopes) != 2 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	redirectURI := "https://colony.example.com/api/v1/workshop/oauth/callback"
	reg, err := c.Register(ctx, meta.RegistrationEndpoint, redirectURI, "Colonyhall")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if reg.ClientID != "dcr-client-1" || reg.ClientSecret == "" {
		t.Fatalf("unexpected registration: %+v", reg)
	}

	verifier := c.GenerateVerifier()
	authURL, err := c.AuthorizeURL(meta, reg.ClientID, redirectURI, "state-123", verifier, f.mcpURL, meta.Scopes)
	if err != nil {
		t.Fatalf("authorize url: %v", err)
	}
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Get("resource") != f.mcpURL || u.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("authorize url missing resource/pkce: %s", authURL)
	}

	// Hit the fake authorize endpoint without following the redirect to colony.example.com.
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirect.Get(authURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize status: %d", resp.StatusCode)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "state-123" {
		t.Fatalf("unexpected callback redirect: %s", loc)
	}

	tok, err := c.Exchange(ctx, meta.TokenEndpoint, reg.ClientID, reg.ClientSecret, redirectURI, code, verifier, f.mcpURL)
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	if tok.AccessToken == "" || tok.RefreshToken == "" || !tok.Expiry.Equal(fc.Now().Add(300*time.Second)) {
		t.Fatalf("unexpected token: %+v", tok)
	}

	ep := workshop.Endpoint{URL: f.mcpURL, Header: map[string]string{"Authorization": "Bearer " + tok.AccessToken}}
	res, err := c.CallTool(ctx, ep, "ping", json.RawMessage(`{"q":"hello"}`))
	if err != nil || res.Text != "pong: hello" {
		t.Fatalf("call tool: %+v %v", res, err)
	}

	// Refresh without matching RFC 8707 resource is rejected by the server.
	if _, err := c.Refresh(ctx, meta.TokenEndpoint, reg.ClientID, reg.ClientSecret, tok.RefreshToken, ""); err == nil {
		t.Fatal("expected refresh without resource parameter to be rejected")
	}

	// Refresh rotates both access and refresh tokens when resource is sent.
	tok2, err := c.Refresh(ctx, meta.TokenEndpoint, reg.ClientID, reg.ClientSecret, tok.RefreshToken, f.mcpURL)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if tok2.AccessToken == tok.AccessToken || tok2.RefreshToken == tok.RefreshToken {
		t.Fatalf("expected rotated tokens: old=%+v new=%+v", tok, tok2)
	}
	// Old token is now rejected with ErrUnauthorized.
	if _, err := c.CallTool(ctx, ep, "ping", json.RawMessage(`{"q":"stale"}`)); !errors.Is(err, workshop.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized with old token, got %v", err)
	}
	ep2 := workshop.Endpoint{URL: f.mcpURL, Header: map[string]string{"Authorization": "Bearer " + tok2.AccessToken}}
	res2, err := c.CallTool(ctx, ep2, "ping", json.RawMessage(`{"q":"fresh"}`))
	if err != nil || res2.Text != "pong: fresh" {
		t.Fatalf("call tool after refresh: %+v %v", res2, err)
	}
}

func TestOAuthEgressRefusesDisallowedAddresses(t *testing.T) {
	f := newFakeOAuthMCP(t)
	// Empty egress policy refuses loopback addresses.
	c := &Client{}
	ctx := context.Background()

	if _, err := c.Discover(ctx, f.mcpURL); err == nil {
		t.Fatal("Discover reached loopback without egress allow rule")
	}
	if _, err := c.Register(ctx, f.srv.URL+"/oauth/register", "https://colony.example.com/cb", "Colonyhall"); err == nil {
		t.Fatal("Register reached loopback without egress allow rule")
	}
	if _, err := c.Exchange(ctx, f.srv.URL+"/oauth/token", "cid", "csec", "https://colony.example.com/cb", "code", "verifier", f.mcpURL); err == nil {
		t.Fatal("Exchange reached loopback without egress allow rule")
	}
	if _, err := c.Refresh(ctx, f.srv.URL+"/oauth/token", "cid", "csec", "rtok", f.mcpURL); err == nil {
		t.Fatal("Refresh reached loopback without egress allow rule")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) != 0 {
		t.Fatalf("disallowed server received requests: %v", f.requests)
	}
}

func TestOAuthEgressRefusesInternalMetadataEndpoint(t *testing.T) {
	// Even if a server returns an internal authorization/token endpoint, CheckURL refuses it.
	pol := egress.Policy{}
	if _, err := pol.CheckURL("http://127.0.0.1:8080/oauth/token"); err == nil {
		t.Fatal("expected CheckURL to refuse internal http URL")
	}
	if _, err := pol.CheckURL("javascript:alert(1)"); err == nil {
		t.Fatal("expected CheckURL to refuse javascript scheme")
	}
}
