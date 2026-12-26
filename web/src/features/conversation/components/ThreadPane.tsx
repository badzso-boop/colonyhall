// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useEffect, useLayoutEffect, useMemo, useRef } from "react";
import { useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { X } from "lucide-react";
import { localeOf } from "@/shared/i18n";
import { usePanes, useThreadHost } from "@/shared/panes";
import { EmptyState, IconButton, Skeleton } from "@/shared/ui";
import { GrantBar } from "@/features/approvals";
import { CompactionLive } from "@/features/compaction";
import { useActors, useSession } from "@/features/identity";
import { PreviewHeaderButton } from "@/features/previews";
import { ThreadSessionBadge } from "@/features/sessions";
import { useChannels, useMarkThreadRead, useThread } from "../api";
import { forgetThread, rememberThread } from "../openThreads";
import { useAttachments } from "../attachments";
import { isReadOnly } from "../channel";
import { useViewer } from "../viewer";
import { openAgent, openFiles, openTerminals } from "../workPanes";
import { ActivityLine } from "./ActivityLine";
import { Composer } from "./Composer";
import { DropZone } from "./DropZone";
import { markMessage } from "./Feed";
import { MessageItem } from "./MessageItem";

/** Within this many pixels of the end counts as "at the end". */
const NEAR_BOTTOM = 80;

/** The thread pane (round 31, part 5): the root, its replies, a composer of its own. */
export function ThreadPane({ rootId, hideClose = false, focus = false }: { rootId: string; hideClose?: boolean; focus?: boolean }) {
  const { t, i18n } = useTranslation("conversation");
  const locale = localeOf(i18n.language);
  const [, dispatch] = usePanes();
  const host = useThreadHost();
  const thread = useThread(rootId);
  const actors = useActors();
  const channels = useChannels();
  const session = useSession();
  const channelId = thread.data?.root.channel_id ?? "";
  const tray = useAttachments(channelId);
  const channel = channels.data?.find((c) => c.id === channelId);
  const role = session.data?.actor.role;
  const readOnly = channel ? isReadOnly(channel, role) : role === "observer";
  const viewer = useViewer(!readOnly);
  // A link to a reply (?thread=…&msg=…): scroll to it and mark it for a moment.
  const [params] = useSearchParams();
  const target = params.get("msg");
  const paneBody = useRef<HTMLDivElement>(null);
  const loadedTarget = thread.data && target && (thread.data.root.id === target || thread.data.replies.some((r) => r.id === target)) ? target : null;
  useEffect(() => (loadedTarget ? markMessage(paneBody.current, loadedTarget) : undefined), [loadedTarget]);
  // Opens at its end and stays there while replies arrive, unless the
  // viewer scrolled up or a reply link (?msg=) points elsewhere.
  const atBottom = useRef(true);
  const replyCount = thread.data?.replies.length ?? 0;
  const ready = Boolean(thread.data && actors.data);
  useLayoutEffect(() => {
    const el = paneBody.current;
    if (el && ready && !target && atBottom.current) el.scrollTop = el.scrollHeight;
  }, [ready, replyCount, target]);
  // Content that grows after the first paint (images, link cards, code
  // blocks) or a pane that gets shorter would leave the end out of view.
  const paneContent = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = paneBody.current;
    const inner = paneContent.current;
    if (!el || !inner || !ready || target || typeof ResizeObserver === "undefined") return;
    const follow = new ResizeObserver(() => {
      if (atBottom.current) el.scrollTop = el.scrollHeight;
    });
    follow.observe(inner);
    follow.observe(el);
    return () => follow.disconnect();
  }, [ready, target]);
  // The conversation remembers its open thread (see ConversationPage).
  const meId = session.data?.actor.id;
  useEffect(() => {
    if (!meId) return;
    if (channelId) rememberThread(meId, channelId, rootId);
    else if (thread.isError) forgetThread(meId, rootId);
  }, [meId, channelId, rootId, thread.isError]);
  const handles = useMemo(() => new Set([...(actors.data?.values() ?? [])].map((a) => a.handle)), [actors.data]);
  // "Szálaim": seeing the thread to its end marks it read (debounced, like the channel read).
  const markRead = useMarkThreadRead();
  const human = session.data?.actor.kind === "human";
  const lastReply = thread.data?.replies.at(-1)?.id;
  const rootLoaded = thread.data?.root.id;
  useEffect(() => {
    if (!human || !rootLoaded || !lastReply) return;
    const id = window.setTimeout(() => markRead.mutate(rootLoaded), 1000);
    return () => window.clearTimeout(id);
    // markRead is a fresh object each render; the ids are what matter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [human, rootLoaded, lastReply]);

  const header = (
    <header className="@container flex h-12 shrink-0 items-center gap-2 border-b border-border px-4">
      <h2 className="text-title font-semibold">{t("message.thread")}</h2>
      {channel && channel.kind !== "dm" ? <span className="truncate text-ui text-fg-muted"># {channel.name}</span> : null}
      <span className="ml-auto flex shrink-0 items-center gap-1">
        <ThreadSessionBadge threadRootId={rootId} />
        {human && channelId ? <PreviewHeaderButton channelId={channelId} threadRootId={rootId} /> : null}
        {host.actions?.(rootId)}
        {hideClose ? null : <IconButton label={t("message.closeThread")} icon={<X className="size-4" />} onClick={() => host.close(rootId)} />}
      </span>
    </header>
  );
  if (thread.isError) return <div className="flex h-full flex-col">{header}<EmptyState title={t("notFound")} /></div>;
  if (!thread.data || !actors.data) return <div className="flex h-full flex-col">{header}<Skeleton className="m-4 h-4 w-2/3" /></div>;

  const handlers = {
    onMention: (handle: string) => {
      const a = [...actors.data.values()].find((x) => x.handle === handle);
      if (a?.kind === "agent") dispatch(openAgent(a.id));
    },
    onFileClick: (author: { id: string; kind: string } | undefined, link: Parameters<typeof openFiles>[1]) => {
      if (author?.kind === "agent") dispatch(openFiles(author.id, link));
    },
    onOpenTerminal: (agentId: string, name: string) => dispatch(openTerminals(agentId, name)),
  };

  return (
    <DropZone onFiles={tray.add} className="flex h-full min-h-0 flex-col">
      {header}
      {viewer.human ? <GrantBar channelId={channelId} threadRootId={rootId} isDm={channel?.kind === "dm"} admin={viewer.admin} /> : null}
      <div
        ref={paneBody}
        className="min-h-0 flex-1 overflow-y-auto py-2"
        onScroll={(e) => {
          const el = e.currentTarget;
          atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < NEAR_BOTTOM;
        }}
      >
        <div ref={paneContent}>
          <MessageItem message={thread.data.root} actors={actors.data} handles={handles} viewer={viewer} locale={locale} summary={false} {...handlers} />
          <div className="my-2 flex items-center gap-3 px-4 text-meta text-fg-subtle after:h-px after:flex-1 after:bg-border">
            {t("message.replies", { count: thread.data.replies.length })}
          </div>
          {thread.data.replies.map((m) => (
            <MessageItem key={m.id} message={m} actors={actors.data} handles={handles} viewer={viewer} locale={locale} summary={false} {...handlers} />
          ))}
          <CompactionLive channelId={channelId} threadRootId={rootId} human={viewer.human} />
        </div>
      </div>
      <ActivityLine channelId={channelId} threadRootId={rootId} actors={actors.data} />
      <Composer
        channelId={channelId}
        threadRootId={rootId}
        placeholder={t("composer.threadPlaceholder")}
        tray={tray}
        readOnly={readOnly || Boolean(channel?.archived_at)}
        // A plan's thread (Focus) stays in the plan: no "send to the channel too" there.
        alsoToChannel={!focus && channel && channel.kind !== "dm" ? channel.name : undefined}
      />
    </DropZone>
  );
}
