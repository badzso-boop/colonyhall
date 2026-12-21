// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { ListChecks } from "lucide-react";
import type { Message } from "../api";

/** A Focus task frame's first line: "@worker P-3/2 is yours: title". */
const FRAME = /^@([\w.-]+) (P-\d+\/\d+) is yours: (.+)$/;

export type TaskFrame = { handle: string; ref: string; title: string };

/**
 * The work item a Focus assignment message hands out, or null. The server
 * posts the task frame as a system message that opens the item's own thread
 * (one item = one thread = one agent session), so the message stays; the
 * channel only shows it as one line.
 */
export function taskFrameOf(m: Pick<Message, "kind" | "body" | "thread_root_id">): TaskFrame | null {
  if (m.kind !== "system" || m.thread_root_id) return null;
  const match = FRAME.exec(m.body.split("\n", 1)[0] ?? "");
  return match ? { handle: match[1]!, ref: match[2]!, title: match[3]! } : null;
}

/**
 * Issue 127 follow-up: a Focus assignment in the channel is one quiet line
 * (item, worker, title, replies) instead of the whole task frame; the frame
 * and the work are in the item's thread.
 */
export function TaskFrameRow({ message, frame, onOpenThread }: { message: Message; frame: TaskFrame; onOpenThread?: (rootId: string) => void }) {
  const { t } = useTranslation("conversation");
  return (
    <button
      type="button"
      data-message-id={message.id}
      onClick={() => onOpenThread?.(message.id)}
      className="flex w-full min-w-0 items-center gap-2 px-4 py-1 text-left text-meta text-fg-muted hover:bg-surface-sunken"
    >
      <ListChecks aria-hidden className="size-3.5 shrink-0 text-fg-subtle" />
      <span className="shrink-0 font-mono text-fg">{frame.ref}</span>
      <span className="shrink-0">@{frame.handle}</span>
      <span className="min-w-0 truncate">{frame.title}</span>
      {message.reply_count > 0 ? <span className="ml-auto shrink-0 text-accent-text">{t("taskFrame.replies", { count: message.reply_count })}</span> : null}
    </button>
  );
}
