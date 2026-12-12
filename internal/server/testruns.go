// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"
	"errors"
	"io"

	"colonyhall/internal/gateway"
	"colonyhall/internal/modules/files"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/ids"
)

// testRunProjects gives a requested test run its project's command.
type testRunProjects struct{ svc *projects.Service }

func (p testRunProjects) TestSetup(ctx context.Context, workspaceID, projectID ids.ID, level testruns.Level) (testruns.TestSetup, error) {
	cmd, hostIDs, err := p.svc.TestSetup(ctx, workspaceID, projectID, string(level))
	return testruns.TestSetup{Command: cmd.Command, Format: cmd.Format, Hosts: hostIDs}, err
}

// testRunWaker pushes a requested run to its machine's guard, off the
// request's path (a slow socket must not hold the reply).
type testRunWaker struct{ gw *gateway.HostGateway }

func (w testRunWaker) WakeTestRun(hostID, runID ids.ID) {
	go w.gw.PushHostTestRun(hostID, runID.String())
}

// testRunArtifacts keeps test-run attachments in the file store as
// artifacts (Q-59 option A).
type testRunArtifacts struct{ files *files.Service }

func (a testRunArtifacts) SaveArtifact(ctx context.Context, workspaceID, uploadedBy ids.ID, name string, r io.Reader,
	link func(ctx context.Context, fileID ids.ID) error) (testruns.StoredArtifact, error) {
	f, err := a.files.SaveArtifact(ctx, files.ArtifactInput{WorkspaceID: workspaceID, UploadedBy: uploadedBy, Name: name,
		Extra: func(ctx context.Context, f files.File) error { return link(ctx, f.ID) }}, r)
	return storedArtifact(f), err
}

func (a testRunArtifacts) OpenArtifact(ctx context.Context, workspaceID, fileID ids.ID) (testruns.StoredArtifact, io.ReadCloser, error) {
	f, rc, err := a.files.OpenArtifact(ctx, workspaceID, fileID)
	if errors.Is(err, files.ErrNotFound) || errors.Is(err, files.ErrGone) || errors.Is(err, files.ErrNotArtifact) {
		return testruns.StoredArtifact{}, nil, testruns.ErrNotFound
	}
	return storedArtifact(f), rc, err
}

func storedArtifact(f files.File) testruns.StoredArtifact {
	return testruns.StoredArtifact{FileID: f.ID, Name: f.Name, ContentType: f.Mime, Size: f.Size, CreatedAt: f.CreatedAt}
}
