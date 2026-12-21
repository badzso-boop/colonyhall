// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/ids"
)

func connectorVersionToAPI(v workshop.ConnectorVersion) apispec.ConnectorVersion {
	out := apispec.ConnectorVersion{
		Id:           v.ID,
		ConnectorId:  v.ConnectorID,
		Version:      v.Version,
		SourceKind:   apispec.ConnectorVersionSourceKind(v.SourceKind),
		Runtime:      apispec.ConnectorVersionRuntime(v.Runtime),
		StartCommand: v.StartCommand,
		StartArgs:    append([]string{}, v.StartArgs...),
		CreatedBy:    v.CreatedBy,
		CreatedAt:    v.CreatedAt,
	}
	if v.ArchiveSHA256 != "" {
		out.ArchiveSha256 = httpx.Ptr(v.ArchiveSHA256)
	}
	if v.ArchiveFormat != "" {
		out.ArchiveFormat = httpx.Ptr(v.ArchiveFormat)
	}
	if v.ArchiveSize > 0 {
		out.ArchiveSize = httpx.Ptr(v.ArchiveSize)
	}
	if v.GitURL != "" {
		out.GitUrl = httpx.Ptr(v.GitURL)
	}
	if v.GitRef != "" {
		out.GitRef = httpx.Ptr(v.GitRef)
	}
	if v.InstallCommand != "" {
		out.InstallCommand = httpx.Ptr(v.InstallCommand)
	}
	if v.BuildCommand != "" {
		out.BuildCommand = httpx.Ptr(v.BuildCommand)
	}
	if v.RiskAcceptedBy != ids.Nil {
		out.RiskAcceptedBy = httpx.Ptr(v.RiskAcceptedBy)
	}
	if v.RiskAcceptedAt != nil {
		out.RiskAcceptedAt = v.RiskAcceptedAt
	}
	return out
}

func readUploadedArchive(r *http.Request) (string, []byte, error) {
	// Cap total multipart body to MaxArchiveBytes + 2 MiB overhead.
	r.Body = http.MaxBytesReader(nil, r.Body, workshop.MaxArchiveBytes+(2<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		if strings.Contains(err.Error(), "request body too large") {
			return "", nil, workshop.ErrArchiveTooLarge
		}
		return "", nil, workshop.ErrBadArchive
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return "", nil, workshop.ErrBadArchive
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, workshop.MaxArchiveBytes+1))
	if err != nil {
		return "", nil, workshop.ErrBadArchive
	}
	if int64(len(raw)) > workshop.MaxArchiveBytes {
		return "", nil, workshop.ErrArchiveTooLarge
	}
	return hdr.Filename, raw, nil
}

func registerCustomMCP(mux *http.ServeMux, svc *workshop.Service, wrap func(http.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/v1/workshop/connectors/inspect-archive", wrap(func(w http.ResponseWriter, r *http.Request) {
		name, raw, err := readUploadedArchive(r)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		ins, err := svc.InspectConnectorArchive(httpx.Actor(r), name, raw)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.InspectArchiveResponse{
			Sha256:        ins.SHA256,
			Format:        apispec.InspectArchiveResponseFormat(ins.Format),
			ArchiveBytes:  ins.ArchiveBytes,
			UnpackedBytes: ins.UnpackedBytes,
			FileCount:     ins.FileCount,
		}
		if ins.Runtime != "" {
			rt := apispec.InspectArchiveResponseRuntime(ins.Runtime)
			out.Runtime = &rt
		}
		if ins.InstallCommand != "" {
			out.InstallCommand = httpx.Ptr(ins.InstallCommand)
		}
		if ins.BuildCommand != "" {
			out.BuildCommand = httpx.Ptr(ins.BuildCommand)
		}
		if ins.StartCommand != "" {
			out.StartCommand = httpx.Ptr(ins.StartCommand)
		}
		if len(ins.StartArgs) > 0 {
			args := append([]string{}, ins.StartArgs...)
			out.StartArgs = &args
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/workshop/connectors/{connectorId}/versions", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "connectorId")
		if !ok {
			return
		}
		vs, err := svc.ListConnectorVersions(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ConnectorVersionList{Versions: make([]apispec.ConnectorVersion, len(vs))}
		for i, v := range vs {
			out.Versions[i] = connectorVersionToAPI(v)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/workshop/connectors/{connectorId}/versions", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "connectorId")
		if !ok {
			return
		}
		var in workshop.CreateVersionInput
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/form-data") {
			name, raw, err := readUploadedArchive(r)
			if err != nil && r.FormValue("source_kind") != workshop.SourceGit {
				httpx.Error(w, r, err)
				return
			}
			in.SourceKind = r.FormValue("source_kind")
			if in.SourceKind == "" {
				in.SourceKind = workshop.SourceArchive
			}
			in.ArchiveName = name
			in.ArchiveBytes = raw
			in.GitURL = r.FormValue("git_url")
			in.GitRef = r.FormValue("git_ref")
			in.Runtime = r.FormValue("runtime")
			in.InstallCommand = r.FormValue("install_command")
			in.BuildCommand = r.FormValue("build_command")
			in.StartCommand = r.FormValue("start_command")
			if rawArgs := strings.TrimSpace(r.FormValue("start_args")); rawArgs != "" {
				var args []string
				if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
					httpx.Error(w, r, workshop.ErrBadCommand)
					return
				}
				in.StartArgs = args
			}
			in.AcceptRisk = r.FormValue("accept_risk") == "true"
		} else {
			var req apispec.CreateConnectorVersionRequest
			if err := httpx.Decode(r, &req); err != nil {
				httpx.Error(w, r, err)
				return
			}
			in = workshop.CreateVersionInput{
				SourceKind:     string(req.SourceKind),
				GitURL:         httpx.Deref(req.GitUrl, ""),
				GitRef:         httpx.Deref(req.GitRef, ""),
				Runtime:        string(req.Runtime),
				InstallCommand: httpx.Deref(req.InstallCommand, ""),
				BuildCommand:   httpx.Deref(req.BuildCommand, ""),
				StartCommand:   req.StartCommand,
				AcceptRisk:     httpx.Deref(req.AcceptRisk, false),
			}
			if req.StartArgs != nil {
				in.StartArgs = append([]string{}, (*req.StartArgs)...)
			}
		}
		ver, err := svc.CreateCustomConnectorVersion(r.Context(), httpx.Actor(r), id, in)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, connectorVersionToAPI(ver))
	}))

	mux.Handle("POST /api/v1/workshop/connectors/{connectorId}/versions/{version}/activate", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "connectorId")
		if !ok {
			return
		}
		verNum, err := strconv.Atoi(r.PathValue("version"))
		if err != nil || verNum <= 0 {
			httpx.Error(w, r, workshop.ErrNotFound)
			return
		}
		var req apispec.ActivateConnectorVersionRequest
		if r.Body != nil && r.ContentLength != 0 {
			if err := httpx.Decode(r, &req); err != nil {
				httpx.Error(w, r, err)
				return
			}
		}
		ver, err := svc.ActivateConnectorVersion(r.Context(), httpx.Actor(r), id, verNum, httpx.Deref(req.AcceptRisk, false))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, connectorVersionToAPI(ver))
	}))
}
