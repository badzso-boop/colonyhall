// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { isOnline, useHosts } from "@/features/hosts";
import { useLocations, useProject } from "@/features/projects";
import { ApiError } from "@/shared/api";
import { Button, Dialog, Input, Notice, Select, toast } from "@/shared/ui";
import { useRequestTestRun, type TestRun, type TestRunLevel } from "../api";
import { TEST_LEVELS } from "../model";

export interface RunTestsDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  projectId: string;
  planId?: string;
  workItemId?: string;
  defaultLevel?: TestRunLevel;
  defaultRef?: string;
  onStarted?: (runs: TestRun[]) => void;
}

export function RunTestsDialog({
  open,
  onOpenChange,
  projectId,
  planId,
  workItemId,
  defaultLevel,
  defaultRef,
  onStarted,
}: RunTestsDialogProps) {
  const { t } = useTranslation("testruns");
  const project = useProject(projectId);
  const locations = useLocations(projectId);
  const hosts = useHosts();
  const request = useRequestTestRun();

  const configuredLevels = useMemo(() => {
    const cmds = project.data?.test_commands ?? [];
    const set = new Set<TestRunLevel>();
    for (const c of cmds) {
      if (TEST_LEVELS.includes(c.level as TestRunLevel)) set.add(c.level as TestRunLevel);
    }
    return TEST_LEVELS.filter((lv) => set.has(lv));
  }, [project.data?.test_commands]);

  const hostOptions = useMemo(() => {
    const locs = locations.data ?? [];
    const allHosts = hosts.data ?? [];
    const now = new Date();
    return locs.map((loc) => {
      const h = allHosts.find((x) => x.id === loc.host_id);
      return {
        hostId: loc.host_id,
        name: h?.name ?? loc.host_id.slice(0, 8),
        online: h ? isOnline(h, now) : false,
        path: loc.path,
      };
    });
  }, [locations.data, hosts.data]);

  const initialLevel = defaultLevel && configuredLevels.includes(defaultLevel) ? defaultLevel : (configuredLevels[0] ?? "unit");
  const [levelChoice, setLevelChoice] = useState<TestRunLevel | "all">(initialLevel);
  const [hostChoice, setHostChoice] = useState("");
  const [refInput, setRefInput] = useState(() => defaultRef ?? project.data?.repos[0]?.default_branch ?? "");
  const [commitInput, setCommitInput] = useState("");
  const [error, setError] = useState<string | null>(null);

  const selectedLevel =
    levelChoice === "all" || configuredLevels.includes(levelChoice) ? levelChoice : (configuredLevels[0] ?? "unit");
  const selectedHost = hostChoice || hostOptions.find((h) => h.online)?.hostId || hostOptions[0]?.hostId || "";
  const effectiveRef = refInput || defaultRef || project.data?.repos[0]?.default_branch || "";

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError(null);
    const levelsToRun: TestRunLevel[] = selectedLevel === "all" ? configuredLevels : [selectedLevel];
    if (!selectedHost || levelsToRun.length === 0) return;
    try {
      const created: TestRun[] = [];
      for (const lv of levelsToRun) {
        const run = await request.mutateAsync({
          project_id: projectId,
          plan_id: planId || undefined,
          work_item_id: workItemId || undefined,
          host_id: selectedHost,
          level: lv,
          ref: effectiveRef.trim() || undefined,
          commit: commitInput.trim() || undefined,
        });
        created.push(run);
      }
      toast(t("runDialog.queued", { count: created.length }));
      onStarted?.(created);
      onOpenChange(false);
    } catch (err) {
      const detail = err instanceof ApiError ? (err.problem?.detail ?? err.message) : err instanceof Error ? err.message : String(err);
      setError(detail);
    }
  }

  const noCommands = project.isSuccess && configuredLevels.length === 0;
  const noMachines = locations.isSuccess && hostOptions.length === 0;

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("runDialog.title")}
      description={t("runDialog.description")}
      closeLabel={t("runDialog.cancel")}
      footer={
        <>
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            {t("runDialog.cancel")}
          </Button>
          <Button
            type="submit"
            form="run-tests-form"
            variant="primary"
            loading={request.isPending}
            disabled={noCommands || noMachines || !selectedHost}
          >
            {t("runDialog.submit")}
          </Button>
        </>
      }
    >
      <form id="run-tests-form" onSubmit={(e) => void handleSubmit(e)} className="flex flex-col gap-3">
        {noCommands ? <Notice tone="warning">{t("runDialog.noCommands")}</Notice> : null}
        {noMachines ? <Notice tone="warning">{t("runDialog.noMachines")}</Notice> : null}
        {error ? <Notice tone="danger">{t("runDialog.failed", { detail: error })}</Notice> : null}

        <label className="flex flex-col gap-1">
          <span className="text-ui font-medium text-fg">{t("runDialog.level")}</span>
          <Select value={selectedLevel} onChange={(e) => setLevelChoice(e.target.value as TestRunLevel | "all")}>
            {configuredLevels.map((lv) => (
              <option key={lv} value={lv}>
                {t(`levels.${lv}`)}
              </option>
            ))}
            {configuredLevels.length > 1 ? <option value="all">{t("levels.all")}</option> : null}
          </Select>
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-ui font-medium text-fg">{t("runDialog.machine")}</span>
          <Select value={selectedHost} onChange={(e) => setHostChoice(e.target.value)} disabled={noMachines}>
            {hostOptions.map((h) => (
              <option key={h.hostId} value={h.hostId}>
                {h.name} ({h.online ? t("runDialog.online") : t("runDialog.offline")}) · {h.path}
              </option>
            ))}
          </Select>
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-ui font-medium text-fg">{t("runDialog.ref")}</span>
          <Input value={refInput} placeholder={defaultRef ?? project.data?.repos[0]?.default_branch ?? "main"} onChange={(e) => setRefInput(e.target.value)} />
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-ui font-medium text-fg">{t("runDialog.commit")}</span>
          <Input value={commitInput} placeholder={t("runDialog.commitPlaceholder")} onChange={(e) => setCommitInput(e.target.value)} />
        </label>
      </form>
    </Dialog>
  );
}
