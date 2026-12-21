// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Gauge } from "lucide-react";
import { localeOf } from "@/shared/i18n";
import { cn } from "@/shared/lib";
import { IconButton, Popover, PopoverContent, PopoverTrigger } from "@/shared/ui";
import { useUsageRows, type UsageRow } from "@/features/hosts";

function Bar({ label, value, resets, locale }: { label: string; value: number | null; resets?: string; locale: string }) {
  const { t } = useTranslation("layout");
  const when = resets ? new Date(resets).toLocaleString(locale, { weekday: "short", hour: "2-digit", minute: "2-digit" }) : null;
  return (
    <div className="flex flex-col gap-0.5">
      <div className="flex items-baseline justify-between gap-2 text-meta">
        <span className="text-fg-muted">{label}</span>
        <span className={cn("tabular font-semibold", value !== null && value >= 80 ? "text-warning" : "text-fg")}>{value === null ? "–" : `${value} %`}</span>
      </div>
      <div className="h-1.5 overflow-hidden rounded-full bg-border" aria-hidden>
        <div className={cn("h-full rounded-full", value !== null && value >= 80 ? "bg-warning" : "bg-fg-muted")} style={{ width: `${value ?? 0}%` }} />
      </div>
      {when ? <span className="text-meta text-fg-subtle">{t("usage.resets", { when })}</span> : null}
    </div>
  );
}

function Row({ row, locale }: { row: UsageRow; locale: string }) {
  const { t } = useTranslation("layout");
  return (
    <li className="flex flex-col gap-2 py-2.5 first:pt-0 last:pb-0">
      <p className="flex items-baseline gap-2">
        <span className="font-semibold">{row.host}</span>
        <span className="text-meta text-fg-muted">{row.client === "claude" ? "Claude" : `Antigravity · ${row.group}`}</span>
      </p>
      <Bar label={t("usage.fiveHour")} value={row.fiveHour} resets={row.fiveHourResets} locale={locale} />
      <Bar label={t("usage.week")} value={row.week} resets={row.weekResets} locale={locale} />
    </li>
  );
}

/**
 * The header's usage gauge (issue 127): one button; its menu shows every
 * subscription (each machine's Claude and Antigravity login) with the
 * 5-hour and the weekly limit.
 */
export function UsageMenu() {
  const { t, i18n } = useTranslation("layout");
  const locale = localeOf(i18n.language);
  const rows = useUsageRows(true);
  const list = rows.data ?? [];
  const top = list.reduce((m, r) => Math.max(m, r.fiveHour ?? 0, r.week ?? 0), 0);
  return (
    <Popover>
      <PopoverTrigger asChild>
        <IconButton label={t("usage.title")} icon={<Gauge className={cn("size-5", top >= 80 && "text-warning")} />} />
      </PopoverTrigger>
      <PopoverContent label={t("usage.title")} align="end" className="max-h-[70vh] overflow-y-auto">
        <p className="mb-2 font-semibold">{t("usage.title")}</p>
        {rows.isPending ? (
          <p className="text-meta text-fg-muted">{t("usage.loading")}</p>
        ) : list.length === 0 ? (
          <p className="text-meta text-fg-muted">{t("usage.none")}</p>
        ) : (
          <ul className="divide-y divide-border">
            {list.map((r) => (
              <Row key={r.key} row={r} locale={locale} />
            ))}
          </ul>
        )}
      </PopoverContent>
    </Popover>
  );
}
