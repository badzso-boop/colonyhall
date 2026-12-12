// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Check, MessageSquareWarning } from "lucide-react";
import { Button, Notice, Textarea, toast } from "@/shared/ui";
import { useDecideBreakdown, type PlanRun, type WorkItem } from "../api";
import { groupByWave } from "../model";

/** Breakdown approval card shown when the orchestrator's breakdown awaits human approval (§7.1). */
export function BreakdownApprovalCard({
  planId,
  run,
  items,
}: {
  planId: string;
  run: PlanRun;
  items: WorkItem[];
}) {
  const { t } = useTranslation("work");
  const decide = useDecideBreakdown();
  const [editingChanges, setEditingChanges] = useState(false);
  const [note, setNote] = useState("");

  if (run.breakdown_state !== "proposed") {
    if (run.breakdown_state === "open" && run.breakdown_note) {
      return (
        <Notice
          tone="warning"
          icon={<MessageSquareWarning className="size-4" />}
        >
          <p className="text-meta">
            {t("breakdown.lastNote", { note: run.breakdown_note })}
          </p>
        </Notice>
      );
    }
    return null;
  }

  const liveItems = items.filter((it) => it.state !== "cancelled");
  const waves = groupByWave(liveItems);

  function approve() {
    decide.mutate(
      { planId, body: { decision: "approve" } },
      {
        onSuccess: () => toast(t("breakdown.approvedToast")),
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  function sendChanges(e: FormEvent) {
    e.preventDefault();
    const trimmed = note.trim();
    if (!trimmed) return;
    decide.mutate(
      { planId, body: { decision: "changes", note: trimmed } },
      {
        onSuccess: () => {
          toast(t("breakdown.changesSentToast"));
          setNote("");
          setEditingChanges(false);
        },
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  return (
    <Notice tone="warning" icon={<MessageSquareWarning className="size-4" />}>
      <div className="flex flex-col gap-2">
        <div>
          <h3 className="font-semibold text-fg">
            {t("breakdown.title", {
              items: liveItems.length,
              waves: waves.length,
            })}
          </h3>
          <p className="mt-0.5 text-meta text-fg-muted">
            {t("breakdown.description")}
          </p>
        </div>

        {!editingChanges ? (
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              variant="primary"
              icon={<Check className="size-3.5" />}
              loading={decide.isPending}
              onClick={approve}
            >
              {t("breakdown.approve")}
            </Button>
            <Button
              size="sm"
              onClick={() => setEditingChanges(true)}
              disabled={decide.isPending}
            >
              {t("breakdown.requestChanges")}
            </Button>
          </div>
        ) : (
          <form onSubmit={sendChanges} className="flex flex-col gap-2">
            <label className="flex flex-col gap-1 text-meta">
              <span className="font-medium text-fg">
                {t("breakdown.noteLabel")}
              </span>
              <Textarea
                rows={3}
                value={note}
                onChange={(e) => setNote(e.target.value)}
                placeholder={t("breakdown.notePlaceholder")}
                required
              />
            </label>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="submit"
                size="sm"
                variant="primary"
                disabled={!note.trim()}
                loading={decide.isPending}
              >
                {t("breakdown.sendChanges")}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={() => setEditingChanges(false)}
                disabled={decide.isPending}
              >
                {t("breakdown.cancelChanges")}
              </Button>
            </div>
          </form>
        )}
      </div>
    </Notice>
  );
}
