// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/preview"
)

func sendServer(t *testing.T, f *fixture, nets bool) *httptest.Server {
	t.Helper()
	svc := &preview.Service{Store: f.store, Directory: directory{}, Clock: f.clock}
	auth := fakeAuth{by: map[string]identity.Actor{"admin": admin, "member": member, "stranger": stranger, "agent": agent}}
	mux := http.NewServeMux()
	allowed := DefaultNets
	if nets {
		allowed = testNets
	}
	RegisterSend(mux, svc, func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(auth, h) }, slog.New(slog.DiscardHandler), allowed)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func send(t *testing.T, srv *httptest.Server, f *fixture, token string, body any) (int, apispec.PreviewSendResponse) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", srv.URL+"/api/v1/previews/"+f.running.ID.String()+"/send", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var out apispec.PreviewSendResponse
	if res.StatusCode == http.StatusOK {
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
	}
	return res.StatusCode, out
}

// The API panel's sender: the request is built from the panel's fields
// under the proxy's base path, the person's credentials and the preview's
// cookies stay out, a redirect is the answer, and the same people and
// addresses are refused as by the proxy.
func TestSendToPreview(t *testing.T) {
	var got *http.Request
	var gotBody string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(r.Context())
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		http.SetCookie(w, &http.Cookie{Name: "app", Value: "kept"})
		if r.URL.Query().Get("go") == "away" {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":7}`))
	}))
	defer backend.Close()
	f := newFixture(t, backend.URL, owned)
	srv := sendServer(t, f, true)

	st, res := send(t, srv, f, "member", map[string]any{"method": "POST", "path": "/api/results?x=1", "body": `{"score":7}`,
		"headers": []map[string]string{{"name": "content-type", "value": "application/json"}, {"name": "Host", "value": "evil"},
			{"name": "Cookie", "value": httpx.SessionCookie + "=stolen; app=1"}}})
	if st != http.StatusOK || res.Status != http.StatusCreated || res.Body != `{"id":7}` || res.Truncated || res.Binary {
		t.Fatalf("send: %d %+v", st, res)
	}
	prefix := "/api/v1/previews/" + f.running.ID.String() + "/proxy"
	if got.Method != "POST" || got.URL.RequestURI() != prefix+"/api/results?x=1" || gotBody != `{"score":7}` ||
		got.Header.Get("Content-Type") != "application/json" || got.Header.Get("X-Forwarded-Prefix") != prefix ||
		got.Host == "evil" || got.Header.Get("Authorization") != "" || strings.Contains(got.Header.Get("Cookie"), "stolen") {
		t.Fatalf("the preview got: %s %s %v %q", got.Method, got.URL, got.Header, gotBody)
	}
	for _, h := range res.Headers {
		if h.Name == "Set-Cookie" {
			t.Fatal("the preview's cookie came back")
		}
	}
	if st, res := send(t, srv, f, "member", map[string]any{"method": "GET", "path": "/?go=away"}); st != http.StatusOK || res.Status != http.StatusFound {
		t.Fatalf("a redirect is the answer: %d %+v", st, res)
	}
	for name, c := range map[string]struct {
		token string
		body  map[string]any
		want  int
	}{
		"an agent":            {"agent", map[string]any{"method": "GET", "path": "/"}, http.StatusForbidden},
		"another workspace":   {"stranger", map[string]any{"method": "GET", "path": "/"}, http.StatusNotFound},
		"no leading slash":    {"member", map[string]any{"method": "GET", "path": "http://169.254.169.254/"}, http.StatusBadRequest},
		"an unknown method":   {"member", map[string]any{"method": "TRACE", "path": "/"}, http.StatusBadRequest},
		"a body over 512 KiB": {"member", map[string]any{"method": "POST", "path": "/", "body": strings.Repeat("x", 600<<10)}, http.StatusBadRequest},
		"a header injection":  {"member", map[string]any{"method": "GET", "path": "/", "headers": []map[string]string{{"name": "X", "value": "a\r\nB: c"}}}, http.StatusBadRequest},
	} {
		if st, _ := send(t, srv, f, c.token, c.body); st != c.want {
			t.Fatalf("%s: %d, want %d", name, st, c.want)
		}
	}
	// Loopback is not allowed by default: refused like the proxy.
	if st, _ := send(t, sendServer(t, f, false), f, "member", map[string]any{"method": "GET", "path": "/"}); st != http.StatusBadGateway {
		t.Fatalf("a refused address: %d, want 502", st)
	}
}
