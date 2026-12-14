// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { ExternalLink, Plus, Save, Send, Trash2, Undo2 } from "lucide-react";
import { usePreviews } from "@/features/previews";
import { useTestCases, useTestRuns, type TestCase } from "@/features/testruns";
import { ApiError } from "@/shared/api";
import { cn } from "@/shared/lib";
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
  Textarea,
  toast,
} from "@/shared/ui";
import {
  useCreateApiRequest,
  useDeleteApiRequest,
  usePlanApiCollection,
  usePlanApiRequest,
  useSaveApiRequest,
  useSendToPreview,
  type ApiPair,
  type ApiRequest,
  type ApiRequestEdit,
  type PreviewSendResponse,
} from "../api";
import { caseForFile, previewPath, substituteVars } from "../model";

const methods = [
  "get",
  "post",
  "put",
  "patch",
  "delete",
  "options",
  "head",
] as const;
const bodyModes = ["none", "json", "text", "xml"] as const;
type Method = (typeof methods)[number];
type BodyMode = (typeof bodyModes)[number];

interface Draft {
  method: Method;
  url: string;
  bodyMode: BodyMode;
  body: string;
  headers: ApiPair[];
  asserts: ApiPair[];
}

function draftOf(r: ApiRequest): Draft {
  return {
    method: (methods as readonly string[]).includes(r.method)
      ? (r.method as Method)
      : "get",
    url: r.url,
    bodyMode: (bodyModes as readonly string[]).includes(r.body_mode)
      ? (r.body_mode as BodyMode)
      : "none",
    body: r.body,
    headers: r.headers,
    asserts: r.asserts,
  };
}

const contentTypes: Record<BodyMode, string | undefined> = {
  none: undefined,
  json: "application/json",
  text: "text/plain",
  xml: "application/xml",
};

/**
 * The latest finished run of a format for the plan, and its cases; with command, only a run whose command contains
 * it (the CLI scenarios share the junit format with other suites).
 */
export function useLatestCases(
  planId: string,
  format: string,
  command?: string,
) {
  const runs = useTestRuns({ planId, limit: 30 });
  const run = (runs.data ?? []).find(
    (r) =>
      r.format === format &&
      r.status !== "queued" &&
      r.status !== "running" &&
      (command === undefined || r.command.includes(command)),
  );
  const cases = useTestCases(run?.id);
  return { run, cases: cases.data?.cases ?? [] };
}

/**
 * Focus API panel (docs/27 10.2): the plan's Bruno collection read from its branch; a request's method, URL,
 * headers, body and assertions are edited here (saved as a commit with a pull request to the plan branch, 17/8),
 * sent to a running preview through the server, with the latest `bru run` result per request.
 */
