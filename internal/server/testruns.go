// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"

	"colonyhall/internal/gateway"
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
