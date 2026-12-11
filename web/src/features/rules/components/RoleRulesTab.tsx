// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Pencil, RotateCcw } from "lucide-react";
import { Badge, Button, Dialog, Markdown, Skeleton, Textarea, toast } from "@/shared/ui";
import { useRoleRules, useSaveRoleRules, type RoleRule } from "../api";
import { MaxLen } from "../model";

/** Per-role rules list & admin editor (COLONY_FEATURE_FOCUS). */
export function RoleRulesTab({ admin }: { admin: boolean }) {
  const { t } = useTranslation("rules");
  const { data, isPending } = useRoleRules(true);
  const save = useSaveRoleRules();
  const [editing, setEditing] = useState<RoleRule | null>(null);
  const [draft, setDraft] = useState("");

  if (isPending) return <Skeleton className="h-40 w-full" />;

  const roles = data?.roles ?? [];

  function openEdit(r: RoleRule) {
    setEditing(r);
    setDraft(r.version > 0 ? r.text : r.default_text);
  }

  function submit() {
    if (!editing) return;
    save.mutate(
      { role: editing.role, text: draft },
      {
        onSuccess: (res) => {
          toast(t("roleRules.saved", { role: t(`roleRules.names.${res.role}`), version: res.version }));
          setEditing(null);
        },
        onError: (err) => toast(err instanceof Error ? err.message : String(err), { tone: "danger" }),
      },
    );
  }

  return (
    <div className="mx-auto flex max-w-4xl flex-col gap-3">
      <p className="text-meta text-fg-subtle">{t("roleRules.intro")}</p>
      {roles.map((r) => {
        const models = Object.entries(r.suggested_models ?? {});
        return (
          <section key={r.role} className="rounded-lg border border-border bg-surface p-3">
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-sm font-semibold">{t(`roleRules.names.${r.role}`)}</h2>
                <Badge tone="neutral">{r.run_mode}</Badge>
                <Badge tone="info">{t(`roleRules.git.${r.git_right}`, { defaultValue: r.git_right })}</Badge>
                <span className="text-meta text-fg-subtle">
                  {r.version > 0 ? t("version", { version: r.version }) : t("roleRules.defaultVersion")}
                </span>
              </div>
              {admin ? (
                <Button size="sm" icon={<Pencil className="size-3.5" />} onClick={() => openEdit(r)}>
                  {t("edit")}
                </Button>
              ) : null}
            </div>
            {models.length > 0 ? (
              <p className="mb-1 text-meta text-fg-muted">
                {t("roleRules.models")}: {models.map(([k, v]) => `${k}=${v}`).join(" · ")}
              </p>
            ) : null}
            {r.allowed_tools && r.allowed_tools.length > 0 ? (
              <p className="mb-2 text-meta text-fg-subtle">
                {t("roleRules.tools")}: <span className="font-mono">{r.allowed_tools.join(", ")}</span>
              </p>
            ) : null}
            <div className="rounded-md bg-surface-sunken p-2.5 text-sm">
              <Markdown text={r.text || r.default_text} copyLabel={t("copy")} copiedLabel={t("copied")} />
            </div>
          </section>
        );
      })}
      <Dialog
        open={editing !== null}
        onOpenChange={(o) => !o && setEditing(null)}
        title={editing ? t("roleRules.editTitle", { role: t(`roleRules.names.${editing.role}`) }) : ""}
        size="lg"
        closeLabel={t("close")}
        footer={
          <>
            {editing && draft !== editing.default_text ? (
              <Button size="sm" variant="ghost" icon={<RotateCcw className="size-3.5" />} onClick={() => setDraft(editing.default_text)}>
                {t("roleRules.resetDefault")}
              </Button>
            ) : null}
            <div className="flex-1" />
            <Button onClick={() => setEditing(null)}>{t("cancel")}</Button>
            <Button variant="primary" loading={save.isPending} disabled={draft.length > MaxLen} onClick={submit}>
              {t("save")}
            </Button>
          </>
        }
      >
        {editing ? (
          <div className="flex flex-col gap-2">
            <Textarea
              rows={10}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              aria-label={t("roleRules.editTitle", { role: t(`roleRules.names.${editing.role}`) })}
            />
            <p className={draft.length > MaxLen ? "text-meta text-danger" : "text-meta text-fg-subtle"}>
              {t("count", { n: draft.length, max: MaxLen })}
            </p>
          </div>
        ) : null}
      </Dialog>
    </div>
  );
}
