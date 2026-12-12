// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/ids"
)

// registerAttachments mounts the runner's upload and the readers' download
// of a run's attachments (Q-59 option A).
func registerAttachments(mux *http.ServeMux, svc *testruns.Service, auth identity.RequestAuthenticator) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(auth, h) }

	mux.Handle("POST /api/v1/test-runs/{testRunId}/attachments", wrap(func(w http.ResponseWriter, r *http.Request) {
		uploadAttachment(w, r, svc, func(runID ids.ID, name string, body io.Reader) (testruns.StoredArtifact, error) {
			return svc.AddAttachment(r.Context(), httpx.Actor(r), runID, name, body)
		})
	}))

	mux.Handle("GET /api/v1/test-runs/{testRunId}/attachments/{fileId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		runID, ok := httpx.PathID(w, r, "testRunId")
		if !ok {
			return
		}
		fileID, ok := httpx.PathID(w, r, "fileId")
		if !ok {
			return
		}
		a, rc, err := svc.OpenAttachment(r.Context(), httpx.Actor(r), runID, fileID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		defer func() { _ = rc.Close() }()
		serveAttachment(w, r, a, rc)
	}))
}

// inlineImages are shown in the run's view; anything else downloads.
var inlineImages = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

func serveAttachment(w http.ResponseWriter, r *http.Request, a testruns.StoredArtifact, rc io.Reader) {
	mime := a.ContentType
	disposition := "attachment"
	switch {
	case inlineImages[mime]:
		disposition = "inline"
	case strings.Contains(mime, "html") || strings.Contains(mime, "svg") || mime == "":
		// Never render markup from a test tool in the app's origin.
		mime = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, a.Name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if rs, ok := rc.(io.ReadSeeker); ok {
		http.ServeContent(w, r, a.Name, a.CreatedAt, rs)
		return
	}
	w.Header().Set("Content-Length", strconv.FormatInt(a.Size, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

// uploadAttachment reads the multipart field "file" and hands it to store.
func uploadAttachment(w http.ResponseWriter, r *http.Request, svc *testruns.Service,
	store func(runID ids.ID, name string, body io.Reader) (testruns.StoredArtifact, error)) {
	runID, ok := httpx.PathID(w, r, "testRunId")
	if !ok {
		return
	}
	limit := svc.MaxUploadBytes
	if limit <= 0 {
		limit = 25 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		httpx.Error(w, r, &httpx.BadRequest{Detail: "expected multipart/form-data"})
		return
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		a, err := store(runID, part.FileName(), part)
		_ = part.Close()
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, attachmentToAPI(a))
		return
	}
	httpx.Error(w, r, &httpx.BadRequest{Detail: "missing 'file' field in multipart form"})
}

func attachmentToAPI(a testruns.StoredArtifact) apispec.TestRunAttachment {
	return apispec.TestRunAttachment{FileId: a.FileID, Name: a.Name, ContentType: a.ContentType, Size: a.Size}
}
