// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Plus, Trash2, Upload } from "lucide-react";
import { useHosts } from "@/features/hosts";
import { useSession } from "@/features/identity";
import {
  Button,
  Dialog,
  IconButton,
  Input,
  Notice,
  Select,
  Switch,
  toast,
} from "@/shared/ui";
import {
  useCreateConnector,
  useCreateConnectorVersion,
  useInspectConnectorArchive,
  type Connector,
  type ConnectorVersion,
  type InspectArchiveResponse,
} from "../api";
import { slugFrom, validSlug } from "../model";
import type { EnvRow } from "./StdioFields";

type SourceKind = "archive" | "git";
type Runtime = "node" | "python";

/** Dialog for creating a custom uploaded/Git MCP project connector or adding a new version. */
export function CustomMcpProjectDialog({
  connector,
  latestVersion,
  secretsAvailable,
  onClose,
}: {
  connector?: Connector | null;
  latestVersion?: ConnectorVersion | null;
  secretsAvailable: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation("workshop");
  const isNewConnector = !connector;
  const session = useSession();
  const hosts = useHosts();
  const inspect = useInspectConnectorArchive();
  const createConn = useCreateConnector();
  const createVer = useCreateConnectorVersion();

  const meId = session.data?.actor.id;
  const ownedHosts = (hosts.data ?? []).filter(
    (h) => h.state === "approved" && h.owner_id === meId && !h.report?.shared_hosted,
  );

  const [title, setTitle] = useState(connector?.title ?? "");
  const [slug, setSlug] = useState(connector?.slug ?? "");
  const [slugTouched, setSlugTouched] = useState(Boolean(connector));
  const [hostId, setHostId] = useState(connector?.host_id ?? "");
  const [sourceKind, setSourceKind] = useState<SourceKind>(
    latestVersion?.source_kind ?? "archive",
  );
  const [file, setFile] = useState<File | null>(null);
  const [inspected, setInspected] = useState<InspectArchiveResponse | null>(null);
  const [inspectError, setInspectError] = useState<string | null>(null);
  const [gitUrl, setGitUrl] = useState(latestVersion?.git_url ?? "");
  const [gitRef, setGitRef] = useState(latestVersion?.git_ref ?? "");
  const [runtime, setRuntime] = useState<Runtime>(latestVersion?.runtime ?? "node");
  const [installCmd, setInstallCmd] = useState(latestVersion?.install_command ?? "");
  const [buildCmd, setBuildCmd] = useState(latestVersion?.build_command ?? "");
  const [startCmd, setStartCmd] = useState(latestVersion?.start_command ?? "node");
  const [startArgsText, setStartArgsText] = useState(
    (latestVersion?.start_args ?? []).join("\n"),
  );
  const [envRows, setEnvRows] = useState<EnvRow[]>([]);
  const [sandbox, setSandbox] = useState(connector?.sandbox ?? true);
  const [networkText, setNetworkText] = useState((connector?.network ?? []).join("\n"));
  const [acceptRisk, setAcceptRisk] = useState(false);
  const [tried, setTried] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const shownSlug = slugTouched ? slug : slugFrom(title);
  const titleOK = !isNewConnector || (title.trim().length > 0 && title.length <= 80);
  const slugOK = !isNewConnector || validSlug(shownSlug);
  const hostOK = !isNewConnector || Boolean(hostId);
  const sourceOK =
    sourceKind === "archive"
      ? Boolean(file) && !inspectError
      : gitUrl.trim().length > 0;
  const startOK = startCmd.trim().length > 0;
  const canSubmit = titleOK && slugOK && hostOK && sourceOK && startOK && acceptRisk;

  const onFilePick = (picked: File | null) => {
    setFile(picked);
    setInspected(null);
    setInspectError(null);
    if (!picked) return;
    inspect.mutate(picked, {
      onSuccess: (res) => {
        setInspected(res);
        if (res.runtime) setRuntime(res.runtime);
        if (res.install_command !== undefined) setInstallCmd(res.install_command);
        if (res.build_command !== undefined) setBuildCmd(res.build_command);
        if (res.start_command) setStartCmd(res.start_command);
        if (res.start_args) setStartArgsText(res.start_args.join("\n"));
      },
      onError: (err) => setInspectError(err.message),
    });
  };

  const updateRow = (idx: number, patch: Partial<EnvRow>) =>
    setEnvRows((rows) => rows.map((r, i) => (i === idx ? { ...r, ...patch } : r)));
  const removeRow = (idx: number) =>
    setEnvRows((rows) => rows.filter((_, i) => i !== idx));
  const addRow = () =>
    setEnvRows((rows) => [...rows, { key: "", value: "", secret: false }]);

  const handleSubmit = async () => {
    setTried(true);
    setSubmitError(null);
    if (!canSubmit) return;
    setSubmitting(true);
    try {
      let connectorId = connector?.id ?? "";
      if (isNewConnector) {
        const env: Record<string, string> = {};
        const secretEnv: Record<string, string> = {};
        for (const row of envRows) {
          const k = row.key.trim();
          if (!k) continue;
          if (row.secret) {
            if (row.value !== "") secretEnv[k] = row.value;
          } else {
            env[k] = row.value;
          }
        }
        const network = networkText
          .split("\n")
          .map((l) => l.trim())
          .filter(Boolean);
        const created = await createConn.mutateAsync({
          slug: shownSlug,
          title: title.trim(),
          kind: "stdio",
          auth: "none",
          host_id: hostId,
          custom_project: true,
          env,
          ...(Object.keys(secretEnv).length > 0 ? { secret_env: secretEnv } : {}),
          sandbox,
          network,
        });
        connectorId = created.id;
      }

      const startArgs = startArgsText
        .split("\n")
        .map((l) => l.trim())
        .filter(Boolean);
      const ver = await createVer.mutateAsync({
        connectorId,
        sourceKind,
        file,
        gitUrl: gitUrl.trim(),
        gitRef: gitRef.trim(),
        runtime,
        installCommand: installCmd.trim(),
        buildCommand: buildCmd.trim(),
        startCommand: startCmd.trim(),
        startArgs,
        acceptRisk: true,
      });
      toast(t("customMcp.createdToast", { version: ver.version }));
      onClose();
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={
        isNewConnector
          ? t("customMcp.newTitle")
          : t("customMcp.newVersionTitle", { name: connector.title })
      }
      closeLabel={t("close")}
      size="lg"
      footer={
        <Button
          variant="primary"
          icon={<Upload className="size-4" />}
          loading={submitting}
          disabled={inspect.isPending}
          onClick={() => void handleSubmit()}
        >
          {isNewConnector ? t("customMcp.createAndStart") : t("customMcp.uploadVersion")}
        </Button>
      }
    >
      <div className="flex flex-col gap-3">
        {isNewConnector ? (
          <>
            <label className="flex flex-col gap-1 text-ui">
              <span className="font-medium">{t("connectors.title")}</span>
              <Input
                value={title}
                maxLength={80}
                placeholder="My MCP Server"
                onChange={(e) => setTitle(e.target.value)}
              />
            </label>
            <label className="flex flex-col gap-1 text-ui">
              <span className="font-medium">{t("connectors.slug")}</span>
              <Input
                value={shownSlug}
                maxLength={16}
                className="font-mono"
                onChange={(e) => {
                  setSlugTouched(true);
                  setSlug(e.target.value);
                }}
              />
              {tried && !slugOK ? (
                <span className="text-meta text-danger">{t("connectors.slugBad")}</span>
              ) : null}
            </label>
            <label className="flex flex-col gap-1 text-ui">
              <span className="font-medium">{t("stdio.host")}</span>
              <Select value={hostId} onChange={(e) => setHostId(e.target.value)}>
                <option value="">{t("stdio.hostPlaceholder")}</option>
                {ownedHosts.map((h) => (
                  <option key={h.id} value={h.id}>
                    {h.name}
                  </option>
                ))}
              </Select>
              <span
                className={
                  tried && !hostOK
                    ? "text-meta text-danger"
                    : "text-meta text-fg-muted"
                }
              >
                {ownedHosts.length === 0
                  ? t("stdio.noOwnedHosts")
                  : t("customMcp.hostHint")}
              </span>
            </label>
          </>
        ) : null}

        <div className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("customMcp.source")}</span>
          <div className="flex gap-2">
            <Button
              type="button"
              size="sm"
              variant={sourceKind === "archive" ? "primary" : "ghost"}
              onClick={() => setSourceKind("archive")}
            >
              {t("customMcp.sourceArchive")}
            </Button>
            <Button
              type="button"
              size="sm"
              variant={sourceKind === "git" ? "primary" : "ghost"}
              onClick={() => setSourceKind("git")}
            >
              {t("customMcp.sourceGit")}
            </Button>
          </div>
        </div>

        {sourceKind === "archive" ? (
          <label className="flex flex-col gap-1 text-ui">
            <span className="font-medium">{t("customMcp.archiveFile")}</span>
            <input
              type="file"
              accept=".zip,.tar.gz,.tgz"
              aria-label={t("customMcp.archiveFile")}
              className="text-ui"
              onChange={(e) => onFilePick(e.target.files?.[0] ?? null)}
            />
            <span className="text-meta text-fg-muted">
              {t("customMcp.archiveHint")}
            </span>
            {inspect.isPending ? (
              <span className="text-meta text-fg-muted">
                {t("customMcp.inspecting")}
              </span>
            ) : null}
            {inspected ? (
              <Notice tone="info">
                {t("customMcp.inspected", { files: inspected.file_count })}
              </Notice>
            ) : null}
            {inspectError ? <Notice tone="danger">{inspectError}</Notice> : null}
          </label>
        ) : (
          <>
            <label className="flex flex-col gap-1 text-ui">
              <span className="font-medium">{t("customMcp.gitUrl")}</span>
              <Input
                value={gitUrl}
                maxLength={500}
                placeholder={t("customMcp.gitUrlPlaceholder")}
                className="font-mono"
                onChange={(e) => setGitUrl(e.target.value)}
              />
              <span className="text-meta text-fg-muted">{t("customMcp.gitHint")}</span>
            </label>
            <label className="flex flex-col gap-1 text-ui">
              <span className="font-medium">{t("customMcp.gitRef")}</span>
              <Input
                value={gitRef}
                maxLength={200}
                placeholder="main"
                className="font-mono"
                onChange={(e) => setGitRef(e.target.value)}
              />
            </label>
          </>
        )}

        <label className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("customMcp.runtime")}</span>
          <Select
            value={runtime}
            onChange={(e) => setRuntime(e.target.value as Runtime)}
          >
            <option value="node">{t("customMcp.runtimes.node")}</option>
            <option value="python">{t("customMcp.runtimes.python")}</option>
          </Select>
        </label>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1 text-ui">
            <span className="font-medium">{t("customMcp.installCommand")}</span>
            <Input
              value={installCmd}
              maxLength={1000}
              placeholder={t("customMcp.installPlaceholder")}
              className="font-mono"
              onChange={(e) => setInstallCmd(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1 text-ui">
            <span className="font-medium">{t("customMcp.buildCommand")}</span>
            <Input
              value={buildCmd}
              maxLength={1000}
              placeholder={t("customMcp.buildPlaceholder")}
              className="font-mono"
              onChange={(e) => setBuildCmd(e.target.value)}
            />
          </label>
        </div>

        <label className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("customMcp.startCommand")}</span>
          <Input
            value={startCmd}
            maxLength={500}
            placeholder={t("customMcp.startPlaceholder")}
            className="font-mono"
            onChange={(e) => setStartCmd(e.target.value)}
          />
          {tried && !startOK ? (
            <span className="text-meta text-danger">{t("stdio.commandBad")}</span>
          ) : null}
        </label>

        <label className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("customMcp.startArgs")}</span>
          <textarea
            rows={2}
            value={startArgsText}
            placeholder={t("customMcp.startArgsPlaceholder")}
            className="rounded-md border border-border bg-surface px-2.5 py-1.5 font-mono text-ui"
            onChange={(e) => setStartArgsText(e.target.value)}
          />
        </label>

        {isNewConnector ? (
          <>
            <div className="flex flex-col gap-2">
              <div className="flex items-center justify-between">
                <span className="text-ui font-medium">{t("stdio.env")}</span>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  icon={<Plus className="size-3.5" />}
                  onClick={addRow}
                >
                  {t("stdio.addEnv")}
                </Button>
              </div>
              {envRows.map((row, idx) => (
                <div key={idx} className="flex flex-wrap items-center gap-2">
                  <Input
                    aria-label={t("stdio.envKey")}
                    placeholder="KEY"
                    value={row.key}
                    className="min-w-28 flex-1 font-mono"
                    onChange={(e) => updateRow(idx, { key: e.target.value })}
                  />
                  <Input
                    aria-label={t("stdio.envValue")}
                    type={row.secret ? "password" : "text"}
                    autoComplete="new-password"
                    placeholder={t("stdio.envValue")}
                    value={row.value}
                    className="min-w-36 flex-1 font-mono"
                    onChange={(e) => updateRow(idx, { value: e.target.value })}
                  />
                  <label className="flex items-center gap-1 text-meta text-fg-muted">
                    <input
                      type="checkbox"
                      checked={row.secret}
                      disabled={!secretsAvailable}
                      onChange={(e) => updateRow(idx, { secret: e.target.checked })}
                    />
                    {t("stdio.envSecret")}
                  </label>
                  <IconButton
                    label={t("stdio.removeEnv")}
                    icon={<Trash2 className="size-4" />}
                    onClick={() => removeRow(idx)}
                  />
                </div>
              ))}
            </div>

            <label className="flex items-start gap-3 text-ui">
              <Switch
                checked={sandbox}
                onCheckedChange={setSandbox}
                aria-label={t("stdio.sandbox")}
              />
              <span className="flex flex-col">
                <span className="font-medium">{t("stdio.sandbox")}</span>
                <span className="text-meta text-fg-muted">
                  {t("stdio.sandboxHint")}
                </span>
              </span>
            </label>

            {sandbox ? (
              <label className="flex flex-col gap-1 text-ui">
                <span className="font-medium">{t("stdio.network")}</span>
                <textarea
                  rows={2}
                  value={networkText}
                  placeholder="api.example.com:443"
                  className="rounded-md border border-border bg-surface px-2.5 py-1.5 font-mono text-ui"
                  onChange={(e) => setNetworkText(e.target.value)}
                />
                <span className="text-meta text-fg-muted">
                  {t("stdio.networkHint")}
                </span>
              </label>
            ) : null}
          </>
        ) : null}

        <Notice tone="warning">
          <div className="flex flex-col gap-2">
            <strong className="font-semibold">{t("customMcp.riskTitle")}</strong>
            <p>{t("customMcp.riskBody")}</p>
            <label className="flex items-start gap-2 text-ui">
              <input
                type="checkbox"
                checked={acceptRisk}
                onChange={(e) => setAcceptRisk(e.target.checked)}
              />
              <span>{t("customMcp.riskCheckbox")}</span>
            </label>
            {tried && !acceptRisk ? (
              <span className="text-meta text-danger">
                {t("customMcp.riskRequired")}
              </span>
            ) : null}
          </div>
        </Notice>

        {submitError ? <Notice tone="danger">{submitError}</Notice> : null}
      </div>
    </Dialog>
  );
}
