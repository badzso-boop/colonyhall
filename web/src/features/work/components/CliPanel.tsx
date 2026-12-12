// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Copy } from "lucide-react";
import { ApiError } from "@/shared/api";
import {
  Badge,
  EmptyState,
  IconButton,
  Notice,
  Select,
  Skeleton,
  toast,
} from "@/shared/ui";
import { usePlanApiCollection, usePlanCliScenario } from "../api";
import { caseForFile } from "../model";
import { useLatestCases } from "./ApiPanel";

function copy(text: string, done: string) {
  void navigator.clipboard?.writeText(text).then(
    () => toast(done),
    () => undefined,
  );
}

/**
 * Focus CLI panel (docs/27 10.2): the plan's CLI scenarios (tests/cli/*.yaml) with each step's latest result from
 * `colony scenario run -junit` streamed by `colony test`, and the commands to copy (a person runs them on their
 * machine; the terminal in the PWA only watches).
 */
export function CliPanel({ planId }: { planId: string }) {
  const { t } = useTranslation("work");
  const collection = usePlanApiCollection(planId);
  const [chosen, setChosen] = useState<string>();
  const { run, cases } = useLatestCases(planId, "junit", "colony scenario run");
  const files = collection.data?.scenarios ?? [];
  const path = chosen ?? files[0];
  const scenario = usePlanCliScenario(planId, path);

  if (collection.isPending) return <Skeleton className="h-40 w-full" />;
  if (collection.error) {
    const noRepo =
      collection.error instanceof ApiError && collection.error.status === 409;
    return (
      <Notice tone="warning">
        {noRepo ? t("api.noRepo") : collection.error.message}
      </Notice>
    );
  }
  if (files.length === 0)
    return <EmptyState title={t("cli.empty")} body={t("cli.emptyBody")} />;

  const runAll = `colony test -level e2e -format junit -report cli.xml -- colony scenario run -junit cli.xml ${files.join(" ")}`;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2 text-ui">
        <Select
          aria-label={t("cli.scenario")}
          value={path}
          onChange={(e) => setChosen(e.target.value)}
        >
          {files.map((f) => (
            <option key={f} value={f}>
              {f}
            </option>
          ))}
        </Select>
        <span className="text-caption text-fg-subtle">
          {run
            ? t("api.lastRun", {
                commit: run.commit.slice(0, 8),
                when: new Date(
                  run.finished_at ?? run.created_at,
                ).toLocaleString(),
              })
            : t("api.noRun")}
        </span>
      </div>
      <div className="flex items-center gap-2 rounded-md bg-bg-muted p-2">
        <code className="min-w-0 flex-1 break-all font-mono text-caption">
          {runAll}
        </code>
        <IconButton
          label={t("cli.copy")}
          icon={<Copy className="size-4" />}
          onClick={() => copy(runAll, t("cli.copied"))}
        />
      </div>
      {scenario.isPending ? (
        <Skeleton className="h-24 w-full" />
      ) : scenario.error ? (
        <Notice tone="danger">{scenario.error.message}</Notice>
      ) : (
        <ol
          className="flex flex-col gap-2"
          aria-label={scenario.data.name || path}
        >
          {scenario.data.steps.map((st, i) => {
            const c = caseForFile(cases, path!, st.name);
            const tone =
              c?.status === "passed"
                ? "success"
                : c?.status === "failed"
                  ? "danger"
                  : "neutral";
            return (
              <li
                key={i}
                className="flex flex-col gap-1 rounded-md border border-border p-2"
              >
                <div className="flex items-center gap-2 text-ui">
                  <span className="font-medium">
                    {i + 1}. {st.name}
                  </span>
                  <Badge tone={tone}>
                    {c ? t(`api.case.${c.status}`) : t("cli.notRun")}
                  </Badge>
                </div>
                <div className="flex items-center gap-2">
                  <code className="min-w-0 flex-1 break-all font-mono text-caption">
                    $ {st.run}
                  </code>
                  <IconButton
                    label={t("cli.copy")}
                    icon={<Copy className="size-4" />}
                    onClick={() => copy(st.run, t("cli.copied"))}
                  />
                </div>
                <p className="text-caption text-fg-subtle">
                  {st.expect
                    ? t("cli.expect", { pattern: st.expect, exit: st.exit })
                    : t("cli.exit", { exit: st.exit })}
                </p>
                {c?.status === "failed" && c.message ? (
                  <pre className="max-h-48 overflow-auto whitespace-pre-wrap font-mono text-caption text-danger">
                    {c.message}
                  </pre>
                ) : null}
              </li>
            );
          })}
        </ol>
      )}
    </div>
  );
}
