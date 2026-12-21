// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { ActivityItem, ActivityKind } from "./api";

export const activityKinds = ["mention", "thread_reply", "reaction", "approval", "question", "important", "reminder", "operator_access", "schedule_failed", "connector_login"] as const;

/**
 * The Activity page's filters (issue 127): "threads" (the former Threads page, the
 * threads with their replies) takes the place of the thread-reply filter; the
 * rest filter the feed by kind.
 */
export const activityViews = ["threads", ...activityKinds.filter((k) => k !== "thread_reply")] as const;
export type ActivityView = "threads" | Exclude<ActivityKind, "thread_reply">;

/**
 * Where an item leads (round 55, part H): the message (in its thread for a
 * reply), else the conversation; null when the person can no longer read it.
 */
export function activityTarget(it: ActivityItem): string | null {
  // Round 51b: the operator's access leads to where the owner sees and closes it.
  if (it.kind === "operator_access") return "/settings/workspace?section=uzemelteto";
  if (it.kind === "schedule_failed") return "/schedules";
  if (it.kind === "connector_login") return it.ref_id ? `/workshop?connector=${it.ref_id}` : "/workshop";
  if (!it.available || !it.channel_id) return null;
  const params = new URLSearchParams();
  if (it.thread_root_id) params.set("thread", it.thread_root_id);
  if (it.message_id) params.set("msg", it.message_id);
  const q = params.toString();
  return `/c/${it.channel_id}${q ? `?${q}` : ""}`;
}
