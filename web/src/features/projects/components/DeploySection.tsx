// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, Rocket, ScrollText, Square, X } from "lucide-react";
import { Badge, Button, Dialog, Input, Notice, Skeleton } from "@/shared/ui";
import {
  useApproveDeploy,
  useCreateDeploy,
  useDeployLogs,
  useDeploys,
  useRejectDeploy,
  useStopDeploy,
  type DeployRequest,
  type Environment,
} from "../api";

function stateTone(state: DeployRequest["state"]): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (state) {
    case "awaiting_approval":
      return "warning";
    case "queued":
    case "running":
      return "accent";
    case "succeeded":
      return "success";
    case "rejected":
    case "failed":
    case "error":
      return "danger";
    default:
      return "neutral";
  }
}

export function DeployDialog({
  projectId,
  env,
  defaultRef,
  onClose,
}: {
  projectId: string;
  env: Environment;
  defaultRef: string;
  onClose: () => void;
}) {
  const { t } = useTranslation("projects");
  const createDeploy = useCreateDeploy(projectId);
  const [gitRef, setGitRef] = useState(defaultRef || "main");
  const [commitSha, setCommitSha] = useState("");
  const canSubmit = gitRef.trim() !== "" && !gitRef.trim().startsWith("-");

  return (
    <Dialog
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      title={t("env.deployTitle", { name: env.name })}
      closeLabel={t("close")}
      footer={
        <>
          <Button onClick={onClose}>{t("cancel")}</Button>
          <Button
            variant="primary"
            icon={<Rocket className="size-4" />}
            loading={createDeploy.isPending}
            disabled={!canSubmit}
            onClick={() =>
              createDeploy.mutate(
                {
                  project_id: projectId,
                  environment_id: env.id,
                  git_ref: gitRef.trim(),
                  commit_sha: commitSha.trim() || undefined,
                },
                { onSuccess: onClose },
              )
            }
          >
            {t("env.deployStart")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {env.production ? <Notice tone="warning">{t("env.deployProdWarning")}</Notice> : null}
        {createDeploy.error ? (
          <Notice tone="danger">{t("failed", { detail: createDeploy.error.message })}</Notice>
        ) : null}
        <label className="flex flex-col gap-1 text-ui">
          <span className="font-semibold">{t("env.deployRef")}</span>
          <Input className="font-mono" value={gitRef} onChange={(e) => setGitRef(e.target.value)} />
        </label>
        <label className="flex flex-col gap-1 text-ui">
          <span className="font-semibold">{t("env.deployCommit")}</span>
          <Input className="font-mono" value={commitSha} onChange={(e) => setCommitSha(e.target.value)} />
        </label>
      </div>
    </Dialog>
  );
}

export function DeployHistory({ projectId }: { projectId: string }) {
  const { t } = useTranslation("projects");
  const list = useDeploys(projectId);
  const approve = useApproveDeploy(projectId);
  const reject = useRejectDeploy(projectId);
  const stop = useStopDeploy(projectId);
  const [openLogsId, setOpenLogsId] = useState<string | null>(null);
  const logs = useDeployLogs(openLogsId);

  if (list.isPending) return <Skeleton className="h-20 w-full" />;
  if (list.isError) return <Notice tone="danger">{t("failed", { detail: list.error.message })}</Notice>;

  const rows = list.data;
  const actionErr = approve.error ?? reject.error ?? stop.error;

  return (
    <section className="flex flex-col gap-2 pt-2">
      <h3 className="text-body font-semibold">{t("env.historyTitle")}</h3>
      {actionErr ? <Notice tone="danger">{t("failed", { detail: actionErr.message })}</Notice> : null}
      {rows.length === 0 ? (
        <p className="text-ui text-fg-subtle">{t("env.historyEmpty")}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {rows.map((d) => {
            const expanded = openLogsId === d.id;
            const canDecide = d.state === "awaiting_approval";
            const canStop =
              d.state === "awaiting_approval" || d.state === "queued" || d.state === "running" || d.state === "succeeded";
            return (
              <li key={d.id} className="rounded-lg border border-border bg-surface p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono font-semibold">{d.environment_name}</span>
                  {d.production ? <Badge tone="danger">{t("env.productionBadge")}</Badge> : null}
                  <Badge tone={stateTone(d.state)}>{t(`env.states.${d.state}`)}</Badge>
                  <span className="font-mono text-meta text-fg-muted">{d.git_ref}</span>
                  {d.commit_sha ? <span className="font-mono text-meta text-fg-subtle">{d.commit_sha.slice(0, 7)}</span> : null}
                  <span className="ml-auto flex flex-wrap items-center gap-1">
                    {canDecide ? (
                      <>
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<Check className="size-3.5" />}
                          disabled={approve.isPending || reject.isPending}
                          onClick={() => approve.mutate({ deployId: d.id })}
                        >
                          {t("env.approve")}
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<X className="size-3.5" />}
                          disabled={approve.isPending || reject.isPending}
                          onClick={() => reject.mutate({ deployId: d.id })}
                        >
                          {t("env.reject")}
                        </Button>
                      </>
                    ) : null}
                    {canStop ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Square className="size-3.5" />}
                        disabled={stop.isPending}
                        onClick={() => stop.mutate({ deployId: d.id })}
                      >
                        {t("env.stop")}
                      </Button>
                    ) : null}
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<ScrollText className="size-3.5" />}
                      onClick={() => setOpenLogsId(expanded ? null : d.id)}
                    >
                      {expanded ? t("env.hideLogs") : t("env.logs")}
                    </Button>
                  </span>
                </div>
                {d.url ? <p className="mt-1 text-meta text-fg-muted">{d.url}</p> : null}
                {d.expires_at ? (
                  <p className="mt-0.5 text-meta text-fg-subtle">
                    {t("env.expiresAt")}: {new Date(d.expires_at).toLocaleString()}
                  </p>
                ) : null}
                {d.error_message ? <p className="mt-1 text-meta text-danger">{d.error_message}</p> : null}
                {d.decision_reason ? <p className="mt-1 text-meta text-fg-muted">{d.decision_reason}</p> : null}
                {expanded ? (
                  <div className="mt-2 rounded-md border border-border bg-surface-sunken p-2 font-mono text-meta">
                    {logs.isPending ? (
                      <Skeleton className="h-12 w-full" />
                    ) : logs.isError ? (
                      <Notice tone="danger">{t("failed", { detail: logs.error.message })}</Notice>
                    ) : !logs.data || logs.data.length === 0 ? (
                      <span className="text-fg-subtle">{t("env.logsEmpty")}</span>
                    ) : (
                      <pre className="max-h-60 overflow-auto whitespace-pre-wrap">
                        {logs.data.map((l) => `[${l.stream}] ${l.line}`).join("\n")}
                      </pre>
                    )}
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
