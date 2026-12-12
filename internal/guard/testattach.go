// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"colonyhall/internal/apispec"
	"colonyhall/internal/testreport"
)

// Test-run attachments (docs/27 §10.5, Q-59 option A): a case's screenshot,
// video or trace is uploaded to its run before the case is reported, and
// the case points at the stored file. Only files inside the project's
// folder are sent: the report is the project's output, and a path in it
// must not make the guard upload any other file of the machine.

const (
	// maxCaseAttachments matches the server's limit per case.
	maxCaseAttachments = 10
	// maxAttachmentBytes skips larger files (a long video) rather than
	// failing on the server's upload limit.
	maxAttachmentBytes = 25 << 20
)

// UploadTestAttachment stores a file for a running run; host: the guard's
// host route for a run it claimed.
func (c *Client) UploadTestAttachment(ctx context.Context, runID string, host bool, name string, content io.Reader) (apispec.TestRunAttachment, error) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, err := mw.CreateFormFile("file", name)
		if err == nil {
			_, err = io.Copy(part, content)
		}
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(c.BaseURL, "/")+testRunPath(host, runID, "attachments"), pr)
	if err != nil {
		_ = pr.Close()
		return apispec.TestRunAttachment{}, err
	}
	token := c.Token
	if c.Tokens != nil {
		if token, err = c.Tokens.Token(ctx); err != nil {
			_ = pr.Close()
			return apispec.TestRunAttachment{}, err
		}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	hc := http.DefaultClient
	if c.HTTP != nil {
		hc = c.HTTP
	}
	res, err := hc.Do(req)
	if err != nil {
		return apispec.TestRunAttachment{}, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return apispec.TestRunAttachment{}, err
	}
	if res.StatusCode == http.StatusUnauthorized && c.Tokens != nil {
		c.Tokens.Invalidate()
	}
	if res.StatusCode >= 300 {
		var p struct{ Detail, Title string }
		_ = json.Unmarshal(raw, &p)
		if p.Detail == "" {
			p.Detail = p.Title
		}
		return apispec.TestRunAttachment{}, &APIError{Status: res.StatusCode, Detail: p.Detail}
	}
	var out apispec.TestRunAttachment
	return out, json.Unmarshal(raw, &out)
}

// errOutsideProject: an attachment path outside the project's folder.
var errOutsideProject = errors.New("outside the project folder")

// attachmentFile opens an attachment if it is a regular file inside dir
// (symbolic links resolved) and not too large.
func attachmentFile(dir, path string) (*os.File, error) {
	if dir == "" {
		return nil, errOutsideProject
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, errOutsideProject
	}
	f, err := os.Open(resolved) // #nosec G304 -- checked to be inside the project folder
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	switch {
	case err != nil:
	case !st.Mode().IsRegular():
		err = errors.New("not a regular file")
	case st.Size() > maxAttachmentBytes:
		err = fmt.Errorf("larger than %d MB", maxAttachmentBytes>>20)
	case st.Size() == 0:
		err = errors.New("empty")
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// uploadAttachments uploads a case's attachments and returns them for the
// report; an attachment that cannot be sent is skipped with a warning (the
// case itself is still reported).
func (r *caseReporter) uploadAttachments(ctx context.Context, c testreport.Case) []apispec.TestAttachment {
	var out []apispec.TestAttachment
	for _, a := range c.Attachments {
		if len(out) == maxCaseAttachments {
			break
		}
		name := filepath.Base(a.Path)
		f, err := attachmentFile(r.dir, a.Path)
		if err != nil {
			r.warnf("colony test: attachment %q of %q not sent: %v\n", name, c.Name, err)
			continue
		}
		stored, err := r.c.UploadTestAttachment(ctx, r.runID, r.host, name, f)
		_ = f.Close()
		if err != nil {
			r.warnf("colony test: attachment %q of %q not sent: %v\n", name, c.Name, err)
			continue
		}
		label := a.Name
		if label == "" {
			label = name
		}
		ct := a.ContentType
		if ct == "" {
			ct = stored.ContentType
		}
		out = append(out, apispec.TestAttachment{Name: label, ContentType: ct, FileId: stored.FileId})
	}
	return out
}

func (r *caseReporter) warnf(format string, args ...any) {
	if r.stderr != nil {
		_, _ = fmt.Fprintf(r.stderr, format, args...)
	}
}
