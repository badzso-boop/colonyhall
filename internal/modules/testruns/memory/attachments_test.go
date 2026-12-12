// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package memory

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/ids"
)

// fakeArtifacts is an in-memory file store for attachments.
type fakeArtifacts struct {
	mu    sync.Mutex
	files map[ids.ID]fakeArtifact
}

type fakeArtifact struct {
	ws, by  ids.ID
	name    string
	content []byte
}

func (f *fakeArtifacts) SaveArtifact(ctx context.Context, ws, by ids.ID, name string, r io.Reader,
	link func(ctx context.Context, fileID ids.ID) error) (testruns.StoredArtifact, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return testruns.StoredArtifact{}, err
	}
	id := ids.V7{}.New()
	if err := link(ctx, id); err != nil {
		return testruns.StoredArtifact{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.files == nil {
		f.files = map[ids.ID]fakeArtifact{}
	}
	f.files[id] = fakeArtifact{ws: ws, by: by, name: name, content: b}
	return testruns.StoredArtifact{FileID: id, Name: name, ContentType: "image/png", Size: int64(len(b))}, nil
}

func (f *fakeArtifacts) OpenArtifact(_ context.Context, ws, id ids.ID) (testruns.StoredArtifact, io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.files[id]
	if !ok || a.ws != ws {
		return testruns.StoredArtifact{}, nil, testruns.ErrNotFound
	}
	return testruns.StoredArtifact{FileID: id, Name: a.name}, io.NopCloser(bytes.NewReader(a.content)), nil
}

func TestAttachments(t *testing.T) {
	h := newHarness(t)
	store := &fakeArtifacts{}
	h.svc.Artifacts = store
	ctx := context.Background()
	run, err := h.svc.Start(ctx, h.agent, testruns.RunInput{Level: testruns.LevelE2E})
	if err != nil {
		t.Fatal(err)
	}
	other, err := h.svc.Start(ctx, h.other, testruns.RunInput{Level: testruns.LevelE2E})
	if err != nil {
		t.Fatal(err)
	}

	// Only the runner (or an admin) uploads.
	if _, err := h.svc.AddAttachment(ctx, h.other, run.ID, "shot.png", strings.NewReader("x")); !errors.Is(err, testruns.ErrForbidden) {
		t.Fatalf("another agent uploading: %v", err)
	}
	shot, err := h.svc.AddAttachment(ctx, h.agent, run.ID, "shot.png", strings.NewReader("png bytes"))
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := h.svc.AddAttachment(ctx, h.other, other.ID, "theirs.png", strings.NewReader("other bytes"))
	if err != nil {
		t.Fatal(err)
	}

	// A case points only at its run's files: not another run's, not any file.
	for _, id := range []ids.ID{foreign.FileID, ids.V7{}.New()} {
		_, err := h.svc.ReportCases(ctx, h.agent, run.ID, []testruns.CaseInput{{Name: "TestUI", Status: testruns.CaseFailed,
			Attachments: []testruns.Attachment{{Name: "screenshot", ContentType: "image/png", FileID: id}}}})
		if !errors.Is(err, testruns.ErrUnknownAttachment) {
			t.Fatalf("case pointing at %s: %v", id, err)
		}
	}
	got, err := h.svc.ReportCases(ctx, h.agent, run.ID, []testruns.CaseInput{{Name: "TestUI", Status: testruns.CaseFailed,
		Attachments: []testruns.Attachment{{Name: " screenshot ", ContentType: "image/png", FileID: shot.FileID}}}})
	if err != nil || len(got[0].Attachments) != 1 || got[0].Attachments[0].Name != "screenshot" {
		t.Fatalf("case with its run's file = %+v, %v", got, err)
	}

	// Any member reads it through its run; never through another run.
	_, rc, err := h.svc.OpenAttachment(ctx, h.human, run.ID, shot.FileID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	if string(b) != "png bytes" {
		t.Fatalf("content = %q", b)
	}
	if _, _, err := h.svc.OpenAttachment(ctx, h.human, run.ID, foreign.FileID); !errors.Is(err, testruns.ErrNotFound) {
		t.Fatalf("another run's file through this run: %v", err)
	}

	// After the end nothing more is uploaded.
	if _, err := h.svc.Finish(ctx, h.agent, run.ID, testruns.FinishInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AddAttachment(ctx, h.agent, run.ID, "late.png", strings.NewReader("x")); !errors.Is(err, testruns.ErrFinished) {
		t.Fatalf("upload after finish: %v", err)
	}
	if store.files[shot.FileID].by != h.agent.ID {
		t.Fatalf("uploader = %v, want the runner", store.files[shot.FileID].by)
	}
}

func TestAttachmentsWithoutStore(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	run, err := h.svc.Start(ctx, h.agent, testruns.RunInput{Level: testruns.LevelUnit})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AddAttachment(ctx, h.agent, run.ID, "a.png", strings.NewReader("x")); !errors.Is(err, testruns.ErrNoAttachmentStore) {
		t.Fatalf("no store: %v", err)
	}
}
