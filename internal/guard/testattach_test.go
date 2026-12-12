// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"colonyhall/internal/apispec"
	"colonyhall/internal/testreport"
)

// fakeRunServer serves the user-token test-run routes and keeps what the
// guard uploaded and reported.
type fakeRunServer struct {
	mu       sync.Mutex
	runID    uuid.UUID
	uploads  map[string]string // name → content
	reported []apispec.TestCaseInput
}

func (f *fakeRunServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	base := "/api/v1/test-runs/" + f.runID.String()
	switch r.URL.Path {
	case "/api/v1/test-runs":
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(apispec.TestRun{Id: f.runID, Status: "running"})
	case base + "/attachments":
		file, hdr, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		b, _ := io.ReadAll(file)
		f.uploads[hdr.Filename] = string(b)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(apispec.TestRunAttachment{FileId: uuid.New(), Name: hdr.Filename, ContentType: "image/png", Size: int64(len(b))})
	case base + "/cases":
		var in apispec.ReportTestCasesRequest
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.reported = append(f.reported, in.Cases...)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"cases":[]}`))
	case base + "/finish":
		_ = json.NewEncoder(w).Encode(apispec.TestRun{Id: f.runID, Status: "failed"})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// A failed Playwright case's screenshot inside the project is uploaded and
// the case points at it; a path outside the project (or a link leading out
// of it) is never sent.
func TestRunTestsUploadsAttachments(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	shot := filepath.Join(dir, "test-results", "shot.png")
	if err := os.MkdirAll(filepath.Dir(shot), 0o750); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "id_rsa")
	for p, c := range map[string]string{shot: "png bytes", secret: "private key"} {
		if err := os.WriteFile(p, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "test-results", "link.png")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	att := func(name, path string) string {
		return fmt.Sprintf(`{"name": %q, "contentType": "image/png", "path": %q}`, name, path)
	}
	report := `{"suites": [{"title": "ui.spec.ts", "file": "ui.spec.ts", "specs": [{"title": "logs in", "file": "ui.spec.ts", "line": 3,
		"tests": [{"projectName": "chromium", "status": "unexpected", "results": [{"status": "failed", "duration": 10, "retry": 0,
		"errors": [{"message": "boom"}], "attachments": [` + strings.Join([]string{att("screenshot", shot), att("stolen", secret), att("linked", link)}, ",") + `]}]}]}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}

	srv := &fakeRunServer{runID: uuid.New(), uploads: map[string]string{}}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	var stderr bytes.Buffer
	res, err := RunTests(context.Background(), &Client{BaseURL: hs.URL, Token: "colh_agent"}, TestRunOptions{Level: "e2e",
		Format: testreport.FormatPlaywright, Command: "exit 1", Dir: dir, Report: "report.json", Stderr: &stderr})
	if err != nil {
		t.Fatalf("run = %+v, %v", res, err)
	}
	if len(srv.uploads) != 1 || srv.uploads["shot.png"] != "png bytes" {
		t.Fatalf("uploads = %v", srv.uploads)
	}
	if len(srv.reported) != 1 || srv.reported[0].Attachments == nil || len(*srv.reported[0].Attachments) != 1 ||
		(*srv.reported[0].Attachments)[0].Name != "screenshot" {
		t.Fatalf("reported = %+v", srv.reported)
	}
	if got := stderr.String(); strings.Count(got, "not sent") != 2 {
		t.Fatalf("warnings = %q", got)
	}
}
