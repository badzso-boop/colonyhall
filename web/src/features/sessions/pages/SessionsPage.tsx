// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { Layers, Search } from "lucide-react";
import { useActors } from "@/features/identity";
import { useNow } from "@/shared/hooks";
import { localeOf } from "@/shared/i18n";
import { relativeTime } from "@/shared/lib";
import { Badge, EmptyState, Input, PageHeader, Select, Skeleton, Switch } from "@/shared/ui";
import { useFocusEnabled, useSessionsList } from "../api";
import { SESSION_STATUSES, type SessionStatus } from "../model";
import { SessionStatusBadge } from "../components/SessionStatusBadge";

/** Work sessions list page (§19.11): filter by agent, status, query or closed state. */
export default function SessionsPage() {
  const { t, i18n } = useTranslation("sessions");
  const locale = localeOf(i18n.language);
  const now = useNow();
  const focusEnabled = useFocusEnabled();
  const actors = useActors();

  const [q, setQ] = useState("");
  const [status, setStatus] = useState<"" | SessionStatus>("");
  const [agentId, setAgentId] = useState("");
  const [includeClosed, setIncludeClosed] = useState(false);

  const agents = useMemo(
    () => [...(actors.data?.values() ?? [])].filter((a) => a.kind === "agent").sort((a, b) => a.handle.localeCompare(b.handle)),
    [actors.data],
  );

  const list = useSessionsList(
    {
      q: q.trim() || undefined,
      status: status || undefined,
      agent_id: agentId || undefined,
      include_closed: includeClosed,
    },
    focusEnabled,
  );

  const sessions = list.data ?? [];
  const filtered = Boolean(q.trim() || status || agentId || includeClosed);

  return (
    <div className="flex h-full flex-col">
      <PageHeader icon={<Layers className="size-5" />} title={t("title")} />

      <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2.5">
        <label className="relative min-w-52 flex-1 sm:max-w-72">
          <Search aria-hidden className="pointer-events-none absolute top-2 left-2.5 size-4 text-fg-subtle" />
          <Input
            aria-label={t("filters.search")}
            placeholder={t("filters.search")}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            className="pl-8"
          />
        </label>

        <Select aria-label={t("filters.status")} className="w-auto" value={status} onChange={(e) => setStatus(e.target.value as "" | SessionStatus)}>
          <option value="">{t("filters.allStatuses")}</option>
          {SESSION_STATUSES.map((s) => (
            <option key={s} value={s}>
              {t(`statuses.${s}`)}
            </option>
          ))}
        </Select>

        <Select aria-label={t("filters.agent")} className="w-auto" value={agentId} onChange={(e) => setAgentId(e.target.value)}>
          <option value="">{t("filters.allAgents")}</option>
          {agents.map((a) => (
            <option key={a.id} value={a.id}>
              @{a.handle}
            </option>
          ))}
        </Select>

        <label className="inline-flex cursor-pointer items-center gap-2 text-ui text-fg-muted">
          <Switch checked={includeClosed} onCheckedChange={setIncludeClosed} />
          <span>{t("filters.includeClosed")}</span>
        </label>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        {!focusEnabled ? (
          <EmptyState icon={<Layers className="size-8" />} title={t("empty")} />
        ) : list.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-12" />
            <Skeleton className="h-12" />
          </div>
        ) : sessions.length === 0 ? (
          <EmptyState icon={<Layers className="size-8" />} title={filtered ? t("emptyFiltered") : t("empty")} />
        ) : (
          <div className="mx-auto max-w-5xl overflow-x-auto rounded-lg border border-border bg-surface">
            <table className="w-full border-collapse text-left text-ui">
              <thead>
                <tr className="border-b border-border text-meta font-semibold tracking-wide text-fg-subtle uppercase">
                  <th className="px-3 py-2">{t("table.name")}</th>
                  <th className="px-3 py-2">{t("table.agent")}</th>
                  <th className="px-3 py-2">{t("table.status")}</th>
                  <th className="px-3 py-2">{t("table.version")}</th>
                  <th className="px-3 py-2">{t("table.updated")}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {sessions.map((s) => {
                  const agent = actors.data?.get(s.owner_agent_id);
                  return (
                    <tr key={s.id} className="hover:bg-surface-sunken">
                      <td className="px-3 py-2.5">
                        <Link to={`/sessions/${s.id}`} className="font-mono font-medium text-accent-text hover:underline">
                          {s.name}
                        </Link>
                        {s.goal ? <p className="mt-0.5 max-w-md truncate text-meta text-fg-muted">{s.goal}</p> : null}
                      </td>
                      <td className="px-3 py-2.5 text-fg-muted">{agent ? `@${agent.handle}` : "—"}</td>
                      <td className="px-3 py-2.5">
                        <SessionStatusBadge session={s} />
                      </td>
                      <td className="px-3 py-2.5">
                        <Badge mono tone="neutral">{t("detail.version", { version: s.current_version })}</Badge>
                      </td>
                      <td className="px-3 py-2.5 text-meta text-fg-subtle">{relativeTime(s.updated_at, now, locale)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
