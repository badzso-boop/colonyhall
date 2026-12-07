// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useEffect, useRef } from "react";
import { create } from "zustand";
import { onEvent, onResync, onTyping, sendTyping, type TypingFrame } from "@/shared/api";

/** How long a typing signal shows without a repeat (the sender repeats every SEND_EVERY). */
export const TYPING_TTL = 6_000;
/** How often the composer repeats the typing signal while the user types. */
export const SEND_EVERY = 3_000;

/** A channel, or a thread within it. */
export const typingPlace = (channelId: string, threadRootId?: string) => `${channelId}/${threadRootId ?? ""}`;

/** Place → person → when the signal expires (ms). */
export type TypingMap = Record<string, Record<string, number>>;

/** Pure: a typing frame arrived at `now`. */
export function applyTyping(map: TypingMap, f: TypingFrame, now: number): TypingMap {
  const place = typingPlace(f.channel_id, f.thread_root_id);
  return { ...map, [place]: { ...map[place], [f.actor_id]: now + TYPING_TTL } };
}

/** Pure: the person's message arrived, so they stopped typing there. */
export function clearTyping(map: TypingMap, place: string, actorId: string): TypingMap {
  if (!map[place]?.[actorId]) return map;
  const rest = { ...map[place] };
  delete rest[actorId];
  const out = { ...map };
  if (Object.keys(rest).length) out[place] = rest;
  else delete out[place];
  return out;
}

/** Pure: who is typing in a place (its entry of the map) at `now`, in the order they started. */
export function typistsAt(place: Record<string, number> | undefined, now: number): string[] {
  return Object.entries(place ?? {})
    .filter(([, until]) => until > now)
    .map(([id]) => id);
}

/** Live "who types where", from the ephemeral user.typing frames. */
export const useTyping = create<{ typing: TypingMap }>(() => ({ typing: {} }));

/** Keeps the typing map: frames add, a sent message or a resync removes. */
export function registerTypingEvents(): () => void {
  const offs = [
    onTyping((f) => useTyping.setState((s) => ({ typing: applyTyping(s.typing, f, Date.now()) }))),
    onEvent("message.created", (e) =>
      useTyping.setState((s) => ({ typing: clearTyping(s.typing, typingPlace(e.data.channel_id, e.data.thread_root_id), e.data.author_id) })),
    ),
    onResync(() => useTyping.setState({ typing: {} })),
  ];
  return () => offs.forEach((off) => off());
}

/**
 * The composer's side: returns a function to call on each keystroke; it
 * sends the typing signal at most every SEND_EVERY per place.
 */
export function useTypingNotifier(channelId: string, threadRootId: string | undefined, enabled: boolean): () => void {
  const last = useRef(0);
  useEffect(() => {
    last.current = 0;
  }, [channelId, threadRootId]);
  return () => {
    if (!enabled) return;
    const now = Date.now();
    if (now - last.current < SEND_EVERY) return;
    last.current = now;
    sendTyping(channelId, threadRootId);
  };
}
