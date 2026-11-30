// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { forwardTargets } from "./forward";
import { activeConversations, archivedByGroup, archivedFilterOf, buildSidebar, isMemberArchived, memberArchivedList, type Actor, type Channel } from "./model";

const actor = (id: string, kind: "human" | "agent", handle: string): Actor =>
  ({ id, kind, handle, display_name: handle, role: "member", state: "active", created_at: "" }) as Actor;
const me = actor("me", "human", "norbi");
const anna = actor("anna", "human", "anna");
const bot = actor("bot", "agent", "bot");
const bot2 = actor("bot2", "agent", "bot2");
const actors = new Map([me, anna, bot, bot2].map((a) => [a.id, a]));

const ch = (id: string, kind: Channel["kind"], members: string[], archivedAt?: string): Channel =>
  ({ id, kind, name: id, is_member: members.includes("me"), unread: 0, mentions: 0, member_ids: members, ...(archivedAt ? { member_archived_at: archivedAt } : {}) }) as Channel;

const general = ch("general", "public", ["me", "anna"]);
const ops = ch("ops", "private", ["me"], "2026-11-02T10:00:00Z");
const withAnna = ch("dm-anna", "dm", ["me", "anna"], "2026-11-03T10:00:00Z");
const withBot = ch("dm-bot", "dm", ["me", "bot"], "2026-11-01T10:00:00Z");
const botToBot = ch("dm-bots", "dm", ["bot", "bot2"], "2026-11-04T10:00:00Z");
const all = [general, ops, withAnna, withBot, botToBot];

test("the active list leaves out what the viewer archived for themselves, nothing else", () => {
  expect(activeConversations(all).map((c) => c.id)).toEqual(["general"]);
  expect(isMemberArchived(ops)).toBe(true);
  // The admin's global archive is not the viewer's own.
  expect(isMemberArchived({ ...general, archived_at: "2026-11-01T00:00:00Z" })).toBe(false);
});

test("the sidebar shows only active conversations", () => {
  const rows = buildSidebar(all, [], actors, "me").flatMap((g) => g.rows.map((r) => r.channel.id));
  expect(rows).toEqual(["general"]);
});

test("the Archived view filters by kind, the latest archived first", () => {
  expect(memberArchivedList(all, "all").map((c) => c.id)).toEqual(["dm-bots", "dm-anna", "ops", "dm-bot"]);
  expect(memberArchivedList(all, "channels").map((c) => c.id)).toEqual(["ops"]);
  expect(memberArchivedList(all, "dms").map((c) => c.id)).toEqual(["dm-bots", "dm-anna", "dm-bot"]);
});

test("each sidebar group counts its archived conversations and links to its part of the view", () => {
  expect(archivedByGroup(all, actors, "me")).toEqual({ channels: 1, dms: 1, agentDms: 1, agentAgent: 1 });
  expect(archivedByGroup([general], actors, "me")).toEqual({});
  expect(archivedFilterOf("channels")).toBe("channels");
  expect(archivedFilterOf("dms")).toBe("dms");
  expect(archivedFilterOf("agentDms")).toBe("dms");
});

test("nothing can be forwarded into a conversation the viewer archived", () => {
  expect(forwardTargets(all).map((c) => c.id)).toEqual(["general"]);
});
