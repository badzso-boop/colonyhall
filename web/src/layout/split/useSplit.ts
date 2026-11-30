// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useCallback, useMemo } from "react";
import { useSearchParams } from "react-router";
import { create } from "zustand";
import { placeChannel, reduceSplit, splitFromParam, splitToParam, type SplitAction, type SplitState } from "@/shared/panes";

export const SPLIT_PATH = "/split";
/** The last split layout, per viewer: the sidebar entry reopens it. */
export const LAST_KEY = "colony.split.last";
export const PRESETS_KEY = "colony.split.presets";
/** How each conversation's column looks (thread mode, thread width, colour), per viewer: see look.ts. */
export const LOOKS_KEY = "colony.split.looks";

/** The focused column: its shortcuts are live, the sidebar fills it. Not shared, so not in the URL. */
export const useSplitFocus = create<{ col: number }>(() => ({ col: 0 }));
export const focusColumn = (col: number) => useSplitFocus.setState({ col });

export function splitHref(cols: string): string {
  return `${SPLIT_PATH}?${new URLSearchParams({ cols }).toString()}`;
}

/**
 * The split layout, kept in the URL (?cols=, see shared/panes/split.ts).
 * A change adds a history entry, so Back undoes it; other query parameters
 * (an open work pane) are left alone.
 */
export function useSplit(): { state: SplitState; raw: string | null; dispatch: (a: SplitAction) => void; openChannel: (channelId: string) => void } {
  const [params, setParams] = useSearchParams();
  const raw = params.get("cols");
  const state = useMemo(() => splitFromParam(raw), [raw]);
  const write = useCallback(
    (next: SplitState) =>
      setParams((prev) => {
        const out = new URLSearchParams(prev);
        out.set("cols", splitToParam(next));
        return out;
      }),
    [setParams],
  );
  const dispatch = useCallback(
    (a: SplitAction) => {
      const next = reduceSplit(state, a);
      if (next !== state) write(next);
      if (a.type === "addColumn" && next !== state) focusColumn(next.cols.length - 1);
      if (a.type === "moveColumn" && next !== state) focusColumn(a.col + a.dir);
      if (a.type === "closeColumn") {
        const f = useSplitFocus.getState().col;
        focusColumn(Math.max(0, Math.min(a.col < f ? f - 1 : f, next.cols.length - 1)));
      }
    },
    [state, write],
  );
  const openChannel = useCallback(
    (channelId: string) => {
      const { state: next, col } = placeChannel(state, useSplitFocus.getState().col, channelId);
      if (next !== state) write(next);
      focusColumn(col);
    },
    [state, write],
  );
  return { state, raw, dispatch, openChannel };
}
