// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { QueryClient } from "@tanstack/react-query";
import { onResync, onUntypedEvent } from "@/shared/api";
import { focusKeys } from "./api";

const focusInvalidatingEvents = [
  "plan.created",
  "plan.revision_submitted",
  "plan.ready_proposed",
  "plan.ready",
  "plan.state_changed",
  "plan.delete_requested",
  "plan.delete_decided",
  "plan.project_set",
  "work.go",
  "work.testers_set",
  "work.breakdown_proposed",
  "work.breakdown_decided",
  "work.created",
  "work.updated",
  "work.assigned",
  "work.state_changed",
  "work.submitted",
  "work.budget",
  "work.budget_override",
  "work.budget_settings",
  "work.budget_signal",
  "work.branch_sync",
  "work.supervisor",
  "work.ab_baseline_created",
  "deploy.requested",
  "deploy.approved",
  "deploy.rejected",
  "deploy.stopped",
] as const;

export function registerFocusEvents(qc: QueryClient): () => void {
  const refetch = () => {
    void qc.invalidateQueries({ queryKey: focusKeys.attention });
    void qc.invalidateQueries({ queryKey: focusKeys.metricsRoot });
    void qc.invalidateQueries({ queryKey: ["work", "budget"] });
  };
  const offs = [
    ...focusInvalidatingEvents.map((ev) => onUntypedEvent(ev, refetch)),
    onResync(refetch),
  ];
  return () => offs.forEach((off) => off());
}
