// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Button, Dialog, Input, Select, toast } from "@/shared/ui";
import { useCreateABBaseline } from "../api";

export function BaselineDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
}) {
  const { t } = useTranslation("focus");
  const { t: tc } = useTranslation("common");
  const mut = useCreateABBaseline();
  const [title, setTitle] = useState("");
  const [size, setSize] = useState("M");
  const [humanMsgs, setHumanMsgs] = useState("0");
  const [interruptions, setInterruptions] = useState("0");
  const [runsCount, setRunsCount] = useState("0");
  const [leadMinutes, setLeadMinutes] = useState("0");
  const [repairs, setRepairs] = useState("0");
  const [costUsd, setCostUsd] = useState("0");
  const [note, setNote] = useState("");

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!title.trim()) return;
    mut.mutate(
      {
        title: title.trim(),
        size,
        human_messages: Number(humanMsgs) || 0,
        interruptions: Number(interruptions) || 0,
        runs_count: Number(runsCount) || 0,
        lead_seconds: (Number(leadMinutes) || 0) * 60,
        repair_prs_14d: Number(repairs) || 0,
        cost_usd: Number(costUsd) || 0,
        note: note.trim(),
      },
      {
        onSuccess: () => {
          toast(t("metrics.dialog.savedToast"));
          setTitle("");
          setNote("");
          onOpenChange(false);
        },
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("metrics.dialog.title")}
      closeLabel={tc("close")}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>
            {t("metrics.dialog.cancel")}
          </Button>
          <Button
            type="submit"
            form="ab-baseline-form"
            variant="primary"
            disabled={!title.trim()}
            loading={mut.isPending}
          >
            {t("metrics.dialog.save")}
          </Button>
        </>
      }
    >
      <form
        id="ab-baseline-form"
        onSubmit={submit}
        className="flex flex-col gap-3 text-meta"
      >
        <label className="flex flex-col gap-1">
          <span className="font-medium text-fg">
            {t("metrics.dialog.nameLabel")}
          </span>
          <Input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            required
            maxLength={140}
          />
        </label>
        <div className="grid grid-cols-2 gap-3">
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">
              {t("metrics.dialog.sizeLabel")}
            </span>
            <Select value={size} onChange={(e) => setSize(e.target.value)}>
              <option value="S">S</option>
              <option value="M">M</option>
              <option value="L">L</option>
            </Select>
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">
              {t("metrics.dialog.humanMessages")}
            </span>
            <Input
              type="number"
              min={0}
              value={humanMsgs}
              onChange={(e) => setHumanMsgs(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">
              {t("metrics.dialog.interruptions")}
            </span>
            <Input
              type="number"
              min={0}
              value={interruptions}
              onChange={(e) => setInterruptions(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">
              {t("metrics.dialog.runsCount")}
            </span>
            <Input
              type="number"
              min={0}
              value={runsCount}
              onChange={(e) => setRunsCount(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">
              {t("metrics.dialog.leadMinutes")}
            </span>
            <Input
              type="number"
              min={0}
              value={leadMinutes}
              onChange={(e) => setLeadMinutes(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">
              {t("metrics.dialog.repairPRs")}
            </span>
            <Input
              type="number"
              min={0}
              value={repairs}
              onChange={(e) => setRepairs(e.target.value)}
            />
          </label>
        </div>
        <label className="flex flex-col gap-1">
          <span className="font-medium text-fg">
            {t("metrics.dialog.costUsd")}
          </span>
          <Input
            type="number"
            min={0}
            step="0.01"
            value={costUsd}
            onChange={(e) => setCostUsd(e.target.value)}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="font-medium text-fg">
            {t("metrics.dialog.note")}
          </span>
          <Input
            value={note}
            onChange={(e) => setNote(e.target.value)}
            maxLength={500}
          />
        </label>
      </form>
    </Dialog>
  );
}
