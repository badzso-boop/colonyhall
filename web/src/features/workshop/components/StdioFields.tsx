// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Plus, Trash2 } from "lucide-react";
import { useHosts } from "@/features/hosts";
import { useSession } from "@/features/identity";
import { Badge, Button, IconButton, Input, Select, Switch } from "@/shared/ui";

export interface EnvRow {
  key: string;
  value: string;
  secret: boolean;
}

export interface StdioState {
  hostId: string;
  command: string;
  argsText: string;
  envRows: EnvRow[];
  sandbox: boolean;
  networkText: string;
}

export function initialStdioState(c?: {
  host_id?: string;
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  sandbox?: boolean;
  network?: string[];
} | null): StdioState {
  const envRows: EnvRow[] = Object.entries(c?.env ?? {}).map(([key, value]) => ({
    key,
    value,
    secret: false,
  }));
  return {
    hostId: c?.host_id ?? "",
    command: c?.command ?? "",
    argsText: (c?.args ?? []).join("\n"),
    envRows,
    sandbox: c?.sandbox ?? true,
    networkText: (c?.network ?? []).join("\n"),
  };
}

export function stdioPayload(s: StdioState) {
  const args = s.argsText
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
  const network = s.networkText
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
  const env: Record<string, string> = {};
  const secretEnv: Record<string, string> = {};
  for (const row of s.envRows) {
    const k = row.key.trim();
    if (!k) continue;
    if (row.secret) {
      if (row.value !== "") secretEnv[k] = row.value;
    } else {
      env[k] = row.value;
    }
  }
  return {
    host_id: s.hostId,
    command: s.command.trim(),
    args,
    env,
    ...(Object.keys(secretEnv).length > 0 ? { secret_env: secretEnv } : {}),
    sandbox: s.sandbox,
    network,
  };
}

/** Local stdio MCP server fields shared by the wizard and edit dialog. */
export function StdioFields({
  value,
  onChange,
  existingSecretKeys,
  tried,
  secretsAvailable,
}: {
  value: StdioState;
  onChange: (next: StdioState) => void;
  existingSecretKeys?: string[];
  tried: boolean;
  secretsAvailable: boolean;
}) {
  const { t } = useTranslation("workshop");
  const session = useSession();
  const hosts = useHosts();
  const meId = session.data?.actor.id;
  // Only machines owned by the current person may host their local stdio servers.
  const ownedHosts = (hosts.data ?? []).filter(
    (h) => h.state === "approved" && h.owner_id === meId,
  );
  const updateRow = (idx: number, patch: Partial<EnvRow>) => {
    const next = value.envRows.map((r, i) =>
      i === idx ? { ...r, ...patch } : r,
    );
    onChange({ ...value, envRows: next });
  };
  const removeRow = (idx: number) =>
    onChange({
      ...value,
      envRows: value.envRows.filter((_, i) => i !== idx),
    });
  const addRow = () =>
    onChange({
      ...value,
      envRows: [...value.envRows, { key: "", value: "", secret: false }],
    });

  return (
    <div className="flex flex-col gap-3">
      <label className="flex flex-col gap-1 text-ui">
        <span className="font-medium">{t("stdio.host")}</span>
        <Select
          value={value.hostId}
          onChange={(e) => onChange({ ...value, hostId: e.target.value })}
        >
          <option value="">{t("stdio.hostPlaceholder")}</option>
          {ownedHosts.map((h) => (
            <option key={h.id} value={h.id}>
              {h.name}
            </option>
          ))}
        </Select>
        <span
          className={
            tried && !value.hostId
              ? "text-meta text-danger"
              : "text-meta text-fg-muted"
          }
        >
          {ownedHosts.length === 0 ? t("stdio.noOwnedHosts") : t("stdio.hostHint")}
        </span>
      </label>

      <label className="flex flex-col gap-1 text-ui">
        <span className="font-medium">{t("stdio.command")}</span>
        <Input
          value={value.command}
          maxLength={500}
          placeholder="npx"
          className="font-mono"
          onChange={(e) => onChange({ ...value, command: e.target.value })}
        />
        {tried && !value.command.trim() ? (
          <span className="text-meta text-danger">{t("stdio.commandBad")}</span>
        ) : null}
      </label>

      <label className="flex flex-col gap-1 text-ui">
        <span className="font-medium">{t("stdio.args")}</span>
        <textarea
          rows={3}
          value={value.argsText}
          placeholder={"-y\n@modelcontextprotocol/server-filesystem\n/path"}
          className="rounded-md border border-border bg-surface px-2.5 py-1.5 font-mono text-ui"
          onChange={(e) => onChange({ ...value, argsText: e.target.value })}
        />
        <span className="text-meta text-fg-muted">{t("stdio.argsHint")}</span>
      </label>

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
        {existingSecretKeys && existingSecretKeys.length > 0 ? (
          <div className="flex flex-wrap items-center gap-1.5 text-meta text-fg-muted">
            <span>{t("stdio.savedSecrets")}</span>
            {existingSecretKeys.map((k) => (
              <Badge key={k} tone="neutral">
                {k}
              </Badge>
            ))}
          </div>
        ) : null}
        {value.envRows.map((row, idx) => (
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
          checked={value.sandbox}
          onCheckedChange={(sandbox) => onChange({ ...value, sandbox })}
          aria-label={t("stdio.sandbox")}
        />
        <span className="flex flex-col">
          <span className="font-medium">{t("stdio.sandbox")}</span>
          <span className="text-meta text-fg-muted">
            {t("stdio.sandboxHint")}
          </span>
        </span>
      </label>

      {value.sandbox ? (
        <label className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("stdio.network")}</span>
          <textarea
            rows={2}
            value={value.networkText}
            placeholder="api.example.com:443"
            className="rounded-md border border-border bg-surface px-2.5 py-1.5 font-mono text-ui"
            onChange={(e) => onChange({ ...value, networkText: e.target.value })}
          />
          <span className="text-meta text-fg-muted">
            {t("stdio.networkHint")}
          </span>
        </label>
      ) : null}
    </div>
  );
}
