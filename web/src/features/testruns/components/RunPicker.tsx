// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { useActors } from "@/features/identity";
import { useHosts } from "@/features/hosts";
import { localeOf } from "@/shared/i18n";
import { relativeTime } from "@/shared/lib";
import { Badge, Select } from "@/shared/ui";
import type { TestRun } from "../api";
import { formatDuration, shortCommit, shortId } from "../model";

export interface RunPickerProps {
  runs: TestRun[];
  selectedRun: TestRun | undefined;
  compareMode: "auto" | "none" | string;
  diffCounts: { newFailures: number; fixed: number; slower: number };
  onSelectRun: (runId: string) => void;
  onChangeCompare: (mode: string) => void;
}

export function RunPicker({ runs, selectedRun, compareMode, diffCounts, onSelectRun, onChangeCompare }: RunPickerProps) {
  const { t, i18n } = useTranslation("testruns");
  const locale = localeOf(i18n.language);
  const actors = useActors();
  const hosts = useHosts();
  const now = new Date();

  const formatOption = (r: TestRun) => {
    const actor = r.runner_id ? actors.data?.get(r.runner_id) : actors.data?.get(r.requested_by);
    const host = r.host_id ? hosts.data?.find((h) => h.id === r.host_id) : undefined;
    const parts = [
      t(`levels.${r.level}`),
      t(`source.${r.source}`),
      r.ref || "",
      r.commit ? `@${shortCommit(r.commit)}` : "",
      actor ? `@${actor.handle}` : "",
      host ? host.name : "",
      r.work_item_id ? t("picker.workItem", { id: shortId(r.work_item_id) }) : "",
      t(`status.${r.status}`),
      r.duration_ms > 0 ? formatDuration(r.duration_ms) : "",
      r.created_at ? relativeTime(r.created_at, now, locale) : "",
    ].filter(Boolean);
    return parts.join(" · ");
  };

  const comparableRuns = selectedRun
    ? runs.filter((r) => r.id !== selectedRun.id && r.level === selectedRun.level && r.status !== "queued")
    : [];

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Select
        aria-label={t("picker.label")}
        value={selectedRun?.id ?? ""}
        onChange={(e) => onSelectRun(e.target.value)}
        className="h-8 min-w-48 flex-1 text-meta sm:max-w-md"
      >
        {runs.map((r) => (
          <option key={r.id} value={r.id}>
            {formatOption(r)}
          </option>
        ))}
      </Select>

      {selectedRun && comparableRuns.length > 0 ? (
        <Select
          aria-label={t("picker.compareLabel")}
          value={compareMode}
          onChange={(e) => onChangeCompare(e.target.value)}
          className="h-8 w-auto text-meta"
        >
          <option value="auto">{t("picker.compareAuto")}</option>
          <option value="none">{t("picker.compareNone")}</option>
          {comparableRuns.map((r) => (
            <option key={r.id} value={r.id}>
              {formatOption(r)}
            </option>
          ))}
        </Select>
      ) : null}

      {diffCounts.newFailures > 0 ? <Badge tone="danger">{t("picker.diffNewFailures", { count: diffCounts.newFailures })}</Badge> : null}
      {diffCounts.fixed > 0 ? <Badge tone="success">{t("picker.diffFixed", { count: diffCounts.fixed })}</Badge> : null}
      {diffCounts.slower > 0 ? <Badge tone="warning">{t("picker.diffSlower", { count: diffCounts.slower })}</Badge> : null}
    </div>
  );
}
