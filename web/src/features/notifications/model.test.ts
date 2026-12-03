// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { Channel } from "@/features/conversation";
import { excerpt, shouldNotify, type IncomingMessage, type Viewing } from "./model";

const now = new Date("2026-12-02T10:00:00Z");
const ch = (over: Partial<Channel> = {}): Channel => ({ id: "c1", name: "dev", kind: "public", is_member: true, unread: 0, mentions: 0, ...over }) as Channel;
const msg = (over: Partial<IncomingMessage> = {}): IncomingMessage => ({ channel_id: "c1", author_id: "ag", mentions: [], created_at: now.toISOString(), ...over });
const away: Viewing = { channelId: "other", threadId: null, visible: true };

test("a DM notifies on every message by default, a channel only on a mention", () => {
  expect(shouldNotify(msg(), ch({ kind: "dm" }), "me", away, now)).toBe(true);
  expect(shouldNotify(msg(), ch(), "me", away, now)).toBe(false);
  expect(shouldNotify(msg({ mentions: ["me"] }), ch(), "me", away, now)).toBe(true);
});

test("the viewer's level decides: all, mentions, none and a mute", () => {
  expect(shouldNotify(msg(), ch({ notify_level: "all" }), "me", away, now)).toBe(true);
  expect(shouldNotify(msg(), ch({ kind: "dm", notify_level: "mentions" }), "me", away, now)).toBe(false);
  expect(shouldNotify(msg({ mentions: ["me"] }), ch({ notify_level: "none", muted: true }), "me", away, now)).toBe(false);
  expect(shouldNotify(msg(), ch({ kind: "dm", muted: true, muted_until: "2026-12-02T11:00:00Z" }), "me", away, now)).toBe(false);
  // An expired mute is no mute.
  expect(shouldNotify(msg(), ch({ kind: "dm", muted: true, muted_until: "2026-12-02T09:00:00Z" }), "me", away, now)).toBe(true);
});

test("never the viewer's own, a silent, an old or an observed conversation's message", () => {
  const dm = ch({ kind: "dm" });
  expect(shouldNotify(msg({ author_id: "me" }), dm, "me", away, now)).toBe(false);
  expect(shouldNotify(msg({ silent: true }), dm, "me", away, now)).toBe(false);
  expect(shouldNotify(msg({ created_at: "2026-12-02T09:50:00Z" }), dm, "me", away, now)).toBe(false);
  expect(shouldNotify(msg(), ch({ kind: "dm", is_member: false }), "me", away, now)).toBe(false);
  expect(shouldNotify(msg(), undefined, "me", away, now)).toBe(false);
  expect(shouldNotify(msg(), dm, "", away, now)).toBe(false);
});

test("not where the viewer is looking, unless the tab is hidden", () => {
  const c = ch({ notify_level: "all" });
  expect(shouldNotify(msg(), c, "me", { channelId: "c1", threadId: null, visible: true }, now)).toBe(false);
  expect(shouldNotify(msg(), c, "me", { channelId: "c1", threadId: null, visible: false }, now)).toBe(true);
  // A thread reply while the channel is open: only the open thread hides it.
  const reply = msg({ thread_root_id: "r1", mentions: ["me"] });
  expect(shouldNotify(reply, c, "me", { channelId: "c1", threadId: null, visible: true }, now)).toBe(true);
  expect(shouldNotify(reply, c, "me", { channelId: "c1", threadId: "r1", visible: true }, now)).toBe(false);
});

test("a channel thread reply at 'all' notifies when it is also in the channel or mentions the viewer", () => {
  const c = ch({ notify_level: "all" });
  expect(shouldNotify(msg({ thread_root_id: "r1" }), c, "me", away, now)).toBe(false);
  expect(shouldNotify(msg({ thread_root_id: "r1", also_in_channel: true }), c, "me", away, now)).toBe(true);
  expect(shouldNotify(msg({ thread_root_id: "r1", mentions: ["me"] }), c, "me", away, now)).toBe(true);
  // In a DM the replies are in the main flow.
  expect(shouldNotify(msg({ thread_root_id: "r1" }), ch({ kind: "dm" }), "me", away, now)).toBe(true);
});

test("the excerpt is one line, cut with an ellipsis", () => {
  expect(excerpt("  szia\n\nmi  újság ")).toBe("szia mi újság");
  expect(excerpt("abcdefghij", 5)).toBe("abcd…");
});
