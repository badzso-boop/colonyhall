// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Plus, Trash2 } from "lucide-react";
import { useChannels } from "@/features/conversation";
import {
  Button,
  Checkbox,
  Dialog,
  IconButton,
  Input,
  Notice,
  Select,
  Textarea,
} from "@/shared/ui";
import type { CreateProject, Project } from "../api";
import {
  cleanCommands,
  commandNames,
  projectTypes,
  providers,
  testFormats,
  testLevels,
  validName,
} from "../model";

type Draft = Required<Omit<CreateProject, "channel_id">> & {
  channel_id: string;
};

function draftOf(p?: Project): Draft {
  return {
    name: p?.name ?? "",
    description: p?.description ?? "",
    types: p?.types ?? [],
    commands: p?.commands ?? {},
    test_commands: p?.test_commands ?? [],
    channel_id: p?.channel_id ?? "",
    repos: p?.repos ?? [],
    merge_style: p?.merge_style ?? "merge",
  };
}

/** What the form sends: the commands without empty ones, and the repositories with a URL. */
export function requestOf(d: Draft): CreateProject {
  return {
    ...d,
    name: d.name.trim(),
    commands: cleanCommands(d.commands),
    test_commands: d.test_commands.filter((c) => c.command.trim() !== ""),
    repos: d.repos
      .filter((r) => r.url.trim() !== "")
      .map((r) => ({
        ...r,
        url: r.url.trim(),
        default_branch: r.default_branch?.trim() || "main",
      })),
    channel_id: d.channel_id || null,
  };
}

function Field({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: ReactNode;
}) {
  return (
    <label className="flex flex-col gap-1 text-ui">
      <span className="font-semibold">{label}</span>
      {children}
      {hint ? <span className="text-meta text-fg-subtle">{hint}</span> : null}
    </label>
  );
}

