// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { useChannels } from "@/features/conversation";
import { useHosts } from "@/features/hosts";
import { localeOf } from "@/shared/i18n";
import { fullTime, relativeTime } from "@/shared/lib";
import { Badge, Markdown, Skeleton } from "@/shared/ui";
import { useLocations, type Project } from "../api";

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-1.5">
      <h3 className="text-ui font-semibold">{title}</h3>
      {children}
    </section>
  );
}

/** Áttekintés: description, channel, repositories, commands and where the guards found the checkout. */
export function OverviewTab({ project }: { project: Project }) {
  const { t, i18n } = useTranslation("projects");
  const locale = localeOf(i18n.language);
  const channels = useChannels();
  const hosts = useHosts();
  const locations = useLocations(project.id);
  const channel = channels.data?.find((c) => c.id === project.channel_id);
  const commands = Object.entries(project.commands);
  const now = new Date();
  return (
    <div className="flex flex-col gap-5">
      {project.description ? (
        <Markdown
          text={project.description}
          copyLabel={t("copy")}
          copiedLabel={t("copied")}
        />
      ) : (
        <p className="text-ui text-fg-muted">{t("overview.noDescription")}</p>
      )}
      {channel ? (
        <Block title={t("form.channel")}>
          <Link
            to={`/c/${channel.id}`}
            className="self-start text-ui text-accent hover:underline"
          >
            #{channel.name}
          </Link>
        </Block>
      ) : null}
      <Block title={t("form.repos")}>
        {project.repos.length === 0 ? (
          <p className="text-ui text-fg-muted">{t("overview.noRepos")}</p>
        ) : null}
        <ul className="flex flex-col gap-1 text-ui">
          {project.repos.map((r) => (
            <li key={r.url} className="flex flex-wrap items-center gap-2">
              <Badge tone="neutral">{r.provider}</Badge>
              <span className="font-mono break-all">{r.url}</span>
              <span className="font-mono text-fg-subtle">
                {r.default_branch}
              </span>
            </li>
          ))}
        </ul>
      </Block>
      <Block title={t("form.commands")}>
        {commands.length === 0 && project.test_commands.length === 0 ? (
          <p className="text-ui text-fg-muted">{t("overview.noCommands")}</p>
        ) : null}
        <dl className="grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1 text-ui">
          {commands.map(([name, cmd]) => (
            <div key={name} className="contents">
              <dt className="font-mono text-fg-muted">{name}</dt>
              <dd className="font-mono break-all">{cmd}</dd>
            </div>
          ))}
          {project.test_commands.map((c, i) => (
            <div key={`test-${i}`} className="contents">
              <dt className="font-mono text-fg-muted">
                test:{c.level}{" "}
                <span className="text-fg-subtle">({c.format})</span>
              </dt>
              <dd className="font-mono break-all">{c.command}</dd>
            </div>
          ))}
        </dl>
      </Block>
      <Block title={t("overview.locations")}>
        {locations.isPending ? <Skeleton className="h-8 w-full" /> : null}
        {locations.data?.length === 0 ? (
          <p className="text-ui text-fg-muted">{t("overview.noLocations")}</p>
        ) : null}
        <ul className="flex flex-col gap-1 text-ui">
          {locations.data?.map((l) => (
            <li key={l.id} className="flex flex-wrap items-center gap-2">
              <span className="font-semibold">
                {hosts.data?.find((h) => h.id === l.host_id)?.name ?? "…"}
              </span>
              <span className="font-mono break-all">{l.path}</span>
              <time
                className="text-meta text-fg-subtle"
                dateTime={l.reported_at}
                title={fullTime(l.reported_at, locale)}
              >
                {relativeTime(l.reported_at, now, locale)}
              </time>
            </li>
          ))}
        </ul>
      </Block>
    </div>
  );
}
