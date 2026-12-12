// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Pause, Play, RotateCcw, XCircle } from "lucide-react";
import {
  PlanReadyDialog,
  planStateTone,
  usePlanTransition,
  type PlanDetail,
  type PlanTransitionAction,
} from "@/features/plans";
import { Badge, Button, toast } from "@/shared/ui";

/** Header bar above Plan / Work / Tests / Log tabs with state badge, Mehet ▶ trigger, and lifecycle transitions. */
export function PlanActionHeader({
  detail,
  onStarted,
}: {
  detail: PlanDetail;
  onStarted?: () => void;
}) {
  const { t } = useTranslation("plans");
  const transition = usePlanTransition();
  const [readyOpen, setReadyOpen] = useState(false);
  const plan = detail.plan;

  function act(action: PlanTransitionAction) {
    transition.mutate(
      { planId: plan.id, action },
      {
        onSuccess: (updated) =>
          toast(t("actions.updated", { state: t(`states.${updated.state}`) })),
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-surface px-3 py-2">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="font-mono text-meta font-semibold text-fg-muted">
            {plan.ref}
          </span>
          <Badge tone={planStateTone(plan.state)}>
            {t(`states.${plan.state}`)}
          </Badge>
          {plan.state === "draft" && plan.ready_proposed_at ? (
            <Badge tone="warning">{t("states.proposedReady")}</Badge>
          ) : null}
          {detail.pending_delete_requests > 0 ? (
            <Badge tone="danger">
              {t("deleteRequest.pendingCount", {
                count: detail.pending_delete_requests,
              })}
            </Badge>
          ) : null}
        </div>
        <h2 className="truncate text-title font-semibold text-fg">
          {plan.title}
        </h2>
      </div>

      <div className="flex flex-wrap items-center gap-1.5">
        {plan.state === "draft" || plan.state === "ready" ? (
          <Button
            size="sm"
            variant="primary"
            icon={<Play className="size-3.5" />}
            onClick={() => setReadyOpen(true)}
          >
            {t("actions.goReady")}
          </Button>
        ) : null}
        {plan.state === "ready" ||
        plan.state === "breakdown" ||
        plan.state === "in_progress" ||
        plan.state === "integration_test" ||
        plan.state === "acceptance" ? (
          <Button
            size="sm"
            icon={<Pause className="size-3.5" />}
            loading={transition.isPending}
            onClick={() => act("pause")}
          >
            {t("actions.pause")}
          </Button>
        ) : null}
        {plan.state === "paused" ? (
          <Button
            size="sm"
            variant="primary"
            icon={<Play className="size-3.5" />}
            loading={transition.isPending}
            onClick={() => act("resume")}
          >
            {t("actions.resume")}
          </Button>
        ) : null}
        {plan.state === "ready" ||
        plan.state === "breakdown" ||
        plan.state === "in_progress" ||
        plan.state === "paused" ||
        plan.state === "cancelled" ? (
          <Button
            size="sm"
            variant="ghost"
            icon={<RotateCcw className="size-3.5" />}
            loading={transition.isPending}
            onClick={() => act("draft")}
          >
            {t("actions.backToDraft")}
          </Button>
        ) : null}
        {plan.state !== "cancelled" && plan.state !== "closed" ? (
          <Button
            size="sm"
            variant="ghost"
            icon={<XCircle className="size-3.5" />}
            loading={transition.isPending}
            onClick={() => act("cancel")}
          >
            {t("actions.cancel")}
          </Button>
        ) : null}
      </div>

      <PlanReadyDialog
        open={readyOpen}
        onOpenChange={setReadyOpen}
        detail={detail}
        onStarted={onStarted}
      />
    </div>
  );
}
