// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/modules/files"
	"colonyhall/internal/platform/clock"
)

// A test run's attachment (Q-59 option A) is an artifact: no channel, read
// only through its run, counted in the storage, deleted at its expiry and
// its content swept afterwards.
func TestArtifactLifecycle(t *testing.T) {
	svc, storage, _, by := newFilesService(t)
	ctx := context.Background()
	linked := false
	f, err := svc.SaveArtifact(ctx, files.ArtifactInput{WorkspaceID: by.WorkspaceID, UploadedBy: by.ID, Name: "../shot.png",
		Extra: func(context.Context, files.File) error { linked = true; return nil }}, strings.NewReader("png bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if !linked || f.Kind != files.KindArtifact || f.Name != "shot.png" || f.ExpiresAt == nil {
		t.Fatalf("artifact = %+v, linked %v", f, linked)
	}
	if want := f.CreatedAt.Add(files.DefaultArtifactTTL); !f.ExpiresAt.Equal(want) {
		t.Fatalf("expires %v, want %v", f.ExpiresAt, want)
	}

	// Never through the channel file routes; through OpenArtifact only.
	if _, err := svc.Get(ctx, by, f.ID); !errors.Is(err, files.ErrNotFound) {
		t.Fatalf("Get on an artifact: %v", err)
	}
	if _, _, err := svc.OpenArtifact(ctx, by.WorkspaceID, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.OpenArtifact(ctx, f.UploadedBy, f.ID); !errors.Is(err, files.ErrNotFound) {
		t.Fatalf("another workspace: %v", err)
	}
	if used, err := svc.Store.LiveFilesBytes(ctx, by.WorkspaceID); err != nil || used != int64(len("png bytes")) {
		t.Fatalf("counted storage = %d, %v", used, err)
	}

	clk := svc.Clock.(*clock.Manual)
	clk.Advance(files.DefaultArtifactTTL - time.Minute)
	if n, err := svc.ExpireArtifacts(ctx); err != nil || n != 0 {
		t.Fatalf("expired early: %d, %v", n, err)
	}
	clk.Advance(time.Minute)
	if n, err := svc.ExpireArtifacts(ctx); err != nil || n != 1 {
		t.Fatalf("expired at its time: %d, %v", n, err)
	}
	if _, _, err := svc.OpenArtifact(ctx, by.WorkspaceID, f.ID); !errors.Is(err, files.ErrGone) {
		t.Fatalf("open after expiry: %v", err)
	}
	if n, err := svc.SweepContents(ctx); err != nil || n != 1 {
		t.Fatalf("sweep: %d, %v", n, err)
	}
	if rc, err := storage.Open(ctx, f.SHA256); err == nil {
		_ = rc.Close()
		t.Fatal("content still stored after the sweep")
	}

	// The caller's link error fails the upload (in Postgres the
	// transaction rolls the row back; the memory store keeps it).
	boom := errors.New("link failed")
	if _, err := svc.SaveArtifact(ctx, files.ArtifactInput{WorkspaceID: by.WorkspaceID, UploadedBy: by.ID, Name: "x.png",
		Extra: func(context.Context, files.File) error { return boom }}, strings.NewReader("other")); !errors.Is(err, boom) {
		t.Fatalf("failed link: %v", err)
	}
}
