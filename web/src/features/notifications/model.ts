// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { Channel } from "@/features/conversation";
import { notifyLevel } from "@/features/conversation";

/** The fields of a new message (the message.created event) the decision reads. */
export type IncomingMessage = {
  channel_id: string;
  thread_root_id?: string;
  author_id: string;
  mentions: string[];
  silent?: boolean;
  also_in_channel?: boolean;
  created_at: string;
};

/** What the viewer has in front of them: the open conversation and thread, and whether the tab is seen. */
export type Viewing = { channelId: string | null; threadId: string | null; visible: boolean };

/** Older messages are a replay after a reconnect, not news: no notification. */
export const MAX_AGE_MS = 2 * 60_000;

/**
 * Whether a new message pops an in-app notification: the viewer's
 * notification level of the conversation decides ("all": every message,
 * "mentions": only a mention of the viewer, "none" or muted: nothing), the
 * way the sidebar badge counts (round 55). A thread reply in a channel counts
 * as a message only if it is also in the channel; otherwise only a mention
 * notifies (the Activity feed has the rest). Never for the viewer's own or a
 * silent message, a conversation the viewer only observes, or the place the
 * viewer is looking at.
 */
export function shouldNotify(m: IncomingMessage, ch: Channel | undefined, meId: string, viewing: Viewing, now: Date): boolean {
  if (!meId || !ch || !ch.is_member || m.author_id === meId || m.silent) return false;
  if (now.getTime() - new Date(m.created_at).getTime() > MAX_AGE_MS) return false;
  const inMainFlow = !m.thread_root_id || ch.kind === "dm" || m.also_in_channel === true;
  if (viewing.visible && viewing.channelId === ch.id && (inMainFlow || viewing.threadId === m.thread_root_id)) return false;
  const mentioned = m.mentions.includes(meId);
  switch (notifyLevel(ch, now)) {
    case "none":
      return false;
    case "mentions":
      return mentioned;
    case "all":
      return inMainFlow || mentioned;
  }
}

/** The notification's text: the message as plain text, on one line, cut at max characters. */
export function excerpt(plain: string, max = 140): string {
  const s = plain.replace(/\s+/g, " ").trim();
  return s.length > max ? `${s.slice(0, max - 1).trimEnd()}…` : s;
}
