// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { useLocation, useNavigate } from "react-router";
import { X } from "lucide-react";
import { onEvent } from "@/shared/api";
import { hueVar, messageHref, plainText } from "@/shared/lib";
import { Avatar, IconButton } from "@/shared/ui";
import { useChannels } from "@/features/conversation";
import { useActors, useSession } from "@/features/identity";
import { excerpt, shouldNotify } from "../model";
import { useNotifications } from "../store";

/**
 * In-app notifications: a new message in a conversation whose notification
 * level asks for it pops a card (top right, on a phone at the top). Clicking
 * it opens the message as a new history entry, so the back button returns to
 * the conversation the viewer was in. Mounted once in the app frame.
 */
export function MessageNotifications() {
  const { t } = useTranslation("notifications");
  const navigate = useNavigate();
  const location = useLocation();
  const meId = useSession().data?.actor.id ?? "";
  const channels = useChannels().data;
  const actors = useActors().data;
  const items = useNotifications((s) => s.items);
  const dismiss = useNotifications((s) => s.dismiss);

  // The event handler reads the latest state without resubscribing.
  const latest = useRef({ meId, channels, location, t });
  useEffect(() => {
    latest.current = { meId, channels, location, t };
  });

  useEffect(
    () =>
      onEvent("message.created", (e) => {
        const { meId, channels, location, t } = latest.current;
        const m = e.data;
        const ch = channels?.find((c) => c.id === m.channel_id);
        const open = /^\/c\/([^/]+)$/.exec(location.pathname)?.[1] ?? null;
        const viewing = { channelId: open, threadId: new URLSearchParams(location.search).get("thread"), visible: document.visibilityState === "visible" };
        if (!ch || !shouldNotify(m, ch, meId, viewing, new Date())) return;
        const where = ch.kind === "dm" ? t("dm") : `#${ch.name}`;
        const text = excerpt(plainText(m.body)) || (m.attachments?.length ? t("attachment") : "");
        useNotifications.getState().push({
          id: m.message_id,
          href: messageHref({ channel_id: m.channel_id, id: m.message_id, thread_root_id: m.thread_root_id }),
          authorId: m.author_id,
          place: m.thread_root_id && ch.kind !== "dm" ? t("inThread", { place: where }) : where,
          text,
        });
      }),
    [],
  );

  if (!items.length) return null;
  return (
    <section
      aria-label={t("title")}
      aria-live="polite"
      className="pointer-events-none fixed inset-x-3 top-14 z-(--z-toast) flex flex-col gap-2 sm:inset-x-auto sm:right-4 sm:w-96"
    >
      {items.map((n) => {
        const a = actors?.get(n.authorId);
        const name = a ? a.display_name || a.handle : t("someone");
        return (
          <div key={n.id} className="pointer-events-auto flex items-start gap-1 rounded-lg border border-border bg-surface-raised p-1 shadow-overlay">
            <button
              type="button"
              className="flex min-w-0 flex-1 items-start gap-2.5 rounded-md p-2 text-left hover:bg-surface-sunken"
              onClick={() => {
                dismiss(n.id);
                navigate(n.href);
              }}
            >
              <Avatar
                kind={a?.kind === "agent" ? "agent" : "human"}
                name={a?.handle ?? "?"}
                emoji={a?.avatar_emoji}
                ringColor={a?.kind === "agent" ? hueVar(a.effective_color) : undefined}
              />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="flex min-w-0 items-baseline gap-1.5 text-ui">
                  <b className="truncate font-semibold">{name}</b>
                  <span className="truncate text-meta text-fg-muted">{n.place}</span>
                </span>
                {n.text ? <span className="line-clamp-2 text-ui text-fg-muted">{n.text}</span> : null}
              </span>
            </button>
            <IconButton label={t("close")} icon={<X className="size-4" />} size="sm" onClick={() => dismiss(n.id)} />
          </div>
        );
      })}
    </section>
  );
}