export function ApiPanel({
  planId,
  channelId,
}: {
  planId: string;
  channelId: string;
}) {
  const { t } = useTranslation("work");
  const collection = usePlanApiCollection(planId);
  const previews = usePreviews();
  const { run, cases } = useLatestCases(planId, "bruno-json");
  const [selected, setSelected] = useState<string>();
  const [envName, setEnvName] = useState<string>("");
  const [previewId, setPreviewId] = useState<string>("");
  const [secrets, setSecrets] = useState<Record<string, string>>({});
  const [creating, setCreating] = useState(false);

  const live = useMemo(() => {
    const all = (previews.data ?? []).filter((p) => p.state === "running");
    return [
      ...all.filter((p) => p.channel_id === channelId),
      ...all.filter((p) => p.channel_id !== channelId),
    ];
  }, [previews.data, channelId]);
  const col = collection.data;
  const env =
    col?.environments.find((e) => e.name === envName) ?? col?.environments[0];
  const target = live.find((p) => p.id === previewId) ?? live[0];

  if (collection.isPending) return <Skeleton className="h-40 w-full" />;
  if (collection.error) {
    const noRepo =
      collection.error instanceof ApiError && collection.error.status === 409;
    return (
      <Notice tone="warning">
        {noRepo ? t("api.noRepo") : collection.error.message}
      </Notice>
    );
  }
  const newDialog = (
    <NewRequestDialog
      planId={planId}
      open={creating}
      onOpenChange={setCreating}
      folder={
        selected?.includes("/", "bruno/".length)
          ? selected.slice("bruno/".length, selected.lastIndexOf("/"))
          : ""
      }
      onCreated={setSelected}
    />
  );
  const newButton = (
    <Button
      size="sm"
      icon={<Plus className="size-4" />}
      onClick={() => setCreating(true)}
    >
      {t("api.new")}
    </Button>
  );
  if (!col || col.requests.length === 0)
    return (
      <>
        <EmptyState
          title={t("api.empty")}
          body={t("api.emptyBody")}
          action={col ? newButton : undefined}
        />
        {newDialog}
      </>
    );

  const vars: Record<string, string> = {};
  for (const v of env?.vars ?? []) if (v.enabled) vars[v.name] = v.value;
  for (const name of env?.secrets ?? [])
    if (secrets[name]) vars[name] = secrets[name];

  const groups = new Map<string, string[]>();
  for (const p of col.requests) {
    const rel = p.slice("bruno/".length);
    const folder = rel.includes("/") ? rel.slice(0, rel.lastIndexOf("/")) : "";
    groups.set(folder, [...(groups.get(folder) ?? []), p]);
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2 text-ui">
        <Badge tone="neutral">{col.ref}</Badge>
        {col.pull_url ? (
          <a
            className="inline-flex items-center gap-1 text-accent hover:underline"
            href={col.pull_url}
            target="_blank"
            rel="noreferrer"
          >
            <ExternalLink className="size-3.5" /> {t("api.pull")}
          </a>
        ) : null}
        <label className="ml-auto flex items-center gap-1">
          {t("api.environment")}
          <Select
            value={env?.name ?? ""}
            onChange={(e) => setEnvName(e.target.value)}
            aria-label={t("api.environment")}
          >
            {col.environments.length === 0 ? (
              <option value="">{t("api.noEnvironment")}</option>
            ) : null}
            {col.environments.map((e) => (
              <option key={e.name} value={e.name}>
                {e.name}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex items-center gap-1">
          {t("api.preview")}
          <Select
            value={target?.id ?? ""}
            onChange={(e) => setPreviewId(e.target.value)}
            aria-label={t("api.preview")}
          >
            {live.length === 0 ? (
              <option value="">{t("api.noPreview")}</option>
            ) : null}
            {live.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
        </label>
      </div>
      {env && env.secrets.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 text-ui">
          <span className="text-fg-muted">{t("api.secrets")}</span>
          {env.secrets.map((name) => (
            <Input
              key={name}
              type="password"
              autoComplete="off"
              className="w-40"
              placeholder={name}
              aria-label={name}
              value={secrets[name] ?? ""}
              onChange={(e) =>
                setSecrets((s) => ({ ...s, [name]: e.target.value }))
              }
            />
          ))}
        </div>
      ) : null}
      {col.truncated ? <Notice tone="info">{t("api.truncated")}</Notice> : null}
      <div className="grid gap-3 md:grid-cols-[minmax(10rem,16rem)_1fr]">
        <nav aria-label={t("api.requests")} className="flex flex-col gap-2">
          <div>{newButton}</div>
          {[...groups.entries()].map(([folder, paths]) => (
            <div key={folder}>
              {folder ? (
                <p className="px-1 text-caption text-fg-subtle">{folder}</p>
              ) : null}
              <ul>
                {paths.map((p) => {
                  const c = caseForFile(cases, p);
                  return (
                    <li key={p}>
                      <button
                        type="button"
                        aria-current={selected === p}
                        onClick={() => setSelected(p)}
                        className={cn(
                          "flex w-full items-center gap-2 rounded px-2 py-1 text-left text-ui hover:bg-bg-muted",
                          selected === p && "bg-bg-muted font-medium",
                        )}
                      >
                        <span className="min-w-0 flex-1 truncate">
                          {p.slice(p.lastIndexOf("/") + 1, -".bru".length)}
                        </span>
                        {c ? <CaseBadge c={c} /> : null}
                      </button>
                    </li>
                  );
                })}
              </ul>
            </div>
          ))}
          {run ? (
            <p className="px-1 text-caption text-fg-subtle">
              {t("api.lastRun", {
                commit: run.commit.slice(0, 8),
                when: new Date(
                  run.finished_at ?? run.created_at,
                ).toLocaleString(),
              })}
            </p>
          ) : (
            <p className="px-1 text-caption text-fg-subtle">{t("api.noRun")}</p>
          )}
        </nav>
        {selected ? (
          <RequestEditor
            key={selected}
            planId={planId}
            path={selected}
            vars={vars}
            previewId={target?.id}
            lastCase={caseForFile(cases, selected)}
            onDeleted={() => setSelected(undefined)}
          />
        ) : (
          <EmptyState title={t("api.pick")} />
        )}
      </div>
      {newDialog}
    </div>
  );
}

/** The file name of a new request: its name in lower case, words joined by dashes. */
export function requestFileName(name: string): string {
  return name
    .trim()
    .toLowerCase()
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

/** The path of a new request under bruno/, or undefined when the folder or the name cannot make one. */
export function newRequestPath(
  folder: string,
  name: string,
): string | undefined {
  const parts = folder
    .split("/")
    .map((p) => p.trim())
    .filter((p) => p !== "");
  const file = requestFileName(name);
  if (
    file === "" ||
    parts.length > 3 || // the panel lists four levels under bruno/
    parts.some((p) => p === "." || p === ".." || p === "environments")
  )
    return undefined;
  return ["bruno", ...parts, file + ".bru"].join("/");
}

function NewRequestDialog({
  planId,
  open,
  onOpenChange,
  folder: initialFolder,
  onCreated,
}: {
  planId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  folder: string;
  onCreated: (path: string) => void;
}) {
  const { t } = useTranslation("work");
  const create = useCreateApiRequest(planId);
  const [folder, setFolder] = useState<string>();
  const [name, setName] = useState("");
  const [method, setMethod] = useState<Method>("get");
  const [url, setUrl] = useState("{{baseUrl}}/");
  const dir = folder ?? initialFolder;
  const path = newRequestPath(dir, name);

  const close = (o: boolean) => {
    onOpenChange(o);
    if (!o) {
      setFolder(undefined);
      setName("");
      setMethod("get");
      setUrl("{{baseUrl}}/");
    }
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!path || url.trim() === "") return;
    create.mutate(
      {
        path,
        name: name.trim(),
        method,
        url: url.trim(),
        body_mode: "none",
      },
      {
        onSuccess: (saved) => {
          toast(t("api.created", { url: saved.pull_url }));
          onCreated(path);
          close(false);
        },
        onError: (err) =>
          toast(
            err instanceof ApiError && err.status === 409
              ? t("api.exists")
              : err.message,
            { tone: "danger" },
          ),
      },
    );
  };

  return (
    <Dialog
      open={open}
      onOpenChange={close}
      title={t("api.newTitle")}
      description={t("api.saveHint")}
      closeLabel={t("api.cancel")}
      footer={
        <>
          <Button onClick={() => close(false)}>{t("api.cancel")}</Button>
          <Button
            type="submit"
            form="api-new-request"
            variant="primary"
            disabled={!path || url.trim() === ""}
            loading={create.isPending}
          >
            {t("api.create")}
          </Button>
        </>
      }
    >
      <form
        id="api-new-request"
        onSubmit={submit}
        className="flex flex-col gap-3"
      >
        <label className="flex flex-col gap-1 text-ui">
          {t("api.folder")}
          <Input
            className="font-mono"
            placeholder="results"
            value={dir}
            onChange={(e) => setFolder(e.target.value)}
          />
        </label>
        <label className="flex flex-col gap-1 text-ui">
          {t("api.requestName")}
          <Input value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <div className="flex gap-2">
          <Select
            aria-label={t("api.method")}
            value={method}
            onChange={(e) => setMethod(e.target.value as Method)}
          >
            {methods.map((m) => (
              <option key={m} value={m}>
                {m.toUpperCase()}
              </option>
            ))}
          </Select>
          <Input
            aria-label={t("api.url")}
            className="min-w-0 flex-1 font-mono"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
          />
        </div>
        <p className="text-caption text-fg-subtle">
          {path ? t("api.newPath", { path }) : t("api.newPathMissing")}
        </p>
      </form>
    </Dialog>
  );
}

function CaseBadge({ c }: { c: TestCase }) {
  const { t } = useTranslation("work");
  const tone =
    c.status === "passed"
      ? "success"
      : c.status === "failed"
        ? "danger"
        : "neutral";
  return <Badge tone={tone}>{t(`api.case.${c.status}`)}</Badge>;
}

interface EditorProps {
  planId: string;
  path: string;
  vars: Record<string, string>;
  previewId?: string;
  lastCase?: TestCase;
  onDeleted: () => void;
}

function RequestEditor(props: EditorProps) {
  const req = usePlanApiRequest(props.planId, props.path);
  if (req.error) return <Notice tone="danger">{req.error.message}</Notice>;
  if (!req.data) return <Skeleton className="h-40 w-full" />;
  // A new blob (after a save) starts a new draft.
  return (
    <RequestForm
      key={req.data.sha}
      {...props}
      r={req.data}
      reload={() => void req.refetch()}
    />
  );
}

function RequestForm({
  planId,
  path,
  vars,
  previewId,
  lastCase,
  onDeleted,
  r,
  reload,
}: EditorProps & { r: ApiRequest; reload: () => void }) {
  const { t } = useTranslation("work");
  const save = useSaveApiRequest(planId);
  const remove = useDeleteApiRequest(planId);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const sendReq = useSendToPreview();
  const [draft, setDraft] = useState<Draft>(() => draftOf(r));
  const [answer, setAnswer] = useState<PreviewSendResponse>();

  const dirty = JSON.stringify(draft) !== JSON.stringify(draftOf(r));
  const resolvedUrl = substituteVars(draft.url, vars);

  const onSave = () => {
    const body: ApiRequestEdit = {
      path,
      sha: r.sha,
      method: draft.method,
      url: draft.url,
      body_mode: draft.bodyMode,
      body: draft.bodyMode === "none" ? "" : draft.body,
      headers: draft.headers.filter((h) => h.name.trim() !== ""),
      asserts: draft.asserts.filter((a) => a.name.trim() !== ""),
    };
    save.mutate(body, {
      onSuccess: (saved) => {
        toast(t("api.saved", { url: saved.pull_url }));
        reload();
      },
      onError: (err) =>
        toast(
          err instanceof ApiError && err.status === 409
            ? t("api.stale")
            : err.message,
          { tone: "danger" },
        ),
    });
  };

  const onDelete = () =>
    remove.mutate(
      { path, sha: r.sha },
      {
        onSuccess: (saved) => {
          toast(t("api.deleted", { url: saved.pull_url }));
          setConfirmDelete(false);
          onDeleted();
        },
        onError: (err) =>
          toast(
            err instanceof ApiError && err.status === 409
              ? t("api.stale")
              : err.message,
            { tone: "danger" },
          ),
      },
    );

  const onSend = () => {
    if (!previewId) return;
    const headers = draft.headers
      .filter((h) => h.enabled && h.name.trim() !== "")
      .map((h) => ({
        name: h.name,
        value: substituteVars(h.value, vars).text,
      }));
    const ct = contentTypes[draft.bodyMode];
    if (ct && !headers.some((h) => h.name.toLowerCase() === "content-type"))
      headers.push({ name: "Content-Type", value: ct });
    sendReq.mutate(
      {
        previewId,
        body: {
          method: draft.method.toUpperCase() as Uppercase<Method>,
          path: previewPath(resolvedUrl.text),
          headers,
          body:
            draft.bodyMode === "none"
              ? undefined
              : substituteVars(draft.body, vars).text,
        },
      },
      {
        onSuccess: setAnswer,
        onError: (err) =>
          toast(
            err instanceof ApiError && err.status === 502
              ? t("api.unreachable")
              : err.message,
            { tone: "danger" },
          ),
      },
    );
  };

  const setPairs = (key: "headers" | "asserts", pairs: ApiPair[]) =>
    setDraft({ ...draft, [key]: pairs });

  return (
    <section
      aria-label={r.name || path}
      className="flex min-w-0 flex-col gap-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-ui font-semibold">{r.name || path}</h3>
        <span className="text-caption text-fg-subtle">{path}</span>
        {lastCase ? <CaseBadge c={lastCase} /> : null}
      </div>
      {lastCase?.status === "failed" && lastCase.message ? (
        <Notice tone="danger">
          <pre className="whitespace-pre-wrap text-caption">
            {lastCase.message}
          </pre>
        </Notice>
      ) : null}
      <div className="flex gap-2">
        <Select
          aria-label={t("api.method")}
          value={draft.method}
          onChange={(e) =>
            setDraft({ ...draft, method: e.target.value as Method })
          }
        >
          {methods.map((m) => (
            <option key={m} value={m}>
              {m.toUpperCase()}
            </option>
          ))}
        </Select>
        <Input
          aria-label={t("api.url")}
          className="min-w-0 flex-1 font-mono"
          value={draft.url}
          onChange={(e) => setDraft({ ...draft, url: e.target.value })}
        />
      </div>
      {resolvedUrl.missing.length > 0 ? (
        <p className="text-caption text-warning">
          {t("api.missingVars", { names: resolvedUrl.missing.join(", ") })}
        </p>
      ) : null}
      <PairsEditor
        label={t("api.headers")}
        pairs={draft.headers}
        onChange={(p) => setPairs("headers", p)}
      />
      <div className="flex flex-col gap-1">
        <label className="flex items-center gap-2 text-ui">
          {t("api.body")}
          <Select
            aria-label={t("api.bodyMode")}
            value={draft.bodyMode}
            onChange={(e) =>
              setDraft({ ...draft, bodyMode: e.target.value as BodyMode })
            }
          >
            {bodyModes.map((m) => (
              <option key={m} value={m}>
                {t(`api.mode.${m}`)}
              </option>
            ))}
          </Select>
        </label>
        {draft.bodyMode !== "none" ? (
          <Textarea
            aria-label={t("api.body")}
            className="min-h-28 font-mono"
            value={draft.body}
            onChange={(e) => setDraft({ ...draft, body: e.target.value })}
          />
        ) : null}
      </div>
      <PairsEditor
        label={t("api.asserts")}
        pairs={draft.asserts}
        onChange={(p) => setPairs("asserts", p)}
      />
      <div className="flex flex-wrap gap-2">
        <Button
          variant="primary"
          icon={<Send className="size-4" />}
          disabled={!previewId || sendReq.isPending}
          onClick={onSend}
          title={previewId ? undefined : t("api.noPreview")}
        >
          {t("api.send")}
        </Button>
        <Button
          icon={<Save className="size-4" />}
          disabled={!dirty || save.isPending}
          onClick={onSave}
        >
          {t("api.save")}
        </Button>
        <Button
          variant="ghost"
          icon={<Undo2 className="size-4" />}
          disabled={!dirty}
          onClick={() => setDraft(draftOf(r))}
        >
          {t("api.reset")}
        </Button>
        <Button
          variant="ghost"
          className="ml-auto"
          icon={<Trash2 className="size-4" />}
          onClick={() => setConfirmDelete(true)}
        >
          {t("api.delete")}
        </Button>
      </div>
      <p className="text-caption text-fg-subtle">{t("api.saveHint")}</p>
      {answer ? <AnswerView answer={answer} /> : null}
      <Dialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={t("api.deleteTitle", { name: r.name || path })}
        closeLabel={t("api.cancel")}
        footer={
          <>
            <Button onClick={() => setConfirmDelete(false)}>
              {t("api.cancel")}
            </Button>
            <Button
              variant="danger"
              loading={remove.isPending}
              onClick={onDelete}
            >
              {t("api.delete")}
            </Button>
          </>
        }
      >
        <p className="text-ui">{t("api.deleteHint", { path })}</p>
      </Dialog>
    </section>
  );
}

function PairsEditor({
  label,
  pairs,
  onChange,
}: {
  label: string;
  pairs: ApiPair[];
  onChange: (p: ApiPair[]) => void;
}) {
  const { t } = useTranslation("work");
  const set = (i: number, p: Partial<ApiPair>) =>
    onChange(pairs.map((x, j) => (j === i ? { ...x, ...p } : x)));
  return (
    <fieldset className="flex flex-col gap-1">
      <legend className="text-ui">{label}</legend>
      {pairs.map((p, i) => (
        <div key={i} className="flex items-center gap-2">
          <Checkbox
            aria-label={t("api.enabled")}
            checked={p.enabled}
            onCheckedChange={(v) => set(i, { enabled: v === true })}
          />
          <Input
            aria-label={t("api.name")}
            className="w-40 font-mono"
            value={p.name}
            onChange={(e) => set(i, { name: e.target.value })}
          />
          <Input
            aria-label={t("api.value")}
            className="min-w-0 flex-1 font-mono"
            value={p.value}
            onChange={(e) => set(i, { value: e.target.value })}
          />
          <IconButton
            label={t("api.remove")}
            icon={<Trash2 className="size-4" />}
            onClick={() => onChange(pairs.filter((_, j) => j !== i))}
          />
        </div>
      ))}
      <div>
        <Button
          size="sm"
          variant="ghost"
          icon={<Plus className="size-4" />}
          onClick={() =>
            onChange([...pairs, { name: "", value: "", enabled: true }])
          }
        >
          {t("api.add")}
        </Button>
      </div>
    </fieldset>
  );
}

function AnswerView({ answer }: { answer: PreviewSendResponse }) {
  const { t } = useTranslation("work");
  const pretty = useMemo(() => {
    try {
      return JSON.stringify(JSON.parse(answer.body), null, 2);
    } catch {
      return answer.body;
    }
  }, [answer.body]);
  const tone =
    answer.status < 300 ? "success" : answer.status < 400 ? "info" : "danger";
  return (
    <section
      aria-label={t("api.answer")}
      className="flex flex-col gap-2 rounded-md border border-border p-2"
    >
      <div className="flex flex-wrap items-center gap-2 text-ui">
        <Badge tone={tone}>{answer.status}</Badge>
        <span className="text-fg-muted">
          {t("api.duration", { ms: answer.duration_ms })}
        </span>
        <span className="text-fg-muted">
          {t("api.size", { n: answer.size })}
        </span>
        {answer.truncated ? (
          <Badge tone="warning">{t("api.truncatedBody")}</Badge>
        ) : null}
      </div>
      <details>
        <summary className="cursor-pointer text-caption text-fg-muted">
          {t("api.responseHeaders", { n: answer.headers.length })}
        </summary>
        <ul className="font-mono text-caption">
          {answer.headers.map((h) => (
            <li key={h.name}>
              {h.name}: {h.value}
            </li>
          ))}
        </ul>
      </details>
      {answer.binary ? (
        <p className="text-caption text-fg-muted">{t("api.binary")}</p>
      ) : (
        <pre className="max-h-96 overflow-auto whitespace-pre-wrap break-all font-mono text-caption">
          {pretty}
        </pre>
      )}
    </section>
  );
}
