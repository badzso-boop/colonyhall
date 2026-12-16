// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { QueryClient } from "@tanstack/react-query";
import { planKeys } from "@/features/plans";
import { onResync, onUntypedEvent } from "@/shared/api";
import { workKeys } from "./api";

const workEvents = [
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
] as const;

export function registerWorkEvents(qc: QueryClient): () => void {
  const refetch = () => {
    void qc.invalidateQueries({ queryKey: workKeys.all });
    void qc.invalidateQueries({ queryKey: planKeys.all });
  };
  const offs = [
    ...workEvents.map((ev) => onUntypedEvent(ev, refetch)),
    onResync(refetch),
  ];
  return () => offs.forEach((off) => off());
}
