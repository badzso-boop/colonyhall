// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

/**
 * The split view: pure state and rules, no React.
 *
 * Conversations side by side in columns; each column is one conversation
 * with its own open threads beside it. The layout lives in the URL
 * (/split?cols=…), so a link opens the same columns for anyone who is in
 * those conversations; layouts can also be saved by name (per viewer).
 *
 *  1. At most MAX_COLUMNS columns, at least one; a column may be empty
 *     (a conversation is still to be picked).
 *  2. A conversation is in at most one column (one composer per conversation).
 *  3. A column keeps at most MAX_COLUMN_THREADS threads; opening one more
 *     closes its oldest. Opening an open thread changes nothing.
 *  4. Changing a column's conversation closes its threads.
 *
 * URL form: cols=<conversation>.<thread>.<thread>~<conversation>~ … where
 * an empty segment is an empty column.
 */

export type SplitColumn = { channel: string | null; threads: string[] };
export type SplitState = { cols: SplitColumn[] };

export const MAX_COLUMNS = 3;
export const MAX_COLUMN_THREADS = 2;
export const MAX_PRESETS = 20;
export const MAX_PRESET_NAME = 40;

const emptyColumn = (): SplitColumn => ({ channel: null, threads: [] });

/** The layout a fresh split view starts with: two empty columns. */
export const emptySplit = (): SplitState => ({ cols: [emptyColumn(), emptyColumn()] });

export type SplitAction =
  | { type: "setChannel"; col: number; channelId: string }
  | { type: "addColumn"; channelId?: string }
  | { type: "closeColumn"; col: number }
  | { type: "moveColumn"; col: number; dir: -1 | 1 }
  | { type: "openThread"; col: number; rootId: string }
  | { type: "closeThread"; col: number; rootId: string };

/** The column showing the conversation, or -1. */
export function columnOf(s: SplitState, channelId: string): number {
  return s.cols.findIndex((c) => c.channel === channelId);
}

/**
 * Where a conversation picked from outside (the sidebar) goes: the column
 * already showing it, else the first empty column, else the focused one.
 */
export function placeChannel(s: SplitState, focus: number, channelId: string): { state: SplitState; col: number } {
  const shown = columnOf(s, channelId);
  if (shown >= 0) return { state: s, col: shown };
  const empty = s.cols.findIndex((c) => c.channel === null);
  const col = empty >= 0 ? empty : Math.min(Math.max(focus, 0), s.cols.length - 1);
  return { state: reduceSplit(s, { type: "setChannel", col, channelId }), col };
}

export function reduceSplit(s: SplitState, a: SplitAction): SplitState {
  const at = (i: number) => (Number.isInteger(i) && i >= 0 && i < s.cols.length ? s.cols[i] : undefined);
  const withCol = (i: number, c: SplitColumn): SplitState => ({ cols: s.cols.map((x, j) => (j === i ? c : x)) });
  switch (a.type) {
    case "setChannel": {
      const c = at(a.col);
      if (!c || c.channel === a.channelId || columnOf(s, a.channelId) >= 0) return s;
      return withCol(a.col, { channel: a.channelId, threads: [] });
    }
    case "addColumn": {
      if (s.cols.length >= MAX_COLUMNS || (a.channelId && columnOf(s, a.channelId) >= 0)) return s;
      return { cols: [...s.cols, { channel: a.channelId ?? null, threads: [] }] };
    }
    case "closeColumn": {
      if (!at(a.col)) return s;
      const cols = s.cols.filter((_, i) => i !== a.col);
      return { cols: cols.length ? cols : [emptyColumn()] };
    }
    case "moveColumn": {
      const c = at(a.col);
      const other = at(a.col + a.dir);
      if (!c || !other) return s;
      const cols = [...s.cols];
      cols[a.col] = other;
      cols[a.col + a.dir] = c;
      return { cols };
    }
    case "openThread": {
      const c = at(a.col);
      if (!c?.channel || c.threads.includes(a.rootId)) return s;
      return withCol(a.col, { ...c, threads: [...c.threads, a.rootId].slice(-MAX_COLUMN_THREADS) });
    }
    case "closeThread": {
      const c = at(a.col);
      if (!c || !c.threads.includes(a.rootId)) return s;
      return withCol(a.col, { ...c, threads: c.threads.filter((t) => t !== a.rootId) });
    }
  }
}

/* ---------- URL: ?cols=<conversation>.<thread>.<thread>~<conversation> ---------- */

const idPattern = /^[A-Za-z0-9-]{1,64}$/;

export function splitToParam(s: SplitState): string {
  return s.cols.map((c) => (c.channel ? [c.channel, ...c.threads].join(".") : "")).join("~");
}

/** Reads the cols parameter; anything malformed is dropped, the rules are enforced. */
export function splitFromParam(raw: string | null): SplitState {
  if (raw === null) return emptySplit();
  const cols: SplitColumn[] = [];
  const seen = new Set<string>();
  for (const segment of raw.split("~").slice(0, MAX_COLUMNS)) {
    const [channel, ...threads] = segment.split(".");
    if (!channel || !idPattern.test(channel) || seen.has(channel)) {
      cols.push(emptyColumn());
      continue;
    }
    seen.add(channel);
    const valid = [...new Set(threads.filter((t) => idPattern.test(t)))];
    cols.push({ channel, threads: valid.slice(-MAX_COLUMN_THREADS) });
  }
  return { cols: cols.length ? cols : [emptyColumn()] };
}

/** Whether the parameter describes at least one conversation (worth remembering or saving). */
export function hasConversation(s: SplitState): boolean {
  return s.cols.some((c) => c.channel !== null);
}

/* ---------- saved layouts (per viewer, localStorage) ---------- */

export type SplitPreset = { name: string; cols: string };

/** Reads stored layouts; anything unreadable is dropped. */
export function parsePresets(v: unknown): SplitPreset[] {
  if (!Array.isArray(v)) return [];
  const out: SplitPreset[] = [];
  for (const p of v as unknown[]) {
    if (typeof p !== "object" || p === null) continue;
    const { name, cols } = p as { name?: unknown; cols?: unknown };
    if (typeof name !== "string" || typeof cols !== "string" || !name.trim()) continue;
    if (out.some((x) => x.name === name)) continue;
    out.push({ name: name.slice(0, MAX_PRESET_NAME), cols: splitToParam(splitFromParam(cols)) });
  }
  return out.slice(0, MAX_PRESETS);
}

/** Saves a layout by name: the same name is overwritten in place, a new one goes last (oldest dropped). */
export function withPreset(list: SplitPreset[], name: string, cols: string): SplitPreset[] {
  const n = name.trim().slice(0, MAX_PRESET_NAME);
  if (!n) return list;
  const i = list.findIndex((p) => p.name === n);
  if (i >= 0) return list.map((p, j) => (j === i ? { name: n, cols } : p));
  return [...list, { name: n, cols }].slice(-MAX_PRESETS);
}

export function withoutPreset(list: SplitPreset[], name: string): SplitPreset[] {
  return list.filter((p) => p.name !== name);
}
