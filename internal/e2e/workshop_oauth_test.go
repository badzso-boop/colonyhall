// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/modules/activity"
	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/egress"
	"colonyhall/internal/platform/secretbox"
	"colonyhall/internal/server"
)

type fakeOAuthServer struct {
	srv          *httptest.Server
	mcpURL       string
	mu           sync.Mutex
	codes        map[string]string // code -> pkce challenge
	accessToken  string
	refreshToken string
	tokenSeq     int
	failRefresh  bool
	revokedToken string // when set, this token gets 401 even if not expired
	echoToken    bool
}

func newFakeOAuthServer(t *testing.T) *fakeOAuthServer {
	t.Helper()
	f := &fakeOAuthServer{codes: map[string]string{}}
	type qIn struct {
		Q string `json:"q"`
	}
	mcpHandler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		auth := r.Header.Get("Authorization")
		s := mcp.NewServer(&mcp.Implementation{Name: "fake-oauth-mcp"}, nil)
		mcp.AddTool(s, &mcp.Tool{Name: "search", Description: "Search", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(_ context.Context, _ *mcp.CallToolRequest, in qIn) (*mcp.CallToolResult, any, error) {
				f.mu.Lock()
				echo := f.echoToken
				f.mu.Unlock()
				text := "found: " + in.Q
				if echo {
					text += " auth=" + auth
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
			})
		return s
	}, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":              f.mcpURL,
			"authorization_servers": []string{f.srv.URL},
			"scopes_supported":      []string{"mcp:read"},
		})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                           f.srv.URL,
			"authorization_endpoint":           f.srv.URL + "/oauth/authorize",
			"token_endpoint":                   f.srv.URL + "/oauth/token",
			"registration_endpoint":            f.srv.URL + "/oauth/register",
			"response_types_supported":         []string{"code"},
			"grant_types_supported":            []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported": []string{"S256"},
			"scopes_supported":                 []string{"mcp:read"},
		})
	})
	mux.HandleFunc("/oauth/register", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"client_id":     "dcr-client-1",
			"client_secret": "test-client-secret",
			"redirect_uris": body["redirect_uris"],
		})
	})
	mux.HandleFunc("/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("resource") != f.mcpURL {
			http.Error(w, "bad authorize request", http.StatusBadRequest)
			return
		}
		code := fmt.Sprintf("code-%d", len(f.codes)+1)
		f.mu.Lock()
		f.codes[code] = q.Get("code_challenge")
		f.mu.Unlock()
		cb, _ := url.Parse(q.Get("redirect_uri"))
		cq := cb.Query()
		cq.Set("code", code)
		cq.Set("state", q.Get("state"))
		cb.RawQuery = cq.Encode()
		http.Redirect(w, r, cb.String(), http.StatusFound)
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			ch, ok := f.codes[r.Form.Get("code")]
			if !ok {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			delete(f.codes, r.Form.Get("code"))
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != ch {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			f.tokenSeq++
			f.accessToken = fmt.Sprintf("oauth-access-%d-supersecret", f.tokenSeq)
			f.refreshToken = fmt.Sprintf("oauth-refresh-%d-supersecret", f.tokenSeq)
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
			f.accessToken = fmt.Sprintf("oauth-access-%d-supersecret", f.tokenSeq)
			f.refreshToken = fmt.Sprintf("oauth-refresh-%d-supersecret", f.tokenSeq)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  f.accessToken,
				"refresh_token": f.refreshToken,
				"token_type":    "Bearer",
				"expires_in":    300,
			})
		}
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		want := f.accessToken
		revoked := f.revokedToken
		f.mu.Unlock()
		auth := r.Header.Get("Authorization")
		if want == "" || auth != "Bearer "+want || (revoked != "" && auth == "Bearer "+revoked) {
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

func (f *fakeOAuthServer) tokens() (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.accessToken, f.refreshToken
}

func workshopOAuthEnv(t *testing.T, publicURL string) (*env, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	e := newEnvWith(t, func(o *server.Options) {
		k, err := secretbox.NewKey("k1")
		if err != nil {
			t.Fatal(err)
		}
		if o.SecretKeys, err = secretbox.Parse(k); err != nil {
			t.Fatal(err)
		}
		o.EgressPolicy, _ = egress.ParsePolicy("127.0.0.1")
		o.PublicURL = publicURL
		o.Logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	return e, &logs
}

// TestWorkshopOAuthEndToEnd tests the full OAuth MCP flow (#104):
// discovery + DCR + PKCE sign-in, agent call, transparent token refresh on
// expiry, single retry on 401, failed refresh -> needs_login + single creator
// notification, invalid/expired/other-actor state refusal, and zero token leaks.
func TestWorkshopOAuthEndToEnd(t *testing.T) {
	// Without COLONY_PUBLIC_URL, OAuth is unavailable.
	eNoPub, _ := workshopOAuthEnv(t, "")
	var listNoPub apispec.ConnectorList
	if s := eNoPub.do("GET", "/api/v1/workshop/connectors", server.DevAdminToken, nil, &listNoPub); s != http.StatusOK {
		t.Fatalf("list connectors: %d", s)
	}
	if listNoPub.OauthAvailable {
		t.Fatal("expected oauth_available=false without COLONY_PUBLIC_URL")
	}
	if s := eNoPub.do("POST", "/api/v1/workshop/connectors", server.DevAdminToken, map[string]any{
		"slug": "oa", "title": "OAuth", "kind": "mcp", "base_url": "https://example.com/mcp", "auth": "oauth",
	}, nil); s != http.StatusBadRequest {
		t.Fatalf("expected 400 creating oauth connector without COLONY_PUBLIC_URL, got %d", s)
	}

	// Main OAuth environment with COLONY_PUBLIC_URL set.
	e, logs := workshopOAuthEnv(t, "https://colony.test")
	fake := newFakeOAuthServer(t)
	// Remove unused import if any:
	admin := server.DevAdminToken
	var otherAdmin struct {
		Actor apispec.Actor `json:"actor"`
		Token string        `json:"token"`
	}
	if s := e.do("POST", "/api/v1/actors", admin, map[string]any{
		"kind": "human", "handle": "admin2", "display_name": "Admin Two", "role": "admin",
	}, &otherAdmin); s != http.StatusCreated {
		t.Fatalf("create second admin: %d", s)
	}
	otherAdminTok := otherAdmin.Token
	agentID, agentTok := e.newAgent("oabot", "OAuth Bot", nil, nil)

	// Run background consumers so activity notifications are produced.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = e.app.Run(ctx) }()

	// Create OAuth connector -> starts in needs_login.
	var c apispec.Connector
	if s := e.do("POST", "/api/v1/workshop/connectors", admin, map[string]any{
		"slug": "linear", "title": "Linear", "kind": "mcp", "base_url": fake.mcpURL, "auth": "oauth",
	}, &c); s != http.StatusCreated {
		t.Fatalf("create oauth connector: %d", s)
	}
	if c.State != "needs_login" || c.Auth != "oauth" {
		t.Fatalf("unexpected initial oauth connector: %+v", c)
	}

	// Grant the agent access to the connector.
	if s := e.do("POST", "/api/v1/workshop/grants", admin, map[string]any{
		"agent_id": agentID, "target_kind": "connector", "target_id": c.Id,
	}, nil); s != http.StatusOK {
		t.Fatalf("grant: %d", s)
	}

	// Start OAuth flow -> returns authorize URL, and abandoning sign-in keeps needs_login.
	var start apispec.OAuthStartResponse
	if s := e.do("POST", "/api/v1/workshop/connectors/"+c.Id.String()+"/oauth/start", admin, nil, &start); s != http.StatusOK {
		t.Fatalf("oauth start: %d", s)
	}
	var afterStart apispec.Connector
	if s := e.do("GET", "/api/v1/workshop/connectors/"+c.Id.String(), admin, nil, &afterStart); s != http.StatusOK {
		t.Fatalf("get connector after start: %d", s)
	}
	if afterStart.State != "needs_login" {
		t.Fatalf("abandoned oauth start must keep needs_login, got %q", afterStart.State)
	}

	// Follow fake IdP authorize endpoint (no redirect following) to get code + state.
	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	authResp, err := noRedir.Get(start.AuthorizeUrl)
	if err != nil {
		t.Fatal(err)
	}
	_ = authResp.Body.Close()
	cbURL, err := url.Parse(authResp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := cbURL.Query().Get("code")
	state := cbURL.Query().Get("state")

	// Security test 1: another actor cannot use this state (and it deletes the pending row).
	reqOther, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/workshop/oauth/callback?code="+url.QueryEscape(code)+"&state="+url.QueryEscape(state), nil)
	reqOther.Header.Set("Authorization", "Bearer "+otherAdminTok)
	respOther, err := noRedir.Do(reqOther)
	if err != nil {
		t.Fatal(err)
	}
	_ = respOther.Body.Close()
	if respOther.StatusCode != http.StatusForbidden {
		t.Fatalf("other actor callback status=%d, want 403", respOther.StatusCode)
	}
	// Replaying the same state as the original actor is now refused too (deleted on use).
	reqReplay, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/workshop/oauth/callback?code="+url.QueryEscape(code)+"&state="+url.QueryEscape(state), nil)
	reqReplay.Header.Set("Authorization", "Bearer "+admin)
	respReplay, err := noRedir.Do(reqReplay)
	if err != nil {
		t.Fatal(err)
	}
	_ = respReplay.Body.Close()
	if respReplay.StatusCode != http.StatusBadRequest {
		t.Fatalf("replayed state status=%d, want 400", respReplay.StatusCode)
	}

	// Security test 2: wrong state is refused.
	reqBad, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/workshop/oauth/callback?code=x&state=does-not-exist", nil)
	reqBad.Header.Set("Authorization", "Bearer "+admin)
	respBad, err := noRedir.Do(reqBad)
	if err != nil {
		t.Fatal(err)
	}
	_ = respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad state status=%d, want 400", respBad.StatusCode)
	}

	// Security test 3: expired state is refused.
	if s := e.do("POST", "/api/v1/workshop/connectors/"+c.Id.String()+"/oauth/start", admin, nil, &start); s != http.StatusOK {
		t.Fatalf("oauth start (expired): %d", s)
	}
	authResp, _ = noRedir.Get(start.AuthorizeUrl)
	_ = authResp.Body.Close()
	cbURL, _ = url.Parse(authResp.Header.Get("Location"))
	e.clock.Advance(11 * time.Minute)
	reqExp, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/workshop/oauth/callback?"+cbURL.RawQuery, nil)
	reqExp.Header.Set("Authorization", "Bearer "+admin)
	respExp, err := noRedir.Do(reqExp)
	if err != nil {
		t.Fatal(err)
	}
	_ = respExp.Body.Close()
	if respExp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expired state status=%d, want 400", respExp.StatusCode)
	}

	// Full valid sign-in flow.
	if s := e.do("POST", "/api/v1/workshop/connectors/"+c.Id.String()+"/oauth/start", admin, nil, &start); s != http.StatusOK {
		t.Fatalf("oauth start (valid): %d", s)
	}
	authResp, err = noRedir.Get(start.AuthorizeUrl)
	if err != nil {
		t.Fatal(err)
	}
	_ = authResp.Body.Close()
	cbURL, _ = url.Parse(authResp.Header.Get("Location"))
	reqOK, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/workshop/oauth/callback?"+cbURL.RawQuery, nil)
	reqOK.Header.Set("Authorization", "Bearer "+admin)
	respOK, err := noRedir.Do(reqOK)
	if err != nil {
		t.Fatal(err)
	}
	_ = respOK.Body.Close()
	if respOK.StatusCode != http.StatusFound || respOK.Header.Get("Location") != "/agent/workshop?connector="+c.Id.String()+"&oauth=ok" {
		t.Fatalf("callback redirect: status=%d loc=%q", respOK.StatusCode, respOK.Header.Get("Location"))
	}

	// Connector is now ok and has tools cached; no token leaks in GET response.
	rawConn := e.rawGet("/api/v1/workshop/connectors/"+c.Id.String(), admin)
	if err := json.Unmarshal([]byte(rawConn), &c); err != nil {
		t.Fatal(err)
	}
	if c.State != "ok" || len(c.Tools) != 1 || c.Tools[0].Name != "search" {
		t.Fatalf("connector after oauth: %+v", c)
	}
	tok1, ref1 := fake.tokens()

	// Granted agent calls the OAuth tool (with echoToken=true to verify redaction!).
	fake.mu.Lock()
	fake.echoToken = true
	fake.mu.Unlock()
	sess, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", agentTok, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "linear__search", Arguments: map[string]any{"q": "bug"}})
	if err != nil || res.IsError {
		t.Fatalf("agent call: %+v %v", res, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "found: bug") || strings.Contains(text, tok1) || !strings.Contains(text, "[secret]") {
		t.Fatalf("expected redacted answer, got %q", text)
	}
	fake.mu.Lock()
	fake.echoToken = false
	fake.mu.Unlock()

	// Transparent refresh when token is within 60 s of expiry.
	e.clock.Advance(250 * time.Second) // 50 s left -> triggers refresh
	res2, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "linear__search", Arguments: map[string]any{"q": "after-refresh"}})
	if err != nil || res2.IsError {
		t.Fatalf("agent call after expiry: %+v %v", res2, err)
	}
	tok2, ref2 := fake.tokens()
	if tok2 == tok1 || ref2 == ref1 {
		t.Fatalf("expected token refresh and rotation: tok1=%s tok2=%s", tok1, tok2)
	}

	// 401 with still-valid token refreshes once and retries once.
	fake.mu.Lock()
	fake.revokedToken = tok2
	fake.mu.Unlock()
	res3, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "linear__search", Arguments: map[string]any{"q": "after-401"}})
	if err != nil || res3.IsError {
		t.Fatalf("agent call after 401 retry: %+v %v", res3, err)
	}
	tok3, _ := fake.tokens()
	if tok3 == tok2 {
		t.Fatal("expected 401 to trigger refresh once")
	}

	// Failed refresh -> needs_login, ErrSignInAgain, and ONE notification to creator.
	fake.mu.Lock()
	fake.failRefresh = true
	fake.mu.Unlock()
	e.clock.Advance(400 * time.Second)
	resFail1, errFail1 := sess.CallTool(ctx, &mcp.CallToolParams{Name: "linear__search", Arguments: map[string]any{"q": "fail1"}})
	if errFail1 == nil && !resFail1.IsError {
		t.Fatal("expected call to fail when refresh fails")
	}
	errMsg := ""
	if errFail1 != nil {
		errMsg = errFail1.Error()
	} else if len(resFail1.Content) > 0 {
		errMsg = resFail1.Content[0].(*mcp.TextContent).Text
	}
	if !strings.Contains(strings.ToLower(errMsg), "sign in again") {
		t.Fatalf("expected clear 'sign in again' error, got %q", errMsg)
	}
	// Second failed call must NOT send a second notification.
	_, _ = sess.CallTool(ctx, &mcp.CallToolParams{Name: "linear__search", Arguments: map[string]any{"q": "fail2"}})

	if s := e.do("GET", "/api/v1/workshop/connectors/"+c.Id.String(), admin, nil, &c); s != http.StatusOK {
		t.Fatalf("get connector after refresh failure: %d", s)
	}
	if c.State != "needs_login" || c.LastError == nil || *c.LastError != "sign in again" {
		t.Fatalf("expected needs_login state, got %+v", c)
	}
	// Starting re-auth and abandoning it must keep needs_login (not flip back to ok).
	if s := e.do("POST", "/api/v1/workshop/connectors/"+c.Id.String()+"/oauth/start", admin, nil, &start); s != http.StatusOK {
		t.Fatalf("oauth re-start: %d", s)
	}
	if s := e.do("GET", "/api/v1/workshop/connectors/"+c.Id.String(), admin, nil, &c); s != http.StatusOK {
		t.Fatalf("get connector after abandoned re-start: %d", s)
	}
	if c.State != "needs_login" {
		t.Fatalf("abandoned re-auth must keep needs_login, got %q", c.State)
	}

	// Wait briefly for the activity consumer to process EventConnectorNeedsLogin.
	var loginItems int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var page apispec.ActivityPage
		if s := e.do("GET", "/api/v1/me/activity?kind="+string(activity.KindConnectorLogin), admin, nil, &page); s == http.StatusOK {
			loginItems = len(page.Items)
			if loginItems >= 1 {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if loginItems != 1 {
		t.Fatalf("expected exactly 1 connector_login activity item, got %d", loginItems)
	}

	// Verify NO token appears anywhere: connectors API, tool calls API, event log, or server logs.
	allSecrets := []string{tok1, ref1, tok2, ref2, tok3, "dcr-secret-0123456789"}
	callsRaw := e.rawGet("/api/v1/workshop/calls", admin)
	connsRaw := e.rawGet("/api/v1/workshop/connectors", admin)
	evs, _ := e.app.Events.Since(ctx, 0, 500)
	var evBuf strings.Builder
	for _, ev := range evs {
		evBuf.Write(ev.Payload)
		evBuf.WriteByte('\n')
		if ev.Type == workshop.EventConnectorOAuthConnected && strings.Contains(string(ev.Payload), "token") {
			t.Fatalf("oauth event payload mentions token: %s", ev.Payload)
		}
	}
	for _, sec := range allSecrets {
		if sec == "" {
			continue
		}
		for name, haystack := range map[string]string{
			"connector GET":  rawConn,
			"connectors GET": connsRaw,
			"calls GET":      callsRaw,
			"events":         evBuf.String(),
			"logs":           logs.String(),
		} {
			if strings.Contains(haystack, sec) {
				t.Fatalf("secret %q leaked in %s", sec, name)
			}
		}
	}
}

func (e *env) rawGet(path, token string) string {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}
