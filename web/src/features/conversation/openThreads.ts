// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// The thread last open in each conversation, per viewer (docs/08, 5.: a
// convenience kept in localStorage). Coming back to a conversation reopens
// it; closing the thread there forgets it.

/** Conversation id → thread root id, oldest entry first. */
export type OpenThreads = Record<string, string>;

/** Conversations remembered at most; the least recently set ones go first. */
export const MAX_REMEMBERED = 100;

const storagePrefix = "colony.openThreads.";

/** Reads the stored map; anything unreadable counts as empty. */
export function parseOpenThreads(raw: string | null): OpenThreads {
  if (!raw) return {};
  try {
    const v: unknown = JSON.parse(raw);
    if (typeof v !== "object" || v === null || Array.isArray(v)) return {};
    const out: OpenThreads = {};
    for (const [k, id] of Object.entries(v)) if (typeof id === "string" && id) out[k] = id;
    return out;
  } catch {
    return {};
  }
}

/** Sets (or with null, clears) the conversation's thread; the newest entry goes last. */
export function withThread(m: OpenThreads, channelId: string, rootId: string | null): OpenThreads {
  const next = { ...m };
  delete next[channelId];
  if (rootId) next[channelId] = rootId;
  const keys = Object.keys(next);
  for (const k of keys.slice(0, Math.max(0, keys.length - MAX_REMEMBERED))) delete next[k];
  return next;
}

/** Forgets a thread wherever it is remembered (it is gone or not readable). */
export function withoutRoot(m: OpenThreads, rootId: string): OpenThreads {
  return Object.fromEntries(Object.entries(m).filter(([, id]) => id !== rootId));
}

function load(viewerId: string): OpenThreads {
  try {
    return parseOpenThreads(localStorage.getItem(storagePrefix + viewerId));
  } catch {
    return {};
  }
}

function save(viewerId: string, m: OpenThreads): void {
  try {
    if (Object.keys(m).length) localStorage.setItem(storagePrefix + viewerId, JSON.stringify(m));
    else localStorage.removeItem(storagePrefix + viewerId);
  } catch {
    // storage blocked: nothing is remembered
  }
}

/** The thread the viewer last had open in the conversation, if any. */
export function rememberedThread(viewerId: string, channelId: string): string | null {
  return load(viewerId)[channelId] ?? null;
}

/** Remembers (or with null, forgets) the conversation's open thread. */
export function rememberThread(viewerId: string, channelId: string, rootId: string | null): void {
  const m = load(viewerId);
  if (rootId === null && !(channelId in m)) return;
  save(viewerId, withThread(m, channelId, rootId));
}

/** Forgets a thread that no longer opens. */
export function forgetThread(viewerId: string, rootId: string): void {
  const m = load(viewerId);
  if (Object.values(m).includes(rootId)) save(viewerId, withoutRoot(m, rootId));
}
