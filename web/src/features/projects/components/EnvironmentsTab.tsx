// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Pencil, Plus, Rocket, Server, Trash2 } from "lucide-react";
import { useHosts } from "@/features/hosts";
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  EmptyState,
  IconButton,
  Input,
  Notice,
  Select,
  Skeleton,
} from "@/shared/ui";
import {
  useDeleteEnvironment,
  useEnvironments,
  useSaveEnvironment,
  type Environment,
  type EnvironmentInput,
} from "../api";
import {
  approvals,
  environmentKinds,
  parseSecretNames,
  validName,
} from "../model";
import { DeployDialog, DeployHistory } from "./DeploySection";

/** Környezetek: where a project can be deployed (docs/27 13); admins edit them. */
export function EnvironmentsTab({
  projectId,
  canEdit,
  defaultRef = "main",
  archived = false,
}: {
  projectId: string;
  canEdit: boolean;
  defaultRef?: string;
  archived?: boolean;
}) {
  const { t } = useTranslation("projects");
  const list = useEnvironments(projectId);
  const hosts = useHosts();
  const remove = useDeleteEnvironment(projectId);
  const [form, setForm] = useState<Environment | "new" | null>(null);
  const [deployEnv, setDeployEnv] = useState<Environment | null>(null);
  const hostName = (id?: string | null) =>
    id ? (hosts.data?.find((h) => h.id === id)?.name ?? "…") : null;

  if (list.isPending) return <Skeleton className="h-24 w-full" />;
  if (list.isError)
    return (
      <Notice tone="danger">
        {t("failed", { detail: list.error.message })}
      </Notice>
    );
  return (
    <div className="flex flex-col gap-3">
      {canEdit ? (
        <Button
          size="sm"
          className="self-end"
          icon={<Plus className="size-4" />}
          onClick={() => setForm("new")}
        >
          {t("env.new")}
        </Button>
      ) : null}
      {list.data.length === 0 ? (
        <EmptyState
          icon={<Server className="size-8" />}
          title={t("env.empty")}
        />
      ) : null}
      {list.data.map((e) => (
        <article
          key={e.id}
          aria-label={e.name}
          className="rounded-lg border border-border bg-surface p-3"
        >
          <header className="flex flex-wrap items-center gap-2">
            <span className="font-mono font-semibold">{e.name}</span>
            <Badge tone="neutral">{t(`env.kinds.${e.kind}`)}</Badge>
            {e.production ? (
              <Badge tone="danger">{t("env.productionBadge")}</Badge>
            ) : null}
            <span className="ml-auto flex items-center gap-1">
              {!archived && e.host_id ? (
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Rocket className="size-3.5" />}
                  onClick={() => setDeployEnv(e)}
                >
                  {t("env.deployAction")}
                </Button>
              ) : null}
              {canEdit ? (
                <>
                  <IconButton
                    label={t("edit")}
                    icon={<Pencil className="size-4" />}
                    onClick={() => setForm(e)}
                  />
                  <IconButton
                    label={t("delete")}
                    icon={<Trash2 className="size-4" />}
                    onClick={() => {
                      if (
                        window.confirm(t("env.deleteConfirm", { name: e.name }))
                      )
                        remove.mutate(e.id);
                    }}
                  />
                </>
              ) : null}
            </span>
          </header>
          <dl className="mt-2 grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1 text-ui">
            <Row label={t("env.approval")}>
              {t(`env.approvals.${e.approval}`)}
            </Row>
            {hostName(e.host_id) ? (
              <Row label={t("env.host")}>{hostName(e.host_id)}</Row>
            ) : null}
            {e.ref ? (
              <Row label={t("env.ref")}>
                {<span className="font-mono">{e.ref}</span>}
              </Row>
            ) : null}
            {e.url ? <Row label={t("env.url")}>{e.url}</Row> : null}
            {e.lease ? (
              <Row label={t("env.lease")}>
                {<span className="font-mono">{e.lease}</span>}
              </Row>
            ) : null}
            {e.ttl_minutes ? (
              <Row label={t("env.ttl")}>{e.ttl_minutes}</Row>
            ) : null}
            {e.secret_names.length ? (
              <Row label={t("env.secrets")}>
                {<span className="font-mono">{e.secret_names.join(", ")}</span>}
              </Row>
            ) : null}
          </dl>
        </article>
      ))}
      {remove.error ? (
        <Notice tone="danger">
          {t("failed", { detail: remove.error.message })}
        </Notice>
      ) : null}
      {form ? (
        <EnvironmentForm
          projectId={projectId}
          env={form === "new" ? undefined : form}
          onClose={() => setForm(null)}
        />
      ) : null}
      {deployEnv ? (
        <DeployDialog
          projectId={projectId}
          env={deployEnv}
          defaultRef={defaultRef}
          onClose={() => setDeployEnv(null)}
        />
      ) : null}
      <DeployHistory projectId={projectId} />
    </div>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-fg-muted">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </>
  );
}

