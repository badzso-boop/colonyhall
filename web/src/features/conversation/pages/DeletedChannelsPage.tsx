// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Hash, Lock, Trash2 } from "lucide-react";
import { useSession } from "@/features/identity";
import { localeOf } from "@/shared/i18n";
import { Button, EmptyState, PageHeader, Skeleton, toast } from "@/shared/ui";
import { useDeletedChannels, useSetDeleted } from "../api";
import type { Channel } from "../model";

/**
 * "Törölt csatornák" under Audit (issue 131, admins only): the channels an
 * admin deleted. Nothing was removed; restoring brings a channel back as
 * archived.
 */
export default function DeletedChannelsPage() {
  const { t, i18n } = useTranslation("conversation");
  const session = useSession();
  const admin = session.data?.actor.kind === "human" && session.data.actor.role === "admin";
  const deleted = useDeletedChannels(admin);
  const fmt = new Intl.DateTimeFormat(localeOf(i18n.language), { dateStyle: "medium", timeStyle: "short" });
  const list = deleted.data ?? [];
  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader icon={<Trash2 className="size-5" />} title={t("deleted.title")} />
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        {!deleted.data ? (
          <Skeleton className="h-24 w-full" />
        ) : list.length === 0 ? (
          <EmptyState icon={<Trash2 className="size-6" />} title={t("deleted.none")} body={t("deleted.noneBody")} />
        ) : (
          <ul className="mx-auto flex max-w-3xl flex-col gap-2">
            {list.map((c) => (
              <Row key={c.id} channel={c} when={c.deleted_at ? fmt.format(new Date(c.deleted_at)) : ""} />
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}

function Row({ channel, when }: { channel: Channel; when: string }) {
  const { t } = useTranslation("conversation");
  const restore = useSetDeleted(channel.id);
  const Icon = channel.kind === "private" ? Lock : Hash;
  return (
    <li className="flex items-center gap-3 rounded-lg border border-border bg-surface px-4 py-3">
      <Icon aria-hidden className="size-4 shrink-0 text-fg-subtle" />
      <div className="min-w-0 flex-1">
        <p className="truncate font-semibold">{channel.name}</p>
        <p className="text-meta text-fg-muted">{t("deleted.when", { when })}</p>
      </div>
      <Button
        size="sm"
        loading={restore.isPending}
        onClick={() =>
          restore.mutate(false, {
            onSuccess: () => toast(t("channel.delete.restored", { name: channel.name })),
            onError: (e) => toast(e.message, { tone: "danger" }),
          })
        }
      >
        {t("channel.delete.restore")}
      </Button>
    </li>
  );
}
