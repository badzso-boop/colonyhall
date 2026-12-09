// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { AlertCircle, CheckCircle2, Play } from "lucide-react";
import { Button, Dialog, Input, Notice, Select, toast } from "@/shared/ui";
import { usePlanTransition, type PlanDetail } from "../api";

/** "Mehet ▶" dialog: checks readiness and transitions draft -> ready, with F2 execution fields disabled until F2. */
export function PlanReadyDialog({
  open,
  onOpenChange,
  detail,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  detail: PlanDetail;
}) {
  const { t } = useTranslation("plans");
  const transition = usePlanTransition();
  const blocked = detail.not_ready;
  const canConfirm = detail.plan.state === "draft" && blocked.length === 0;

  function confirm() {
    transition.mutate(
      { planId: detail.plan.id, action: "ready" },
      {
        onSuccess: (p) => {
          toast(t("actions.updated", { state: t(`states.${p.state}`) }));
          onOpenChange(false);
        },
        onError: (err) => toast(err instanceof Error ? err.message : String(err), { tone: "danger" }),
      },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("ready.title", { ref: detail.plan.ref })}
      description={t("ready.summary")}
      closeLabel={t("ready.close")}
      size="lg"
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t("ready.cancel")}</Button>
          <Button
            variant="primary"
            icon={<Play className="size-4" />}
            disabled={!canConfirm}
            loading={transition.isPending}
            onClick={confirm}
          >
            {t("ready.confirm")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 rounded-md border border-border bg-surface-sunken p-3 text-meta">
          <dt className="text-fg-muted">{t("ready.file")}</dt>
          <dd className="font-mono text-fg">{detail.plan.file_path}</dd>
          <dt className="text-fg-muted">{t("ready.branch")}</dt>
          <dd className="font-mono text-fg">{detail.plan.plan_branch}</dd>
        </dl>

        {blocked.length === 0 ? (
          <Notice tone="success" icon={<CheckCircle2 className="size-4" />}>
            {t("ready.checksOk")}
          </Notice>
        ) : (
          <Notice tone="warning" icon={<AlertCircle className="size-4" />}>
            <p className="font-medium">{t("ready.checksBlocked")}</p>
            <ul className="mt-1 list-disc space-y-0.5 pl-4 text-meta">
              {blocked.map((reason, idx) => (
                <li key={idx}>{reason}</li>
              ))}
            </ul>
          </Notice>
        )}

        <fieldset disabled className="flex flex-col gap-3 rounded-lg border border-border bg-surface-sunken p-3 opacity-60">
          <legend className="px-1 text-meta font-semibold text-fg-muted">{t("ready.f2Section")}</legend>
          <p className="text-meta text-fg-subtle">{t("ready.f2Hint")}</p>
          <label className="flex flex-col gap-1 text-meta">
            <span className="font-medium text-fg-muted">{t("ready.f2Orchestrator")}</span>
            <Select defaultValue="" disabled>
              <option value="">{t("ready.f2OrchestratorPlaceholder")}</option>
            </Select>
          </label>
          <label className="flex flex-col gap-1 text-meta">
            <span className="font-medium text-fg-muted">{t("ready.f2Budget")}</span>
            <Input type="text" readOnly value="" placeholder={t("ready.f2BudgetPlaceholder")} disabled />
          </label>
        </fieldset>
      </div>
    </Dialog>
  );
}
