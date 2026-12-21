// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
  LogIn,
  Pencil,
  Plug,
  Plus,
  RefreshCw,
  RotateCcw,
  Trash2,
  Upload,
} from "lucide-react";
import { fullTime } from "@/shared/lib";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  IconButton,
  Notice,
  Select,
  Skeleton,
  Switch,
  toast,
} from "@/shared/ui";
import {
  useActivateConnectorVersion,
  useConnectors,
  useConnectorVersions,
  useDeleteConnector,
  useRefreshConnector,
  useSetApprovalOff,
  useSetToolRisk,
  useStartConnectorOAuth,
  type Connector,
  type ConnectorVersion,
  type ToolRisk,
} from "../api";
import { ConnectorDialog } from "./ConnectorDialog";
import { ConnectorWizard } from "./ConnectorWizard";
import { CustomMcpProjectDialog } from "./CustomMcpProjectDialog";

const riskTone = {
  read: "neutral",
  write: "warning",
  external: "danger",
} as const;

/** The connectors with their tools, risks and the approval switch. */
export function ConnectorsTab({ owner }: { owner: boolean }) {
  const { t } = useTranslation("workshop");
  const list = useConnectors();
  const [editing, setEditing] = useState<Connector | "new" | null>(null);
  const [uploadingFor, setUploadingFor] = useState<
    { connector: Connector | null; latest?: ConnectorVersion | null } | null
  >(null);
  const [deleting, setDeleting] = useState<Connector | null>(null);
  if (list.isPending) return <Skeleton className="h-24 w-full" />;
  if (list.isError)
    return <p className="text-ui text-danger">{list.error.message}</p>;
  const {
    connectors,
    secrets_available: keys,
    oauth_available: oauthAvailable,
    custom_mcp_available: customMcpAvailable,
  } = list.data;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-2">
        <span className="mr-auto" />
        {customMcpAvailable ? (
          <Button
            size="sm"
            variant="secondary"
            icon={<Upload className="size-4" />}
            onClick={() => setUploadingFor({ connector: null })}
          >
            {t("customMcp.uploadButton")}
          </Button>
        ) : null}
        <Button
          size="sm"
          variant="primary"
          icon={<Plus className="size-4" />}
          onClick={() => setEditing("new")}
        >
          {t("connectors.new")}
        </Button>
      </div>
      {!keys ? <Notice tone="warning">{t("connectors.noKeys")}</Notice> : null}
      {connectors.length === 0 ? (
        <EmptyState
          icon={<Plug className="size-5" />}
          title={t("connectors.empty")}
          body={t("connectors.emptyBody")}
        />
      ) : (
        <ul className="flex flex-col gap-3">
          {connectors.map((c) => (
            <ConnectorCard
              key={c.id}
              c={c}
              owner={owner}
              oauthAvailable={oauthAvailable}
              customMcpAvailable={customMcpAvailable}
              onEdit={() => setEditing(c)}
              onNewVersion={(latest) => setUploadingFor({ connector: c, latest })}
              onDelete={() => setDeleting(c)}
            />
          ))}
        </ul>
      )}
      {editing === "new" ? (
        <ConnectorWizard
          secretsAvailable={keys}
          oauthAvailable={oauthAvailable}
          onClose={() => setEditing(null)}
        />
      ) : editing ? (
        <ConnectorDialog
          connector={editing}
          secretsAvailable={keys}
          oauthAvailable={oauthAvailable}
          onClose={() => setEditing(null)}
        />
      ) : null}
      {uploadingFor ? (
        <CustomMcpProjectDialog
          connector={uploadingFor.connector}
          latestVersion={uploadingFor.latest}
          secretsAvailable={keys}
          onClose={() => setUploadingFor(null)}
        />
      ) : null}
      {deleting ? (
        <DeleteDialog c={deleting} onClose={() => setDeleting(null)} />
      ) : null}
    </div>
  );
}

