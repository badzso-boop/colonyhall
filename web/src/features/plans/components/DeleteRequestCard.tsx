// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Check, Trash2, X } from "lucide-react";
import { Badge, Button, toast } from "@/shared/ui";
import { useDecideDeleteRequest, type PlanDeleteRequest } from "../api";

/** Renders one delete request card with human Approve / Reject actions when pending. */
export function DeleteRequestCard({
  planId,
  request,
}: {
  planId: string;
  request: PlanDeleteRequest;
}) {
  const { t } = useTranslation("plans");
  const decide = useDecideDeleteRequest();

  const tone =
    request.state === "approved"
      ? "success"
      : request.state === "rejected"
        ? "danger"
        : "warning";

  function act(decision: "approve" | "reject") {
    decide.mutate(
      { planId, deleteRequestId: request.id, decision },
      {
        onSuccess: () =>
          toast(
            t(
              decision === "approve"
                ? "deleteRequest.approvedToast"
                : "deleteRequest.rejectedToast",
            ),
          ),
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  return (
    <div className="flex flex-col gap-2 rounded-lg border border-warning/40 bg-warning-soft p-3 text-ui">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 font-medium text-fg">
          <Trash2 className="size-4 text-warning" aria-hidden />
          <span>{t("deleteRequest.title")}</span>
        </div>
        <Badge tone={tone}>{t(`deleteRequest.states.${request.state}`)}</Badge>
      </div>
      <div className="flex flex-wrap items-center gap-1.5 text-meta">
        <span className="text-fg-muted">{t("deleteRequest.blocks")}:</span>
        {request.block_ids.map((id) => (
          <code
            key={id}
            className="rounded-sm bg-surface px-1.5 py-0.5 font-mono text-fg"
          >
            §{id}
          </code>
        ))}
      </div>
      {request.reason ? (
        <p className="text-meta text-fg">
          <span className="text-fg-muted">{t("deleteRequest.reason")}: </span>
          {request.reason}
        </p>
      ) : null}
      {request.state === "pending" ? (
        <div className="flex flex-wrap gap-2 pt-1">
          <Button
            size="sm"
            variant="primary"
            icon={<Check className="size-3.5" />}
            loading={decide.isPending}
            onClick={() => act("approve")}
          >
            {t("deleteRequest.approve")}
          </Button>
          <Button
            size="sm"
            variant="danger"
            icon={<X className="size-3.5" />}
            loading={decide.isPending}
            onClick={() => act("reject")}
          >
            {t("deleteRequest.reject")}
          </Button>
        </div>
      ) : null}
    </div>
  );
}
