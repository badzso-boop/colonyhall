// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, Check, ChevronDown, ChevronRight, Minus, Search, X } from "lucide-react";
import { cn } from "@/shared/lib";
import { Badge, Button, Input, Select, Sheet } from "@/shared/ui";
import type { TestCase } from "../api";
import {
  caseKey,
  formatDuration,
  groupCasesByFile,
  isCaseFlaky,
  type CaseDiff,
  type CaseFilter,
} from "../model";
import { CaseDetail } from "./CaseDetail";

function CaseIcon({ status }: { status: TestCase["status"] }) {
  switch (status) {
    case "passed":
      return <Check className="size-3.5 shrink-0 text-success" aria-hidden />;
    case "failed":
      return <X className="size-3.5 shrink-0 text-danger" aria-hidden />;
    case "skipped":
      return <Minus className="size-3.5 shrink-0 text-fg-subtle" aria-hidden />;
  }
}

export interface TestTreeProps {
  cases: TestCase[];
  diff: Map<string, CaseDiff>;
  flakySet: Set<string>;
  compact?: boolean;
  canOpenFile?: boolean;
  onOpenLocation?: (file: string, line?: number) => void;
}

export function TestTree({ cases, diff, flakySet, compact, canOpenFile, onOpenLocation }: TestTreeProps) {
  const { t } = useTranslation("testruns");
  const [filter, setFilter] = useState<CaseFilter>("all");
  const [query, setQuery] = useState("");
  const [compactShowAll, setCompactShowAll] = useState(false);
  const [expandedFiles, setExpandedFiles] = useState<Record<string, boolean>>({});
  const [expandedCases, setExpandedCases] = useState<Record<string, boolean>>({});
  const [sheetCase, setSheetCase] = useState<TestCase | null>(null);

  if (compact && !compactShowAll) {
    const failedCases = cases.filter((c) => c.status === "failed");
    if (failedCases.length === 0) {
      return (
        <div className="flex items-center justify-between gap-2 rounded-md border border-border bg-surface p-3 text-ui">
          <span className="flex items-center gap-2 text-success">
            <Check className="size-4" aria-hidden />
            {t("tree.allPassed", { count: cases.length })}
          </span>
          {cases.length > 0 ? (
            <Button size="sm" variant="ghost" onClick={() => setCompactShowAll(true)}>
              {t("actions.showAllCases")}
            </Button>
          ) : null}
        </div>
      );
    }
    return (
      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between gap-2">
          <span className="text-meta font-semibold text-danger">{t("actions.failuresOnly")} ({failedCases.length})</span>
          <Button size="sm" variant="ghost" onClick={() => setCompactShowAll(true)}>
            {t("actions.showAllCases")}
          </Button>
        </div>
        <ul className="flex flex-col divide-y divide-border rounded-md border border-border bg-surface">
          {failedCases.map((c) => {
            const key = caseKey(c.file, c.name);
            const d = diff.get(key);
            const flaky = isCaseFlaky(c, flakySet);
            return (
              <li key={c.id}>
                <button
                  type="button"
                  onClick={() => setSheetCase(c)}
                  className="flex w-full flex-col gap-1 px-3 py-2.5 text-left hover:bg-surface-sunken"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="flex min-w-0 items-center gap-1.5 text-ui font-medium text-fg">
                      <CaseIcon status={c.status} />
                      <span className="truncate">{c.name}</span>
                    </span>
                    <span className="tabular shrink-0 text-meta text-fg-subtle">{formatDuration(c.duration_ms)}</span>
                  </div>
                  {c.file ? <span className="truncate font-mono text-meta text-fg-muted">{c.file}</span> : null}
                  {c.message ? <span className="line-clamp-2 font-mono text-meta text-danger">{c.message}</span> : null}
                  <div className="flex flex-wrap gap-1">
                    {d?.newFailure ? <Badge tone="danger">{t("tree.badges.newFailure")}</Badge> : null}
                    {flaky ? <Badge tone="warning">{t("tree.badges.flaky")}</Badge> : null}
                  </div>
                </button>
              </li>
            );
          })}
        </ul>
        <Sheet
          open={sheetCase !== null}
          onOpenChange={(o) => !o && setSheetCase(null)}
          title={sheetCase?.name ?? t("caseDetail.title")}
          description={sheetCase?.file || undefined}
          closeLabel={t("common:close")}
        >
          {sheetCase ? (
            <CaseDetail
              testCase={sheetCase}
              diff={diff.get(caseKey(sheetCase.file, sheetCase.name))}
              canOpenFile={canOpenFile}
              onOpenLocation={onOpenLocation}
            />
          ) : null}
        </Sheet>
      </div>
    );
  }

  const groups = groupCasesByFile(cases, diff, flakySet, filter, query);

  const toggleFile = (file: string, defaultOpen: boolean) => {
    setExpandedFiles((prev) => ({ ...prev, [file]: !(prev[file] ?? defaultOpen) }));
  };

  const toggleCase = (id: string, defaultOpen: boolean) => {
    setExpandedCases((prev) => ({ ...prev, [id]: !(prev[id] ?? defaultOpen) }));
  };

  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        {compact && compactShowAll ? (
          <Button size="sm" variant="ghost" onClick={() => setCompactShowAll(false)}>
            {t("actions.failuresOnly")}
          </Button>
        ) : null}
        <Select aria-label={t("tree.filterLabel")} value={filter} onChange={(e) => setFilter(e.target.value as CaseFilter)} className="h-8 w-auto text-meta">
          <option value="all">{t("tree.filters.all")}</option>
          <option value="failed">{t("tree.filters.failed")}</option>
          <option value="flaky">{t("tree.filters.flaky")}</option>
          <option value="changed">{t("tree.filters.changed")}</option>
        </Select>
        <div className="relative min-w-44 flex-1">
          <Search className="pointer-events-none absolute top-2 left-2.5 size-4 text-fg-subtle" aria-hidden />
          <Input
            aria-label={t("tree.search")}
            placeholder={t("tree.search")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="h-8 pl-8 text-meta"
          />
        </div>
      </div>

      {groups.length === 0 ? (
        <p className="rounded-md border border-border bg-surface p-4 text-center text-ui text-fg-muted">{t("tree.emptyCases")}</p>
      ) : (
        <div className="flex flex-col divide-y divide-border rounded-md border border-border bg-surface">
          {groups.map((g) => {
            const defaultFileOpen = g.failed > 0 || groups.length === 1;
            const fileOpen = expandedFiles[g.file] ?? defaultFileOpen;
            const label = g.file || t("tree.noFile");
            return (
              <div key={g.file} className="flex flex-col">
                <button
                  type="button"
                  aria-expanded={fileOpen}
                  onClick={() => toggleFile(g.file, defaultFileOpen)}
                  className={cn(
                    "flex w-full items-center gap-2 px-3 py-2 text-left text-ui transition-colors hover:bg-surface-sunken",
                    g.failed > 0 && "bg-danger-soft",
                  )}
                >
                  {fileOpen ? <ChevronDown className="size-4 shrink-0 text-fg-muted" aria-hidden /> : <ChevronRight className="size-4 shrink-0 text-fg-muted" aria-hidden />}
                  <CaseIcon status={g.failed > 0 ? "failed" : g.passed > 0 ? "passed" : "skipped"} />
                  <span className="min-w-0 flex-1 truncate font-mono text-meta font-semibold text-fg">{label}</span>
                  <span className="tabular flex shrink-0 items-center gap-1.5 text-meta text-fg-muted">
                    <span>({g.cases.length})</span>
                    {g.failed > 0 ? <Badge tone="danger">{g.failed}</Badge> : null}
                    {g.flaky > 0 ? <Badge tone="warning">{g.flaky}</Badge> : null}
                    <span>{formatDuration(g.durationMs)}</span>
                  </span>
                </button>

                {fileOpen ? (
                  <ul className="divide-y divide-border border-t border-border">
                    {g.cases.map((c) => {
                      const key = caseKey(c.file, c.name);
                      const d = diff.get(key);
                      const flaky = isCaseFlaky(c, flakySet);
                      const hasDetails = Boolean(c.message || c.location || c.attachments.length > 0);
                      const defaultCaseOpen = c.status === "failed" && hasDetails;
                      const caseOpen = expandedCases[c.id] ?? defaultCaseOpen;
                      return (
                        <li key={c.id} className="flex flex-col">
                          <button
                            type="button"
                            disabled={!hasDetails}
                            aria-expanded={hasDetails ? caseOpen : undefined}
                            onClick={() => hasDetails && toggleCase(c.id, defaultCaseOpen)}
                            className={cn(
                              "flex w-full items-center gap-2 py-2 pr-3 pl-8 text-left text-ui",
                              hasDetails && "hover:bg-surface-sunken",
                            )}
                          >
                            <CaseIcon status={c.status} />
                            <span className="min-w-0 flex-1 truncate text-fg">{c.name}</span>
                            <span className="flex shrink-0 flex-wrap items-center gap-1.5">
                              {d?.newFailure ? <Badge tone="danger">{t("tree.badges.newFailure")}</Badge> : null}
                              {d?.fixed ? <Badge tone="success">{t("tree.badges.fixed")}</Badge> : null}
                              {d?.slower2x ? <Badge tone="warning">{t("tree.badges.slower")}</Badge> : null}
                              {flaky ? (
                                <Badge tone="warning">
                                  <AlertTriangle className="size-3" aria-hidden />
                                  {t("tree.badges.flaky")}
                                </Badge>
                              ) : null}
                              <span className="tabular text-meta text-fg-subtle">{formatDuration(c.duration_ms)}</span>
                              {hasDetails ? (
                                caseOpen ? <ChevronDown className="size-3.5 text-fg-subtle" aria-hidden /> : <ChevronRight className="size-3.5 text-fg-subtle" aria-hidden />
                              ) : null}
                            </span>
                          </button>
                          {caseOpen && hasDetails ? (
                            <div className="border-t border-border bg-surface-sunken px-3 py-2.5 pl-10">
                              <CaseDetail
                                testCase={c}
                                diff={d}
                                canOpenFile={canOpenFile}
                                onOpenLocation={onOpenLocation}
                              />
                            </div>
                          ) : null}
                        </li>
                      );
                    })}
                  </ul>
                ) : null}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
