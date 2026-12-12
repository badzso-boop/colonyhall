// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { CheckCircle2, XCircle } from "lucide-react";
import { useActors } from "@/features/identity";
import { Button, Input, Select, toast } from "@/shared/ui";
import {
  useAssignWorkItem,
  useCancelWorkItem,
  useIntegrateWorkItem,
  type WorkItem,
} from "../api";
import { WorkVerdictDialog } from "./WorkVerdictDialog";
import { actorLabel } from "../model";

export function WorkItemActions({
  item,
  workerIds,
}: {
  item: WorkItem;
  workerIds: string[];
}) {
  const { t } = useTranslation("work");
  const actors = useActors().data;
  const assign = useAssignWorkItem();
  const integrate = useIntegrateWorkItem();
  const cancel = useCancelWorkItem();

  const [selectedWorker, setSelectedWorker] = useState(
    item.assignee_id ?? workerIds[0] ?? "",
  );
  const [prUrl, setPrUrl] = useState(item.pr_url ?? "");
  const [verdict, setVerdict] = useState<{
    mode: "review" | "test";
    pass: boolean;
  } | null>(null);

  return (
    <div className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface-sunken p-3">
      {item.state === "new" && workerIds.length > 0 ? (
        <>
          <Select
            aria-label={t("actions.assignLabel")}
            className="w-auto"
            value={selectedWorker}
            onChange={(e) => setSelectedWorker(e.target.value)}
          >
            {workerIds.map((id) => (
              <option key={id} value={id}>
                {actorLabel(actors, id)}
              </option>
            ))}
          </Select>
          <Button
            size="sm"
            variant="primary"
            disabled={!selectedWorker}
            loading={assign.isPending}
            onClick={() =>
              assign.mutate(
                { workItemId: item.id, workerId: selectedWorker },
                {
                  onSuccess: () => toast(t("actions.assignedToast")),
                  onError: (err) =>
                    toast(err instanceof Error ? err.message : String(err), {
                      tone: "danger",
                    }),
                },
              )
            }
          >
            {t("actions.assignButton")}
          </Button>
        </>
      ) : null}

      {item.state === "review" ? (
        <>
          <Button
            size="sm"
            variant="primary"
            icon={<CheckCircle2 className="size-3.5" />}
            onClick={() => setVerdict({ mode: "review", pass: true })}
          >
            {t("actions.reviewPass")}
          </Button>
          <Button
            size="sm"
            variant="danger"
            icon={<XCircle className="size-3.5" />}
            onClick={() => setVerdict({ mode: "review", pass: false })}
          >
            {t("actions.reviewFail")}
          </Button>
        </>
      ) : null}

      {item.state === "test" ? (
        <>
          <Button
            size="sm"
            variant="primary"
            icon={<CheckCircle2 className="size-3.5" />}
            onClick={() => setVerdict({ mode: "test", pass: true })}
          >
            {t("actions.testPass")}
          </Button>
          <Button
            size="sm"
            variant="danger"
            icon={<XCircle className="size-3.5" />}
            onClick={() => setVerdict({ mode: "test", pass: false })}
          >
            {t("actions.testFail")}
          </Button>
        </>
      ) : null}

      {item.state === "integration" ? (
        <>
          <Input
            aria-label={t("actions.prUrlPlaceholder")}
            className="max-w-xs"
            placeholder={t("actions.prUrlPlaceholder")}
            value={prUrl}
            onChange={(e) => setPrUrl(e.target.value)}
          />
          <Button
            size="sm"
            variant="primary"
            loading={integrate.isPending}
            onClick={() =>
              integrate.mutate(
                { workItemId: item.id, prUrl: prUrl.trim() || undefined },
                {
                  onSuccess: () => toast(t("actions.integratedToast")),
                  onError: (err) =>
                    toast(err instanceof Error ? err.message : String(err), {
                      tone: "danger",
                    }),
                },
              )
            }
          >
            {t("actions.integrate")}
          </Button>
        </>
      ) : null}

      <Button
        size="sm"
        variant="ghost"
        loading={cancel.isPending}
        onClick={() =>
          cancel.mutate(
            { workItemId: item.id },
            {
              onSuccess: () => toast(t("actions.cancelledToast")),
              onError: (err) =>
                toast(err instanceof Error ? err.message : String(err), {
                  tone: "danger",
                }),
            },
          )
        }
      >
        {t("actions.cancel")}
      </Button>

      {verdict ? (
        <WorkVerdictDialog
          open
          onOpenChange={(o) => {
            if (!o) setVerdict(null);
          }}
          item={item}
          mode={verdict.mode}
          initialPass={verdict.pass}
        />
      ) : null}
    </div>
  );
}
