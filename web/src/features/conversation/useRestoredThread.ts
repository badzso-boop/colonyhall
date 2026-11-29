// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useEffect, useRef } from "react";
import { useWidth } from "@/shared/hooks";
import { usePanes } from "@/shared/panes";
import { forgetThread, rememberedThread } from "./openThreads";

/**
 * Coming back to a conversation reopens the thread last open in it (the
 * ThreadPane remembers it, scrolled to its end); closing the thread here
 * forgets it. Not on a phone, where an open thread would cover the
 * conversation. Runs once per conversation: the page is keyed by channel.
 * Off where the conversation has threads of its own (a split view column).
 */
export function useRestoredThread(channelId: string, meId: string, enabled = true) {
  const [panes, dispatch] = usePanes();
  const width = useWidth();
  const shown = useRef<string | null>(null);
  useEffect(() => {
    if (!enabled || panes.thread || width === "narrow") return;
    const rootId = rememberedThread(meId, channelId);
    if (rootId) dispatch({ type: "openThread", rootId }, { replace: true });
    // Only on arrival: later changes are the viewer's own.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => {
    if (!enabled) return;
    if (shown.current && !panes.thread) forgetThread(meId, shown.current);
    shown.current = panes.thread;
  }, [enabled, panes.thread, meId]);
}
