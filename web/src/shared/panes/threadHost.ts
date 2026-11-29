// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { createContext, useContext, useMemo } from "react";
import { usePanes } from "./usePanes";

/**
 * Where a conversation opens its threads. By default the one thread pane of
 * the frame (?thread=); a split view column provides its own, so its threads
 * open beside it. `restore` says whether the conversation may reopen the
 * thread last left open in it (only the frame's pane does).
 */
export type ThreadHost = { open: (rootId: string) => void; close: (rootId: string) => void; restore: boolean };

export const ThreadHostContext = createContext<ThreadHost | null>(null);

export function useThreadHost(): ThreadHost {
  const host = useContext(ThreadHostContext);
  const [, dispatch] = usePanes();
  const frame = useMemo<ThreadHost>(
    () => ({ open: (rootId) => dispatch({ type: "openThread", rootId }), close: () => dispatch({ type: "closeThread" }), restore: true }),
    [dispatch],
  );
  return host ?? frame;
}
