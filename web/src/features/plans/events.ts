// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { QueryClient } from "@tanstack/react-query";
import { onResync, onUntypedEvent } from "@/shared/api";
import { planKeys } from "./api";

const planEvents = [
  "plan.created",
  "plan.revision_submitted",
  "plan.ready_proposed",
  "plan.ready",
  "plan.state_changed",
  "plan.delete_requested",
  "plan.delete_decided",
  "plan.project_set",
] as const;

export function registerPlanEvents(qc: QueryClient): () => void {
  const refetch = () => void qc.invalidateQueries({ queryKey: planKeys.all });
  const offs = [
    ...planEvents.map((ev) => onUntypedEvent(ev, refetch)),
    onResync(refetch),
  ];
  return () => offs.forEach((off) => off());
}
