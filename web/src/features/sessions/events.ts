// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { QueryClient } from "@tanstack/react-query";
import { onResync, onUntypedEvent } from "@/shared/api";
import { sessionKeys } from "./api";

const SESSION_EVENTS = [
  "session.named",
  "session.state_changed",
  "session.log_added",
  "session.stale",
  "session.handover",
];

/** Keeps the sessions list, detail views and thread badges fresh from live WebSocket events. */
export function registerSessionEvents(qc: QueryClient): () => void {
  const refresh = () => void qc.invalidateQueries({ queryKey: sessionKeys.all });
  const offs = [
    ...SESSION_EVENTS.map((t) => onUntypedEvent(t, refresh)),
    onResync(refresh),
  ];
  return () => offs.forEach((off) => off());
}
