// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { isHue, type Hue } from "@/shared/lib";

/**
 * How a split view column looks to this viewer: pure rules, no React.
 * Kept per conversation in localStorage (not in the shared URL), so the
 * look follows the conversation when its column moves.
 *
 *  - mode: "side" shows the conversation and its threads side by side,
 *    "full" one of them at a time over the whole column (like a phone).
 *    Unset, three columns open threads full, fewer side by side.
 *  - share: the part of the column the threads take side by side.
 *  - hue: the column's colour (its top edge and frame).
 */
export type ThreadMode = "side" | "full";
export type ColumnLook = { mode?: ThreadMode; share?: number; hue?: Hue };
export type SplitLooks = Record<string, ColumnLook>;

export const MIN_THREAD_SHARE = 0.2;
export const MAX_THREAD_SHARE = 0.8;
export const DEFAULT_THREAD_SHARE = 0.4;
/** Remembered looks; the oldest is dropped beyond this. */
export const MAX_LOOKS = 50;
/** From this many columns threads open over the whole column by default. */
export const FULL_FROM_COLUMNS = 3;

export function threadMode(look: ColumnLook | undefined, columns: number): ThreadMode {
  return look?.mode ?? (columns >= FULL_FROM_COLUMNS ? "full" : "side");
}

export function clampShare(n: number): number {
  if (!Number.isFinite(n)) return DEFAULT_THREAD_SHARE;
  return Math.min(MAX_THREAD_SHARE, Math.max(MIN_THREAD_SHARE, n));
}

export function threadShare(look: ColumnLook | undefined): number {
  return look?.share === undefined ? DEFAULT_THREAD_SHARE : clampShare(look.share);
}

/** Reads stored looks; anything unreadable is dropped. */
export function parseLooks(v: unknown): SplitLooks {
  if (typeof v !== "object" || v === null || Array.isArray(v)) return {};
  const out: SplitLooks = {};
  for (const [id, raw] of Object.entries(v as Record<string, unknown>).slice(-MAX_LOOKS)) {
    if (typeof raw !== "object" || raw === null) continue;
    const { mode, share, hue } = raw as { mode?: unknown; share?: unknown; hue?: unknown };
    const look: ColumnLook = {};
    if (mode === "side" || mode === "full") look.mode = mode;
    if (typeof share === "number" && Number.isFinite(share)) look.share = clampShare(share);
    if (isHue(hue)) look.hue = hue;
    if (Object.keys(look).length) out[id] = look;
  }
  return out;
}

/** A change to a look: null puts the field back to its default. */
export type LookPatch = { [K in keyof ColumnLook]?: ColumnLook[K] | null };

/** Changes one conversation's look; it becomes the newest (kept longest). */
export function withLook(looks: SplitLooks, channelId: string, patch: LookPatch): SplitLooks {
  const merged: Record<string, unknown> = { ...looks[channelId] };
  for (const [k, v] of Object.entries(patch)) {
    if (v === null) delete merged[k];
    else if (v !== undefined) merged[k] = v;
  }
  const next = parseLooks({ [channelId]: merged })[channelId];
  const rest = Object.entries(looks).filter(([id]) => id !== channelId);
  return Object.fromEntries((next ? [...rest, [channelId, next] as const] : rest).slice(-MAX_LOOKS));
}