/** The create and edit form of a project (admins only); the name is set once. */
export function ProjectForm({
  project,
  open,
  onOpenChange,
  onSubmit,
  busy,
  error,
}: {
  project?: Project;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSubmit: (body: CreateProject) => void;
  busy: boolean;
  error?: string;
}) {
  const { t } = useTranslation("projects");
  const channels = useChannels();
  const [d, setD] = useState(() => draftOf(project));
  const set = (patch: Partial<Draft>) => setD((old) => ({ ...old, ...patch }));
  const editing = project !== undefined;
  const nameBad = !editing && d.name !== "" && !validName(d.name.trim());
  const publicChannels = (channels.data ?? []).filter(
    (c) => c.kind !== "dm" && !c.archived_at,
  );

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={editing ? t("form.editTitle") : t("form.createTitle")}
      closeLabel={t("close")}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t("cancel")}</Button>
          <Button
            variant="primary"
            loading={busy}
            disabled={!validName(d.name.trim())}
            onClick={() => onSubmit(requestOf(d))}
          >
            {t("save")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        {error ? <Notice tone="danger">{error}</Notice> : null}
        <Field
          label={t("form.name")}
          hint={nameBad ? undefined : t("form.nameHint")}
        >
          <Input
            value={d.name}
            disabled={editing}
            aria-invalid={nameBad}
            onChange={(e) => set({ name: e.target.value })}
          />
          {nameBad ? (
            <span className="text-meta text-danger">
              {t("form.nameInvalid")}
            </span>
          ) : null}
        </Field>
        <Field label={t("form.description")}>
          <Textarea
            value={d.description}
            onChange={(e) => set({ description: e.target.value })}
          />
        </Field>
        <fieldset className="flex flex-col gap-1 text-ui">
          <legend className="mb-1 font-semibold">{t("form.types")}</legend>
          <div className="flex flex-wrap gap-3">
            {projectTypes.map((ty) => (
              <label key={ty} className="flex items-center gap-1.5">
                <Checkbox
                  checked={d.types.includes(ty)}
                  onCheckedChange={(on) =>
                    set({
                      types:
                        on === true
                          ? [...d.types, ty]
                          : d.types.filter((x) => x !== ty),
                    })
                  }
                />
                {ty}
              </label>
            ))}
          </div>
        </fieldset>
        <Field label={t("form.channel")}>
          <Select
            value={d.channel_id}
            onChange={(e) => set({ channel_id: e.target.value })}
          >
            <option value="">{t("form.noChannel")}</option>
            {publicChannels.map((c) => (
              <option key={c.id} value={c.id}>
                #{c.name}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t("form.mergeStyle")}>
          <Select
            value={d.merge_style}
            onChange={(e) =>
              set({ merge_style: e.target.value as Draft["merge_style"] })
            }
          >
            <option value="merge">{t("form.mergeStyles.merge")}</option>
            <option value="squash">{t("form.mergeStyles.squash")}</option>
          </Select>
        </Field>
        <fieldset className="flex flex-col gap-2 text-ui">
          <legend className="mb-1 font-semibold">{t("form.commands")}</legend>
          {commandNames.map((name) => (
            <label
              key={name}
              className="grid grid-cols-[6rem_1fr] items-center gap-2"
            >
              <span className="font-mono text-meta">{name}</span>
              <Input
                className="font-mono"
                value={d.commands[name] ?? ""}
                onChange={(e) =>
                  set({ commands: { ...d.commands, [name]: e.target.value } })
                }
              />
            </label>
          ))}
        </fieldset>
        <fieldset className="flex flex-col gap-2 text-ui">
          <legend className="mb-1 font-semibold">
            {t("form.testCommands")}
          </legend>
          {d.test_commands.map((c, i) => {
            const put = (patch: Partial<typeof c>) =>
              set({
                test_commands: d.test_commands.map((x, j) =>
                  j === i ? { ...x, ...patch } : x,
                ),
              });
            return (
              <div key={i} className="flex items-center gap-2">
                <Select
                  aria-label={t("form.level")}
                  className="w-24"
                  value={c.level}
                  onChange={(e) =>
                    put({ level: e.target.value as typeof c.level })
                  }
                >
                  {testLevels.map((l) => (
                    <option key={l}>{l}</option>
                  ))}
                </Select>
                <Input
                  aria-label={t("form.command")}
                  className="font-mono"
                  value={c.command}
                  onChange={(e) => put({ command: e.target.value })}
                />
                <Select
                  aria-label={t("form.format")}
                  className="w-32"
                  value={c.format}
                  onChange={(e) =>
                    put({ format: e.target.value as typeof c.format })
                  }
                >
                  {testFormats.map((f) => (
                    <option key={f}>{f}</option>
                  ))}
                </Select>
                <IconButton
                  label={t("form.removeTestCommand")}
                  icon={<Trash2 className="size-4" />}
                  onClick={() =>
                    set({
                      test_commands: d.test_commands.filter((_, j) => j !== i),
                    })
                  }
                />
              </div>
            );
          })}
          <Button
            size="sm"
            variant="ghost"
            className="self-start"
            icon={<Plus className="size-4" />}
            onClick={() =>
              set({
                test_commands: [
                  ...d.test_commands,
                  { level: "unit", command: "", format: "raw" },
                ],
              })
            }
          >
            {t("form.addTestCommand")}
          </Button>
        </fieldset>
        <fieldset className="flex flex-col gap-2 text-ui">
          <legend className="mb-1 font-semibold">{t("form.repos")}</legend>
          {d.repos.map((r, i) => {
            const put = (patch: Partial<typeof r>) =>
              set({
                repos: d.repos.map((x, j) =>
                  j === i ? { ...x, ...patch } : x,
                ),
              });
            return (
              <div key={i} className="flex items-center gap-2">
                <Input
                  aria-label={t("form.url")}
                  placeholder="https://…"
                  value={r.url}
                  onChange={(e) => put({ url: e.target.value })}
                />
                <Input
                  aria-label={t("form.branch")}
                  className="w-28"
                  placeholder="main"
                  value={r.default_branch ?? ""}
                  onChange={(e) => put({ default_branch: e.target.value })}
                />
                <Select
                  aria-label={t("form.provider")}
                  className="w-24"
                  value={r.provider}
                  onChange={(e) =>
                    put({ provider: e.target.value as typeof r.provider })
                  }
                >
                  {providers.map((p) => (
                    <option key={p}>{p}</option>
                  ))}
                </Select>
                <IconButton
                  label={t("form.removeRepo")}
                  icon={<Trash2 className="size-4" />}
                  onClick={() =>
                    set({ repos: d.repos.filter((_, j) => j !== i) })
                  }
                />
              </div>
            );
          })}
          <Button
            size="sm"
            variant="ghost"
            className="self-start"
            icon={<Plus className="size-4" />}
            onClick={() =>
              set({
                repos: [
                  ...d.repos,
                  { url: "", default_branch: "main", provider: "gitea" },
                ],
              })
            }
          >
            {t("form.addRepo")}
          </Button>
        </fieldset>
      </div>
    </Dialog>
  );
}