function ConnectorCard({
  c,
  owner,
  oauthAvailable,
  customMcpAvailable,
  onEdit,
  onNewVersion,
  onDelete,
}: {
  c: Connector;
  owner: boolean;
  oauthAvailable: boolean;
  customMcpAvailable: boolean;
  onEdit: () => void;
  onNewVersion: (latest?: ConnectorVersion | null) => void;
  onDelete: () => void;
}) {
  const { t, i18n } = useTranslation("workshop");
  const refresh = useRefreshConnector();
  const startOAuth = useStartConnectorOAuth();
  const approval = useSetApprovalOff();
  const setRisk = useSetToolRisk();
  const versions = useConnectorVersions(c.id, Boolean(c.custom_project));
  const activateVer = useActivateConnectorVersion();
  const [pendingRiskVer, setPendingRiskVer] = useState<number | null>(null);
  const fail = (e: Error) => toast(e.message, { tone: "danger" });
  return (
    <li className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-3">
      <div className="flex flex-wrap items-start gap-2">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-semibold">{c.title}</span>
            <code className="font-mono text-meta text-fg-subtle">{c.slug}</code>
            <Badge tone="neutral">{t(`connectors.kind.${c.kind}`)}</Badge>
            {c.custom_project ? (
              <Badge tone="info">{t("customMcp.badge")}</Badge>
            ) : null}
            {c.custom_project && c.active_version ? (
              <Badge tone="neutral">
                {t("customMcp.versionBadge", { version: c.active_version })}
              </Badge>
            ) : null}
            <Badge
              tone={
                c.state === "error"
                  ? "danger"
                  : c.state === "needs_login"
                    ? "warning"
                    : c.state === "ok"
                      ? "success"
                      : "neutral"
              }
            >
              {t(`connectors.state.${c.state}`)}
            </Badge>
            {c.stdio_state ? (
              <Badge
                tone={
                  c.stdio_state === "running"
                    ? "success"
                    : c.stdio_state === "starting" ||
                        c.stdio_state === "building"
                      ? "warning"
                      : "danger"
                }
              >
                {t(`stdio.state.${c.stdio_state}`)}
              </Badge>
            ) : null}
            {c.approval_off ? (
              <Badge tone="warning">{t("connectors.approvalOff")}</Badge>
            ) : null}
          </div>
          {c.kind === "stdio" ? (
            <p className="mt-1 truncate font-mono text-meta text-fg-muted">
              {c.host_name ? `${c.host_name}: ` : ""}
              {c.command} {(c.args ?? []).join(" ")}
            </p>
          ) : (
            <p className="mt-1 truncate font-mono text-meta text-fg-muted">
              {c.base_url}
            </p>
          )}
          <p className="text-meta text-fg-muted">
            {c.has_secret
              ? c.secret_hint
                ? t("connectors.secret", { hint: c.secret_hint })
                : t("connectors.secretSet")
              : null}
            {c.tools_cached_at ? (
              <span className="ml-2">
                {t("connectors.fetched", {
                  when: fullTime(c.tools_cached_at, i18n.language),
                })}
              </span>
            ) : null}
          </p>
          {c.stdio_error ? <Notice tone="danger">{c.stdio_error}</Notice> : null}
          {c.last_error ? <Notice tone="danger">{c.last_error}</Notice> : null}
        </div>
        <div className="flex items-center gap-1">
          {c.custom_project && customMcpAvailable ? (
            <Button
              size="sm"
              variant="secondary"
              icon={<Upload className="size-3.5" />}
              onClick={() => onNewVersion(versions.data?.[0] ?? null)}
            >
              {t("customMcp.newVersionButton")}
            </Button>
          ) : null}
          {c.auth === "oauth" ? (
            <Button
              size="sm"
              variant={c.state === "needs_login" ? "primary" : "ghost"}
              icon={<LogIn className="size-4" />}
              loading={startOAuth.isPending}
              disabled={!oauthAvailable}
              onClick={() =>
                startOAuth.mutate(c.id, {
                  onSuccess: (res) => window.location.assign(res.authorize_url),
                  onError: fail,
                })
              }
            >
              {c.state === "needs_login" && c.last_error
                ? t("connectors.signInAgain")
                : t("connectors.signIn")}
            </Button>
          ) : null}
          {c.kind === "mcp" || c.kind === "stdio" ? (
            <IconButton
              label={t("connectors.refresh")}
              icon={<RefreshCw className="size-4" />}
              onClick={() => refresh.mutate(c.id, { onError: fail })}
              disabled={refresh.isPending}
            />
          ) : null}
          <IconButton
            label={t("connectors.edit")}
            icon={<Pencil className="size-4" />}
            onClick={onEdit}
          />
          <IconButton
            label={t("connectors.delete")}
            icon={<Trash2 className="size-4" />}
            onClick={onDelete}
          />
        </div>
      </div>

      <label className="flex items-start gap-3 text-ui">
        <Switch
          checked={c.approval_off}
          disabled={!owner || approval.isPending}
          onCheckedChange={(off) =>
            approval.mutate({ id: c.id, off }, { onError: fail })
          }
          aria-label={t("connectors.approvalLabel")}
        />
        <span className="flex flex-col">
          <span className="font-medium">{t("connectors.approvalLabel")}</span>
          <span className="text-meta text-fg-muted">
            {t("connectors.approvalHint")}
          </span>
        </span>
      </label>

      {c.tools.length === 0 ? (
        <p className="text-meta text-fg-muted">{t("connectors.noTools")}</p>
      ) : (
        <details>
          <summary className="cursor-pointer text-ui font-medium">
            {t("connectors.tools", { count: c.tools.length })}
          </summary>
          <p className="mt-1 text-meta text-fg-muted">
            {t("connectors.riskHint")}
          </p>
          <ul className="mt-2 flex flex-col divide-y divide-border rounded-md border border-border">
            {c.tools.map((tool) => (
              <li
                key={tool.name}
                className="flex flex-wrap items-center gap-2 px-2 py-1.5 text-ui"
              >
                <span className="min-w-0 flex-1 basis-48">
                  <code className="font-mono text-meta">
                    {c.slug}__{tool.name}
                  </code>
                  <span className="block truncate text-meta text-fg-muted">
                    {tool.description}
                  </span>
                </span>
                <Badge tone={riskTone[tool.effective_risk]}>
                  {t(`connectors.risk.${tool.effective_risk}`)}
                </Badge>
                {tool.overridden ? (
                  <span className="text-meta text-fg-subtle">
                    {t("connectors.overridden")}
                  </span>
                ) : null}
                <Select
                  aria-label={t("connectors.riskLabel")}
                  value={tool.effective_risk}
                  disabled={setRisk.isPending}
                  onChange={(e) => {
                    const risk = e.target.value as ToolRisk;
                    setRisk.mutate(
                      {
                        id: c.id,
                        tool: tool.name,
                        risk: risk === tool.risk ? "" : risk,
                      },
                      { onError: fail },
                    );
                  }}
                >
                  {(["read", "write", "external"] as const).map((r) => (
                    <option key={r} value={r}>
                      {t(`connectors.risk.${r}`)}
                    </option>
                  ))}
                </Select>
              </li>
            ))}
          </ul>
        </details>
      )}
      {c.custom_project ? (
        <details>
          <summary className="cursor-pointer text-ui font-medium">
            {t("customMcp.versions")} ({versions.data?.length ?? 0})
          </summary>
          {versions.data && versions.data.length > 0 ? (
            <ul className="mt-2 flex flex-col divide-y divide-border rounded-md border border-border">
              {versions.data.map((v) => {
                const isActive = c.active_version === v.version;
                const isOlder =
                  Boolean(c.active_version) && v.version < (c.active_version ?? 0);
                const needsRisk = !v.risk_accepted_at;
                return (
                  <li
                    key={v.id}
                    className="flex flex-wrap items-center gap-2 px-2 py-1.5 text-ui"
                  >
                    <Badge tone={isActive ? "success" : "neutral"}>
                      {t("customMcp.versionBadge", { version: v.version })}
                    </Badge>
                    <Badge tone="neutral">
                      {t(`customMcp.runtimes.${v.runtime}`)}
                    </Badge>
                    <span className="min-w-0 flex-1 truncate font-mono text-meta text-fg-muted">
                      {v.source_kind === "git"
                        ? `${v.git_url ?? ""}${v.git_ref ? `@${v.git_ref}` : ""}`
                        : `${v.archive_format ?? "archive"} ${(v.archive_sha256 ?? "").slice(0, 10)}`}
                      {" · "}
                      {v.start_command} {(v.start_args ?? []).join(" ")}
                    </span>
                    {isActive ? (
                      <Badge tone="success">{t("customMcp.active")}</Badge>
                    ) : needsRisk ? (
                      pendingRiskVer === v.version ? (
                        <div className="flex items-center gap-2">
                          <Button
                            size="sm"
                            variant="primary"
                            loading={activateVer.isPending}
                            onClick={() =>
                              activateVer.mutate(
                                {
                                  connectorId: c.id,
                                  version: v.version,
                                  acceptRisk: true,
                                },
                                {
                                  onSuccess: () => {
                                    setPendingRiskVer(null);
                                    toast(
                                      t("customMcp.switchedToast", {
                                        version: v.version,
                                      }),
                                    );
                                  },
                                  onError: fail,
                                },
                              )
                            }
                          >
                            {t("customMcp.acceptAndStart")}
                          </Button>
                        </div>
                      ) : (
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => setPendingRiskVer(v.version)}
                        >
                          {t("customMcp.acceptAndStart")}
                        </Button>
                      )
                    ) : (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={isOlder ? <RotateCcw className="size-3.5" /> : undefined}
                        loading={activateVer.isPending}
                        onClick={() =>
                          activateVer.mutate(
                            { connectorId: c.id, version: v.version },
                            {
                              onSuccess: () =>
                                toast(
                                  t("customMcp.switchedToast", {
                                    version: v.version,
                                  }),
                                ),
                              onError: fail,
                            },
                          )
                        }
                      >
                        {isOlder
                          ? t("customMcp.rollbackTo", { version: v.version })
                          : t("customMcp.switchTo", { version: v.version })}
                      </Button>
                    )}
                  </li>
                );
              })}
            </ul>
          ) : (
            <p className="mt-1 text-meta text-fg-muted">
              {t("customMcp.noVersions")}
            </p>
          )}
        </details>
      ) : null}
      {c.custom_project ? (
        <details>
          <summary className="cursor-pointer text-ui font-medium">
            {t("customMcp.buildOutput")}
          </summary>
          {c.stdio_build_output && c.stdio_build_output.length > 0 ? (
            <pre className="mt-2 max-h-48 overflow-auto rounded-md border border-border bg-surface-raised p-2 font-mono text-meta">
              {c.stdio_build_output.join("\n")}
            </pre>
          ) : (
            <p className="mt-1 text-meta text-fg-muted">
              {t("customMcp.noBuildOutput")}
            </p>
          )}
        </details>
      ) : null}
      {c.kind === "stdio" ? (
        <details>
          <summary className="cursor-pointer text-ui font-medium">
            {t("stdio.logs")}
          </summary>
          {c.stdio_stderr && c.stdio_stderr.length > 0 ? (
            <pre className="mt-2 max-h-48 overflow-auto rounded-md border border-border bg-surface-raised p-2 font-mono text-meta">
              {c.stdio_stderr.join("\n")}
            </pre>
          ) : (
            <p className="mt-1 text-meta text-fg-muted">
              {t("stdio.noLogs")}
            </p>
          )}
        </details>
      ) : null}
    </li>
  );
}

function DeleteDialog({ c, onClose }: { c: Connector; onClose: () => void }) {
  const { t } = useTranslation("workshop");
  const del = useDeleteConnector();
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={t("connectors.deleteTitle", { name: c.title })}
      closeLabel={t("close")}
      footer={
        <Button
          variant="danger"
          loading={del.isPending}
          onClick={() =>
            del.mutate(c.id, {
              onSuccess: onClose,
              onError: (e) => toast(e.message, { tone: "danger" }),
            })
          }
        >
          {t("connectors.delete")}
        </Button>
      }
    >
      <p>{t("connectors.deleteBody")}</p>
    </Dialog>
  );
}
