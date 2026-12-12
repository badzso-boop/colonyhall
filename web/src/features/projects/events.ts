// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { QueryClient } from "@tanstack/react-query";
import { onResync, onUntypedEvent } from "@/shared/api";
import { projectKeys } from "./api";

const events = [
  "project.created",
  "project.updated",
  "project.archived",
  "project.rules_saved",
  "project.rules_proposed",
  "project.rules_proposal_decided",
  "project.environment_saved",
  "project.environment_deleted",
  "project.test_suite_saved",
  "project.test_suite_deleted",
  "project.locations_changed",
  "deploy.requested",
  "deploy.approved",
  "deploy.rejected",
  "deploy.started",
  "deploy.finished",
  "deploy.stopped",
];

/** A change made elsewhere refreshes the open project pages. */
export function registerProjectEvents(qc: QueryClient): () => void {
  const refetch = () =>
    void qc.invalidateQueries({ queryKey: projectKeys.all });
  const offs = [
    ...events.map((t) => onUntypedEvent(t, refetch)),
    onResync(refetch),
  ];
  return () => offs.forEach((off) => off());
}
