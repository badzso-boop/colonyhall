// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/preview"
	"colonyhall/internal/platform/ptr"
)

// Limits of one request sent from the Focus API panel.
const (
	sendMaxPath    = 2000
	sendMaxHeaders = 50
	sendMaxBody    = 1 << 20 // the answer's body
	// sendMaxInBody is the request's body: the whole JSON request must fit
	// httpx.Decode's 1 MiB.
	sendMaxInBody = 512 << 10
	sendTimeout   = 30 * time.Second
)

// errBadSend: the panel's request is not one the sender takes.
var errBadSend = errors.New("invalid request: method, path (starting with /), headers or body")

// errUnreachable: the preview is not running, or did not answer.
var errUnreachable = errors.New("the preview is not running or did not answer")

func init() {
	httpx.RegisterValidation(errBadSend)
	httpx.RegisterStatus(http.StatusBadGateway, errUnreachable)
}

var sendMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"}

// Headers the panel never sets: the connection's own, and the person's
// Colonyhall credentials (they are never in the request anyway).
var sendDropped = []string{"Host", "Connection", "Content-Length", "Transfer-Encoding", "Upgrade", "Te", "Trailer",
	"Proxy-Authorization", "Keep-Alive", httpx.CSRFHeader}

// RegisterSend mounts the API panel's request sender (docs/27 10.2): the
// server sends one request to a preview, as the proxy would, and returns
// the answer as data. The answer is shown as text, never run on the app's
// origin; the person's session never reaches the preview (the request is
// built anew from the panel's fields). The dialler refuses the same
// addresses as the proxy's.
func RegisterSend(mux *http.ServeMux, svc *preview.Service, wrap func(http.HandlerFunc) http.Handler, logger *slog.Logger, allowed []netip.Prefix) {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: dialGuard(allowed)}
	client := &http.Client{
		Timeout:   sendTimeout,
		Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: sendTimeout},
		// A redirect is the answer: the panel shows it.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	mux.Handle("POST /api/v1/previews/{previewId}/send", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "previewId")
		if !ok {
			return
		}
		var in apispec.PreviewSendRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		method := strings.ToUpper(string(in.Method))
		hs := ptr.Value(in.Headers)
		body := ptr.Value(in.Body)
		if !slices.Contains(sendMethods, method) || !strings.HasPrefix(in.Path, "/") || len(in.Path) > sendMaxPath ||
			strings.ContainsAny(in.Path, "\r\n") || len(hs) > sendMaxHeaders || len(body) > sendMaxInBody {
			httpx.Error(w, r, errBadSend)
			return
		}
		a := httpx.Actor(r)
		p, err := svc.ProxyTarget(r.Context(), a, id)
		if errors.Is(err, preview.ErrOffline) {
			err = errUnreachable
		}
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		target, err := url.Parse(p.URL)
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
			httpx.Error(w, r, errUnreachable)
			return
		}
		// The preview runs under the proxy's base path (COLONY_PREVIEW_BASE).
		prefix := "/api/v1/previews/" + id.String() + "/proxy"
		out, err := http.NewRequestWithContext(r.Context(), method, target.Scheme+"://"+target.Host+prefix+in.Path, bytes.NewReader([]byte(body)))
		if err != nil {
			httpx.Error(w, r, errBadSend)
			return
		}
		for _, h := range hs {
			name := http.CanonicalHeaderKey(strings.TrimSpace(h.Name))
			if name == "" || strings.ContainsAny(name, ": \t\r\n") || strings.ContainsAny(h.Value, "\r\n") {
				httpx.Error(w, r, errBadSend)
				return
			}
			if slices.Contains(sendDropped, name) {
				continue
			}
			out.Header.Add(name, h.Value)
		}
		out.Header.Set("X-Forwarded-Prefix", prefix)
		stripSessionCookies(out)
		start := time.Now()
		res, err := client.Do(out)
		if err != nil {
			if errors.Is(err, errBlockedTarget) {
				logger.Warn("preview send: refused address", "preview", id, "target", target.Host)
			}
			httpx.Error(w, r, errUnreachable)
			return
		}
		defer func() { _ = res.Body.Close() }()
		data, err := io.ReadAll(io.LimitReader(res.Body, sendMaxBody+1))
		if err != nil {
			httpx.Error(w, r, errUnreachable)
			return
		}
		resp := apispec.PreviewSendResponse{Status: res.StatusCode, DurationMs: time.Since(start).Milliseconds(), Headers: []apispec.PreviewSendHeader{}}
		if len(data) > sendMaxBody {
			data, resp.Truncated = data[:sendMaxBody], true
		}
		if utf8.Valid(data) {
			resp.Body = string(data)
		} else {
			resp.Binary = true // shown as its size only
		}
		resp.Size = len(data)
		names := make([]string, 0, len(res.Header))
		for k := range res.Header {
			if k != "Set-Cookie" { // the preview's cookies stay with the preview
				names = append(names, k)
			}
		}
		slices.Sort(names)
		for _, k := range names[:min(len(names), sendMaxHeaders)] {
			resp.Headers = append(resp.Headers, apispec.PreviewSendHeader{Name: k, Value: strings.Join(res.Header.Values(k), ", ")})
		}
		httpx.JSON(w, http.StatusOK, resp)
	}))
}
