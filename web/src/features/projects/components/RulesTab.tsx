// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { BookText, History, Pencil, Plus, Trash2 } from "lucide-react";
import { useActors } from "@/features/identity";
import { ApiError } from "@/shared/api";
import { localeOf } from "@/shared/i18n";
import { fullTime, relativeTime } from "@/shared/lib";
import {
  Badge,
  Button,
  DiffView,
  EmptyState,
  IconButton,
  Input,
  Markdown,
  Notice,
  Skeleton,
  Switch,
  Textarea,
} from "@/shared/ui";
import {
  useRules,
  useRulesVersions,
  useSaveRules,
  type RulesSection,
  type RulesVersion,
} from "../api";
import { RulesProposals } from "./RulesProposals";
import {
  recommendedSections,
  rulesText,
  sectionKey,
  sectionsProblem,
} from "../model";

/** A section being edited; a recommended section keeps its key, a custom one takes it from the title. */
type DraftSection = RulesSection & { fixed: boolean };

const isRecommended = (key: string) =>
  (recommendedSections as readonly string[]).includes(key);

/** Szabályok: the latest rules, the editor (admins) and the version history with diffs. */
export function RulesTab({
  projectId,
  projectName,
  canEdit,
}: {
  projectId: string;
  projectName: string;
  canEdit: boolean;
}) {
  const { t } = useTranslation("projects");
  const rules = useRules(projectId);
  const [editing, setEditing] = useState(false);
  const [history, setHistory] = useState(false);

  if (rules.isPending) return <Skeleton className="h-32 w-full" />;
  if (rules.isError)
    return (
      <Notice tone="danger">
        {t("failed", { detail: rules.error.message })}
      </Notice>
    );
  const latest = rules.data;

  if (editing)
    return (
      <RulesEditor
        projectId={projectId}
        base={latest}
        onDone={() => setEditing(false)}
      />
    );
  const proposals = (
    <RulesProposals
      projectId={projectId}
      projectName={projectName}
      canEdit={canEdit}
    />
  );
  if (!latest) {
    return (
      <div className="flex flex-col gap-3">
        {proposals}
        <EmptyState
          icon={<BookText className="size-8" />}
          title={t("rules.none")}
          body={t("rules.noneBody")}
          action={
            canEdit ? (
              <Button variant="primary" onClick={() => setEditing(true)}>
                {t("rules.start")}
              </Button>
            ) : undefined
          }
        />
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-3">
      {proposals}
      <div className="flex flex-wrap items-center gap-2">
        <VersionLine v={latest} />
        <span className="ml-auto flex gap-2">
          <Button
            size="sm"
            variant="ghost"
            icon={<History className="size-4" />}
            aria-pressed={history}
            onClick={() => setHistory(!history)}
          >
            {t("rules.history")}
          </Button>
          {canEdit ? (
            <Button
              size="sm"
              icon={<Pencil className="size-4" />}
              onClick={() => setEditing(true)}
            >
              {t("rules.edit")}
            </Button>
          ) : null}
        </span>
      </div>
      {history ? (
        <RulesHistory projectId={projectId} />
      ) : (
        <RulesView sections={latest.sections} />
      )}
    </div>
  );
}

function VersionLine({ v }: { v: RulesVersion }) {
  const { t, i18n } = useTranslation("projects");
  const locale = localeOf(i18n.language);
  const actors = useActors();
  const author = actors.data?.get(v.author_id);
  return (
    <span className="flex flex-wrap items-center gap-2 text-meta text-fg-muted">
      <Badge tone="accent">{t("rules.version", { n: v.version })}</Badge>
      <time dateTime={v.created_at} title={fullTime(v.created_at, locale)}>
        {t("rules.by", {
          handle: author?.handle ?? "…",
          when: relativeTime(v.created_at, new Date(), locale),
        })}
      </time>
      {v.note ? <span className="text-fg">{v.note}</span> : null}
    </span>
  );
}

function RulesView({ sections }: { sections: RulesSection[] }) {
  const { t } = useTranslation("projects");
  return (
    <div className="flex flex-col gap-4">
      {sections.map((s) => (
        <section
          key={s.key}
          aria-label={s.title}
          className="rounded-lg border border-border bg-surface p-3"
        >
          <h3 className="mb-1 flex items-center gap-2 text-title font-semibold">
            {s.title}
            <span className="font-mono text-meta font-normal text-fg-subtle">
              {s.key}
            </span>
          </h3>
          <Markdown
            text={s.body}
            copyLabel={t("copy")}
            copiedLabel={t("copied")}
          />
        </section>
      ))}
    </div>
  );
}

function RulesHistory({ projectId }: { projectId: string }) {
  const { t } = useTranslation("projects");
  const versions = useRulesVersions(projectId);
  const [open, setOpen] = useState<number | null>(null);
  if (versions.isPending) return <Skeleton className="h-24 w-full" />;
  if (versions.isError)
    return (
      <Notice tone="danger">
        {t("failed", { detail: versions.error.message })}
      </Notice>
    );
  // Newest first; the previous version of list[i] is list[i + 1].
  const list = [...versions.data].sort((a, b) => b.version - a.version);
  return (
    <ol className="flex flex-col gap-2">
      {list.map((v, i) => {
        const prev = list[i + 1];
        return (
          <li
            key={v.version}
            className="rounded-lg border border-border bg-surface p-3"
          >
            <div className="flex flex-wrap items-center gap-2">
              <VersionLine v={v} />
              <Button
                size="sm"
                variant="ghost"
                className="ml-auto"
                aria-expanded={open === v.version}
                onClick={() => setOpen(open === v.version ? null : v.version)}
              >
                {t("rules.compare")}
              </Button>
            </div>
            {open === v.version ? (
              prev ? (
                <DiffView
                  className="mt-2 max-h-96"
                  label={t("rules.compare")}
                  a={rulesText(prev.sections)}
                  b={rulesText(v.sections)}
                  skipLabel={(count) => t("rules.skipped", { count })}
                />
              ) : (
                <p className="mt-2 text-ui text-fg-muted">{t("rules.first")}</p>
              )
            ) : null}
          </li>
        );
      })}
    </ol>
  );
}

function RulesEditor({
  projectId,
  base,
  onDone,
}: {
  projectId: string;
  base: RulesVersion | null;
  onDone: () => void;
}) {
  const { t } = useTranslation("projects");
  const save = useSaveRules(projectId);
  const rules = useRules(projectId);
  const title = (key: string) => t(`rules.section.${key}`);
  const [sections, setSections] = useState<DraftSection[]>(() =>
    base
      ? base.sections.map((s) => ({ ...s, fixed: isRecommended(s.key) }))
      : recommendedSections
          .slice(0, 4)
          .map((key) => ({ key, title: title(key), body: "", fixed: true })),
  );
  const [note, setNote] = useState("");
  const [preview, setPreview] = useState(false);
  const problem = sectionsProblem(sections);
  const stale = save.error instanceof ApiError && save.error.status === 409;
  const missing = recommendedSections.filter(
    (k) => !sections.some((s) => s.key === k),
  );

  const put = (i: number, patch: Partial<DraftSection>) =>
    setSections((old) =>
      old.map((s, j) => {
        if (j !== i) return s;
        const next = { ...s, ...patch };
        return next.fixed ? next : { ...next, key: sectionKey(next.title) };
      }),
    );
  const submit = () =>
    save.mutate(
      {
        sections: sections.map(({ key, title, body }) => ({
          key,
          title: title.trim(),
          body,
        })),
        note: note.trim(),
        base_version: base?.version ?? 0,
      },
      { onSuccess: onDone },
    );

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-2">
        {base ? (
          <Badge tone="neutral">
            {t("rules.version", { n: base.version })}
          </Badge>
        ) : null}
        <label className="ml-auto flex items-center gap-2 text-ui text-fg-muted">
          <Switch checked={preview} onCheckedChange={setPreview} />
          {t("rules.preview")}
        </label>
      </div>
      {preview ? (
        <RulesView sections={sections} />
      ) : (
        sections.map((s, i) => (
          <fieldset
            key={i}
            className="flex flex-col gap-2 rounded-lg border border-border bg-surface p-3"
          >
            <div className="flex items-center gap-2">
              <Input
                aria-label={t("rules.sectionTitle")}
                value={s.title}
                onChange={(e) => put(i, { title: e.target.value })}
              />
              <span className="font-mono text-meta whitespace-nowrap text-fg-subtle">
                {s.key || "—"}
              </span>
              <IconButton
                label={t("rules.removeSection")}
                icon={<Trash2 className="size-4" />}
                onClick={() => setSections(sections.filter((_, j) => j !== i))}
              />
            </div>
            <Textarea
              aria-label={`${t("rules.sectionBody")}: ${s.title}`}
              className="min-h-32 font-mono"
              value={s.body}
              onChange={(e) => put(i, { body: e.target.value })}
            />
          </fieldset>
        ))
      )}
      {!preview ? (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            size="sm"
            icon={<Plus className="size-4" />}
            onClick={() =>
              setSections([
                ...sections,
                { key: "", title: "", body: "", fixed: false },
              ])
            }
          >
            {t("rules.addSection")}
          </Button>
          {missing.length > 0 ? (
            <span className="text-meta text-fg-subtle">
              {t("rules.suggested")}:
            </span>
          ) : null}
          {missing.map((key) => (
            <Button
              key={key}
              size="sm"
              variant="ghost"
              onClick={() =>
                setSections([
                  ...sections,
                  { key, title: title(key), body: "", fixed: true },
                ])
              }
            >
              + {title(key)}
            </Button>
          ))}
        </div>
      ) : null}
      <label className="flex flex-col gap-1 text-ui">
        <span className="font-semibold">{t("rules.note")}</span>
        <Input value={note} onChange={(e) => setNote(e.target.value)} />
      </label>
      {problem ? (
        <p className="text-meta text-danger">{t(`rules.problem.${problem}`)}</p>
      ) : null}
      {stale ? (
        <Notice
          tone="warning"
          action={
            <Button size="sm" onClick={() => void rules.refetch().then(onDone)}>
              {t("rules.reload")}
            </Button>
          }
        >
          {t("rules.stale")}
        </Notice>
      ) : save.error ? (
        <Notice tone="danger">
          {t("failed", { detail: save.error.message })}
        </Notice>
      ) : null}
      <div className="flex justify-end gap-2">
        <Button onClick={onDone}>{t("cancel")}</Button>
        <Button
          variant="primary"
          loading={save.isPending}
          disabled={problem !== null}
          onClick={submit}
        >
          {t("save")}
        </Button>
      </div>
    </div>
  );
}
