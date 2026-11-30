// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { Archive, Hash, Lock, MessagesSquare } from "lucide-react";
import { useActors, useSession } from "@/features/identity";
import { localeOf } from "@/shared/i18n";
import { relativeTime } from "@/shared/lib";
import { useNow } from "@/shared/hooks";
import { Button, EmptyState, PageHeader, Skeleton, Tab, TabList, TabPanel, Tabs, toast } from "@/shared/ui";
import { useChannels, useSetMemberArchived } from "../api";
import { conversationTitle, memberArchivedList, type Actor, type ArchivedFilter, type Channel } from "../model";

const filters: ArchivedFilter[] = ["all", "channels", "dms"];

function isFilter(v: string | null): v is ArchivedFilter {
  return filters.includes(v as ArchivedFilter);
}

function KindIcon({ channel }: { channel: Channel }) {
  const Icon = channel.kind === "dm" ? MessagesSquare : channel.kind === "private" ? Lock : Hash;
  return <Icon aria-hidden className="size-4 shrink-0 text-fg-subtle" />;
}

function ArchivedRow({ channel, actors, meId, now }: { channel: Channel; actors: Map<string, Actor>; meId: string; now: Date }) {
  const { t, i18n } = useTranslation("conversation");
  const restore = useSetMemberArchived(channel.id);
  const title = conversationTitle(channel, actors, meId);
  return (
    <li className="flex items-center gap-3 rounded-lg border border-border bg-surface px-4 py-3">
      <KindIcon channel={channel} />
      <Link to={`/c/${channel.id}`} className="min-w-0 flex-1 hover:underline">
        <p className="truncate text-ui font-semibold">{channel.kind === "dm" ? title : `#${title}`}</p>
        {channel.member_archived_at ? (
          <p className="text-meta text-fg-subtle">{t("memberArchive.archivedWhen", { when: relativeTime(channel.member_archived_at, now, localeOf(i18n.language)) })}</p>
        ) : null}
      </Link>
      <Button
        size="sm"
        variant="ghost"
        loading={restore.isPending}
        onClick={() =>
          restore.mutate(false, {
            onSuccess: () => toast(t("memberArchive.restored", { name: title })),
            onError: (e) => toast(e.message, { tone: "danger" }),
          })
        }
      >
        {t("memberArchive.restore")}
      </Button>
    </li>
  );
}

/**
 * "Archivált beszélgetések": the DMs and channels the viewer archived for
 * themselves. Each opens read-only with its whole history; unarchiving puts
 * it back on the list. The filter is in the URL (?kind=channels|dms).
 */
export default function ArchivedPage() {
  const { t } = useTranslation("conversation");
  const now = useNow(60_000);
  const channels = useChannels();
  const actors = useActors();
  const session = useSession();
  const [params, setParams] = useSearchParams();
  const kind = params.get("kind");
  const filter: ArchivedFilter = isFilter(kind) ? kind : "all";
  const choose = (v: string) =>
    setParams(
      (p) => {
        const next = new URLSearchParams(p);
        if (v === "all") next.delete("kind");
        else next.set("kind", v);
        return next;
      },
      { replace: true },
    );
  const icon = <Archive className="size-5" />;
  const ready = channels.data && actors.data && session.data;
  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader icon={icon} title={t("memberArchive.title")} />
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        <div className="mx-auto flex max-w-3xl flex-col gap-4">
          <p className="text-ui text-fg-muted">{t("memberArchive.intro")}</p>
          <Tabs value={filter} onValueChange={choose}>
            <TabList label={t("memberArchive.title")}>
              {filters.map((f) => (
                <Tab key={f} value={f}>
                  {t(`memberArchive.filter.${f}`)}
                </Tab>
              ))}
            </TabList>
            {filters.map((f) => (
              <TabPanel key={f} value={f} className="pt-4">
                {!ready ? (
                  <Skeleton className="h-24 w-full" />
                ) : (
                  <ArchivedList list={memberArchivedList(channels.data, f)} actors={actors.data} meId={session.data.actor.id} now={now} />
                )}
              </TabPanel>
            ))}
          </Tabs>
        </div>
      </div>
    </div>
  );
}

function ArchivedList({ list, actors, meId, now }: { list: Channel[]; actors: Map<string, Actor>; meId: string; now: Date }) {
  const { t } = useTranslation("conversation");
  if (list.length === 0) return <EmptyState icon={<Archive className="size-6" />} title={t("memberArchive.none")} body={t("memberArchive.noneBody")} />;
  return (
    <ul className="flex flex-col gap-2">
      {list.map((c) => (
        <ArchivedRow key={c.id} channel={c} actors={actors} meId={meId} now={now} />
      ))}
    </ul>
  );
}