function EnvironmentForm({
  projectId,
  env,
  onClose,
}: {
  projectId: string;
  env?: Environment;
  onClose: () => void;
}) {
  const { t } = useTranslation("projects");
  const hosts = useHosts();
  const save = useSaveEnvironment(projectId);
  const [d, setD] = useState<EnvironmentInput>(() => ({
    name: env?.name ?? "",
    kind: env?.kind ?? "preview",
    production: env?.production ?? false,
    host_id: env?.host_id ?? null,
    ref: env?.ref ?? "",
    url: env?.url ?? "",
    approval: env?.approval ?? "always",
    lease: env?.lease ?? "",
    ttl_minutes: env?.ttl_minutes ?? 0,
  }));
  const [secrets, setSecrets] = useState(env?.secret_names.join(", ") ?? "");
  const set = (patch: Partial<EnvironmentInput>) =>
    setD((old) => ({ ...old, ...patch }));
  const parsed = parseSecretNames(secrets);
  const nameBad = d.name !== "" && !validName(d.name);
  const ok =
    validName(d.name) &&
    parsed.invalid.length === 0 &&
    (d.ttl_minutes ?? 0) >= 0;

  const field = (label: string, control: ReactNode, hint?: string) => (
    <label className="flex flex-col gap-1 text-ui">
      <span className="font-semibold">{label}</span>
      {control}
      {hint ? <span className="text-meta text-fg-subtle">{hint}</span> : null}
    </label>
  );

  return (
    <Dialog
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="lg"
      title={env ? t("env.editTitle") : t("env.new")}
      closeLabel={t("close")}
      footer={
        <>
          <Button onClick={onClose}>{t("cancel")}</Button>
          <Button
            variant="primary"
            loading={save.isPending}
            disabled={!ok}
            onClick={() =>
              save.mutate(
                { envId: env?.id, body: { ...d, secret_names: parsed.names } },
                { onSuccess: onClose },
              )
            }
          >
            {t("save")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {save.error ? (
          <Notice tone="danger">
            {t("failed", { detail: save.error.message })}
          </Notice>
        ) : null}
        {field(
          t("env.name"),
          <Input
            value={d.name}
            aria-invalid={nameBad}
            onChange={(e) => set({ name: e.target.value })}
          />,
          nameBad ? t("form.nameInvalid") : undefined,
        )}
        {field(
          t("env.kind"),
          <Select
            value={d.kind}
            onChange={(e) =>
              set({ kind: e.target.value as EnvironmentInput["kind"] })
            }
          >
            {environmentKinds.map((k) => (
              <option key={k} value={k}>
                {t(`env.kinds.${k}`)}
              </option>
            ))}
          </Select>,
        )}
        <label className="flex items-center gap-2 text-ui">
          <Checkbox
            checked={d.production}
            onCheckedChange={(on) =>
              set({
                production: on === true,
                approval: on === true ? "human_only" : d.approval,
              })
            }
          />
          {t("env.production")}
        </label>
        {field(
          t("env.approval"),
          <Select
            value={d.approval}
            disabled={d.production}
            onChange={(e) =>
              set({ approval: e.target.value as EnvironmentInput["approval"] })
            }
          >
            {approvals.map((a) => (
              <option key={a} value={a}>
                {t(`env.approvals.${a}`)}
              </option>
            ))}
          </Select>,
        )}
        {field(
          t("env.host"),
          <Select
            value={d.host_id ?? ""}
            onChange={(e) => set({ host_id: e.target.value || null })}
          >
            <option value="">{t("env.noHost")}</option>
            {(hosts.data ?? [])
              .filter((h) => h.state === "approved")
              .map((h) => (
                <option key={h.id} value={h.id}>
                  {h.name}
                </option>
              ))}
          </Select>,
        )}
        {field(
          t("env.ref"),
          <Input
            className="font-mono"
            value={d.ref}
            onChange={(e) => set({ ref: e.target.value })}
          />,
        )}
        {field(
          t("env.url"),
          <Input
            value={d.url}
            onChange={(e) => set({ url: e.target.value })}
          />,
        )}
        {field(
          t("env.lease"),
          <Input
            className="font-mono"
            value={d.lease}
            onChange={(e) => set({ lease: e.target.value })}
          />,
        )}
        {field(
          t("env.ttl"),
          <Input
            type="number"
            min={0}
            value={d.ttl_minutes}
            onChange={(e) => set({ ttl_minutes: Number(e.target.value) || 0 })}
          />,
        )}
        {field(
          t("env.secrets"),
          <Input
            className="font-mono"
            value={secrets}
            aria-invalid={parsed.invalid.length > 0}
            onChange={(e) => setSecrets(e.target.value)}
          />,
          parsed.invalid.length
            ? t("env.secretsInvalid", { names: parsed.invalid.join(", ") })
            : t("env.secretsHint"),
        )}
      </div>
    </Dialog>
  );
}
