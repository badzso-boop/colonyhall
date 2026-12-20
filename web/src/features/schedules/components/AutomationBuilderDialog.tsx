// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Check, Copy } from "lucide-react";
import { conversationTitle, useChannels } from "@/features/conversation";
import { useActors, useSession } from "@/features/identity";
import { localeOf } from "@/shared/i18n";
import { cn } from "@/shared/lib";
import { Badge, Button, Dialog, Input, Select, Switch, Textarea, toast } from "@/shared/ui";
import {
  useAvailableConnectors,
  useCreateAutomation,
  useSchedulePreview,
  useUpdateAutomation,
  type Automation,
  type AutomationRequest,
  type Connector,
} from "../api";
import { buildCron, describeRule, parseCron, quickChips, weekOrder, type Mode, type Rule } from "../rule";

const DefaultZone = "Europe/Budapest";
const scheduleModes: Mode[] = ["once", "daily", "weekly", "monthly", "advanced"];

type TriggerCategory = "schedule" | "message" | "webhook";
type ActionKind = "post_message" | "ask_agent" | "run_tool";

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const id = window.setTimeout(() => setV(value), ms);
    return () => window.clearTimeout(id);
  }, [value, ms]);
  return v;
}

function validZone(z: string): boolean {
  try {
    new Intl.DateTimeFormat("en", { timeZone: z });
    return true;
  } catch {
    return false;
  }
}

function zones(): string[] {
  try {
    return Intl.supportedValuesOf("timeZone");
  } catch {
    return [DefaultZone, "UTC"];
  }
}

function formatInZone(iso: string, zone: string): { date: string; time: string } | null {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return null;
  try {
    const parts = new Intl.DateTimeFormat("en-CA", {
      timeZone: validZone(zone) ? zone : DefaultZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    }).formatToParts(d);
    const get = (type: string) => parts.find((p) => p.type === type)?.value ?? "";
    const date = `${get("year")}-${get("month")}-${get("day")}`;
    const time = `${get("hour")}:${get("minute")}`;
    if (date.length === 10 && time.length === 5) return { date, time };
  } catch {
    return null;
  }
  return null;
}

function initialRuleFrom(auto?: Automation | null): Rule {
  if (auto?.trigger.kind === "cron" && auto.trigger.cron) return parseCron(auto.trigger.cron);
  if (auto?.trigger.kind === "at" && auto.trigger.at) {
    const parsed = formatInZone(auto.trigger.at, auto.trigger.timezone ?? DefaultZone);
    if (parsed) return { mode: "once", date: parsed.date, time: parsed.time };
  }
  const tomorrow = quickChips(new Date()).find((c) => c.id === "tomorrow")!;
  return { mode: "daily", time: tomorrow.time, workdays: true };
}

function blankRule(mode: Mode, prev: Rule): Rule {
  const time = "time" in prev ? prev.time : "09:00";
  switch (mode) {
    case "once":
      return { mode, date: quickChips(new Date()).find((c) => c.id === "tomorrow")!.date, time };
    case "daily":
      return { mode, time, workdays: false };
    case "weekly":
      return { mode, days: [1], time };
    case "monthly":
      return { mode, day: 1, time };
    case "advanced": {
      const built = buildCron(prev);
      return { mode, cron: built && "cron" in built ? built.cron : "0 9 * * *" };
    }
  }
}

/** Builds a starter JSON object from a tool's JSON Schema properties. */
export function buildInputTemplate(schema?: Record<string, unknown>): string {
  const props = schema?.properties;
  if (!props || typeof props !== "object") return "{}";
  const out: Record<string, unknown> = {};
  for (const [k, raw] of Object.entries(props as Record<string, unknown>)) {
    const def = raw && typeof raw === "object" ? (raw as Record<string, unknown>) : {};
    if ("default" in def) {
      out[k] = def.default;
      continue;
    }
    switch (def.type) {
      case "number":
      case "integer":
        out[k] = 0;
        break;
      case "boolean":
        out[k] = false;
        break;
      case "array":
        out[k] = [];
        break;
      case "object":
        out[k] = {};
        break;
      default:
        out[k] = "";
    }
  }
  return JSON.stringify(out, null, 2);
}

/** Validates JSON input text against a tool's JSON Schema (required fields and primitive types). */
export function validateToolInput(rawText: string, schema?: Record<string, unknown>): { value?: Record<string, unknown>; error?: string } {
  const trimmed = rawText.trim() || "{}";
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch (e) {
    return { error: e instanceof Error ? e.message : "Invalid JSON" };
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return { error: "Input must be a JSON object" };
  }
  const obj = parsed as Record<string, unknown>;
  if (schema && typeof schema === "object") {
    const req = Array.isArray(schema.required) ? (schema.required as unknown[]) : [];
    for (const r of req) {
      if (typeof r === "string" && !(r in obj)) {
        return { error: `Missing required field "${r}"` };
      }
    }
    const props = schema.properties && typeof schema.properties === "object" ? (schema.properties as Record<string, unknown>) : {};
    for (const [k, v] of Object.entries(obj)) {
      const p = props[k];
      if (!p || typeof p !== "object") continue;
      const typ = (p as Record<string, unknown>).type;
      if (typ === "string" && typeof v !== "string") return { error: `Field "${k}" must be a string` };
      if ((typ === "number" || typ === "integer") && typeof v !== "number") return { error: `Field "${k}" must be a number` };
      if (typ === "boolean" && typeof v !== "boolean") return { error: `Field "${k}" must be a boolean` };
      if (typ === "array" && !Array.isArray(v)) return { error: `Field "${k}" must be an array` };
      if (typ === "object" && (!v || typeof v !== "object" || Array.isArray(v))) return { error: `Field "${k}" must be an object` };
    }
  }
  return { value: obj };
}

function Field({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
  return (
    <label className="flex flex-col gap-1">
      <span className="text-meta font-semibold text-fg-muted">{label}</span>
      {children}
      {hint ? <span className="text-meta text-fg-subtle">{hint}</span> : null}
    </label>
  );
}

/** Three-step automation builder (When -> What -> Where) supporting create and edit. */
export function AutomationBuilderDialog({ initial, onClose }: { initial?: Automation | null; onClose: () => void }) {
  const { t, i18n } = useTranslation("schedules");
  const locale = localeOf(i18n.language);
  const channels = useChannels();
  const actors = useActors();
  const session = useSession();
  const me = session.data?.actor;
  const meId = me?.id ?? "";
  const admin = me?.role === "owner" || me?.role === "admin";
  const connectors = useAvailableConnectors(admin);
  const create = useCreateAutomation();
  const update = useUpdateAutomation();
  const editing = Boolean(initial);

  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [title, setTitle] = useState(initial?.title ?? "");

  // Step 1: When
  const initCategory: TriggerCategory =
    initial?.trigger.kind === "message" ? "message" : initial?.trigger.kind === "webhook" ? "webhook" : "schedule";
  const [triggerCategory, setTriggerCategory] = useState<TriggerCategory>(initCategory);
  const [rule, setRule] = useState<Rule>(() => initialRuleFrom(initial));
  const [zone, setZone] = useState(initial?.trigger.timezone ?? DefaultZone);
  const [catchUp, setCatchUp] = useState<"once" | "skip">(initial?.trigger.catch_up ?? "once");
  const [triggerChannelId, setTriggerChannelId] = useState(initial?.trigger.message?.channel_id ?? "");
  const [triggerContains, setTriggerContains] = useState(initial?.trigger.message?.contains ?? "");

  // Step 2: What
  const [actionKind, setActionKind] = useState<ActionKind>(initial?.action.kind ?? "post_message");
  const [postBody, setPostBody] = useState(initial?.action.body ?? "");
  const [agentHandle, setAgentHandle] = useState(initial?.action.agent ?? "");
  const [agentPrompt, setAgentPrompt] = useState(initial?.action.prompt ?? "");
  const [connectorSlug, setConnectorSlug] = useState(initial?.action.connector_slug ?? "");
  const [toolName, setToolName] = useState(initial?.action.tool ?? "");
  const [toolInputText, setToolInputText] = useState(() => (initial?.action.input ? JSON.stringify(initial.action.input, null, 2) : "{}"));

  // Step 3: Where
  const [outputChannelId, setOutputChannelId] = useState(initial?.output.channel_id ?? "");
  const [outputThreadId, setOutputThreadId] = useState(initial?.output.thread_root_id ?? "");

  // Post-save one-time webhook URL screen
  const [webhookPath, setWebhookPath] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const allZones = useMemo(() => zones(), []);
  const openChannels = useMemo(
    () => (channels.data ?? []).filter((c) => c.is_member || c.id === initial?.output.channel_id || c.id === initial?.trigger.message?.channel_id),
    [channels.data, initial],
  );
  const agents = useMemo(() => {
    if (!actors.data) return [];
    return [...actors.data.values()].filter((a) => a.kind === "agent" && a.state === "active");
  }, [actors.data]);

  const effectiveTriggerCh = triggerChannelId || openChannels[0]?.id || "";
  const effectiveOutputCh = outputChannelId || openChannels[0]?.id || "";
  const effectiveAgent = agentHandle || agents[0]?.handle || "";

  const mcpConnectors: Connector[] = useMemo(() => (connectors.data ?? []).filter((c) => c.tools.length > 0), [connectors.data]);
  const selectedConnector = mcpConnectors.find((c) => c.slug === connectorSlug) ?? mcpConnectors[0];
  const effectiveConnectorSlug = selectedConnector?.slug ?? connectorSlug;
  const selectedTool = selectedConnector?.tools.find((tl) => tl.name === toolName) ?? selectedConnector?.tools[0];
  const effectiveToolName = selectedTool?.name ?? toolName;

  const built = triggerCategory === "schedule" ? buildCron(rule) : null;
  const zoneOk = validZone(zone);
  const previewBody = useDebounced(triggerCategory === "schedule" && built && zoneOk ? { ...built, timezone: zone } : null, 300);
  const preview = useSchedulePreview(previewBody);
  const runs = preview.data?.next_runs ?? [];

  const toolValidation = useMemo(
    () => (actionKind === "run_tool" ? validateToolInput(toolInputText, selectedTool?.input_schema) : { value: {} }),
    [actionKind, toolInputText, selectedTool?.input_schema],
  );

  const step1Valid = Boolean(
    title.trim() &&
      (triggerCategory === "webhook" ||
        (triggerCategory === "message" && effectiveTriggerCh) ||
        (triggerCategory === "schedule" && built && zoneOk && !preview.isError)),
  );
  const step2Valid = Boolean(
    (actionKind === "post_message" && postBody.trim()) ||
      (actionKind === "ask_agent" && effectiveAgent && agentPrompt.trim()) ||
      (actionKind === "run_tool" && admin && effectiveConnectorSlug && effectiveToolName && !toolValidation.error),
  );
  const step3Valid = Boolean(effectiveOutputCh);

  const setRulePatch = (patch: Partial<Rule>) => setRule((r) => ({ ...r, ...patch }) as Rule);
  const timeInput = "time" in rule && (
    <Field label={t("time")}>
      <Input type="time" step={900} value={rule.time} onChange={(e) => setRulePatch({ time: e.target.value })} className="w-32" />
    </Field>
  );
  const fmtRun = (iso: string) =>
    new Date(iso).toLocaleString(locale, {
      timeZone: zoneOk ? zone : undefined,
      weekday: "short",
      year: "numeric",
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
    });

  const handleToolChange = (slug: string, nextTool: string) => {
    setConnectorSlug(slug);
    setToolName(nextTool);
    const c = mcpConnectors.find((x) => x.slug === slug);
    const tl = c?.tools.find((x) => x.name === nextTool);
    setToolInputText(buildInputTemplate(tl?.input_schema));
  };

  const submit = () => {
    if (!step1Valid || !step2Valid || !step3Valid) return;
    let trigger: AutomationRequest["trigger"];
    if (triggerCategory === "webhook") {
      trigger = { kind: "webhook" };
    } else if (triggerCategory === "message") {
      trigger = {
        kind: "message",
        message: { channel_id: effectiveTriggerCh, ...(triggerContains.trim() ? { contains: triggerContains.trim() } : {}) },
      };
    } else if (built && "cron" in built) {
      trigger = { kind: "cron", cron: built.cron, timezone: zone, catch_up: catchUp };
    } else if (built && "at" in built) {
      trigger = { kind: "at", at: built.at, timezone: zone, catch_up: catchUp };
    } else {
      return;
    }

    let action: AutomationRequest["action"];
    if (actionKind === "post_message") {
      action = { kind: "post_message", body: postBody.trim() };
    } else if (actionKind === "ask_agent") {
      action = { kind: "ask_agent", agent: effectiveAgent, prompt: agentPrompt.trim() };
    } else {
      action = { kind: "run_tool", connector_slug: effectiveConnectorSlug, tool: effectiveToolName, input: toolValidation.value ?? {} };
    }

    const req: AutomationRequest = {
      title: title.trim(),
      trigger,
      action,
      output: { channel_id: effectiveOutputCh, ...(outputThreadId.trim() ? { thread_root_id: outputThreadId.trim() } : {}) },
    };

    const onSuccess = (res: Automation) => {
      if (res.webhook_path) {
        setWebhookPath(res.webhook_path);
        return;
      }
      toast(t(editing ? "automation.updated" : "automation.saved"));
      onClose();
    };
    const onError = (e: unknown) => toast(e instanceof Error ? e.message : String(e), { tone: "danger" });

    if (initial) {
      update.mutate({ id: initial.id, body: req }, { onSuccess, onError });
    } else {
      create.mutate(req, { onSuccess, onError });
    }
  };

  if (webhookPath) {
    const fullUrl = `${window.location.origin}${webhookPath}`;
    return (
      <Dialog
        open
        onOpenChange={(o) => !o && onClose()}
        title={t("automation.webhookReadyTitle")}
        closeLabel={t("close")}
        footer={
          <Button variant="primary" onClick={onClose}>
            {t("close")}
          </Button>
        }
      >
        <div className="flex flex-col gap-3">
          <p className="text-ui text-fg-muted">{t("automation.webhookReadyHint")}</p>
          <div className="flex items-center gap-2">
            <Input readOnly value={fullUrl} className="font-mono text-meta" />
            <Button
              variant="secondary"
              size="sm"
              icon={copied ? <Check className="size-4" /> : <Copy className="size-4" />}
              onClick={() => {
                void navigator.clipboard?.writeText(fullUrl);
                setCopied(true);
              }}
            >
              {copied ? t("automation.copied") : t("automation.copyUrl")}
            </Button>
          </div>
        </div>
      </Dialog>
    );
  }

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={editing ? t("automation.editTitle") : t("automation.newTitle")}
      size="lg"
      closeLabel={t("close")}
      footer={
        <div className="flex w-full items-center justify-between gap-2">
          <div>
            {step > 1 ? (
              <Button variant="ghost" onClick={() => setStep((s) => (s === 3 ? 2 : 1))}>
                {t("automation.back")}
              </Button>
            ) : (
              <Button variant="ghost" onClick={onClose}>
                {t("cancel")}
              </Button>
            )}
          </div>
          <div className="flex items-center gap-2">
            {step < 3 ? (
              <Button
                variant="primary"
                disabled={step === 1 ? !step1Valid : !step2Valid}
                onClick={() => setStep((s) => (s === 1 ? 2 : 3))}
              >
                {t("automation.nextStep")}
              </Button>
            ) : (
              <Button variant="primary" disabled={!step1Valid || !step2Valid || !step3Valid} loading={create.isPending || update.isPending} onClick={submit}>
                {editing ? t("saveChanges") : t("automation.save")}
              </Button>
            )}
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        {/* Stepper */}
        <ol className="flex items-center gap-2 text-meta">
          {([1, 2, 3] as const).map((n) => (
            <li
              key={n}
              className={cn(
                "flex-1 rounded-md border px-3 py-1.5 text-center font-semibold",
                step === n ? "border-accent bg-accent-soft text-fg" : step > n ? "border-border bg-surface-sunken text-fg" : "border-border text-fg-muted",
              )}
            >
              {n}. {t(`automation.steps.${n}`)}
            </li>
          ))}
        </ol>

        {step === 1 ? (
          <div className="flex flex-col gap-3">
            <Field label={t("automation.titleLabel")}>
              <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t("automation.titlePlaceholder")} />
            </Field>

            <div role="radiogroup" aria-label={t("when")} className="flex flex-wrap rounded-md border border-border p-0.5">
              {(["schedule", "message", "webhook"] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  role="radio"
                  aria-checked={triggerCategory === k}
                  onClick={() => setTriggerCategory(k)}
                  className={cn("flex-1 rounded-sm px-2.5 py-1 text-ui", triggerCategory === k ? "bg-accent-soft font-semibold text-fg" : "text-fg-muted")}
                >
                  {t(`automation.triggers.${k}`)}
                </button>
              ))}
            </div>

            {triggerCategory === "schedule" ? (
              <>
                <div role="radiogroup" aria-label={t("automation.scheduleKind")} className="flex flex-wrap rounded-md border border-border p-0.5">
                  {scheduleModes.map((m) => (
                    <button
                      key={m}
                      type="button"
                      role="radio"
                      aria-checked={rule.mode === m}
                      onClick={() => rule.mode !== m && setRule(blankRule(m, rule))}
                      className={cn("flex-1 rounded-sm px-2.5 py-1 text-ui", rule.mode === m ? "bg-accent-soft font-semibold text-fg" : "text-fg-muted")}
                    >
                      {t(`modes.${m}`)}
                    </button>
                  ))}
                </div>
                {rule.mode === "once" ? (
                  <div className="flex flex-wrap gap-3">
                    <Field label={t("date")}>
                      <Input type="date" value={rule.date} onChange={(e) => setRulePatch({ date: e.target.value })} className="w-44" />
                    </Field>
                    {timeInput}
                  </div>
                ) : null}
                {rule.mode === "daily" ? (
                  <div className="flex flex-wrap items-end gap-4">
                    {timeInput}
                    <label className="flex h-8 items-center gap-2 text-ui">
                      <Switch checked={rule.workdays} onCheckedChange={(v) => setRulePatch({ workdays: v })} />
                      {t("workdays")}
                    </label>
                  </div>
                ) : null}
                {rule.mode === "weekly" ? (
                  <>
                    <div role="group" aria-label={t("days")} className="flex flex-wrap gap-1">
                      {weekOrder.map((d) => {
                        const on = rule.days.includes(d);
                        return (
                          <button
                            key={d}
                            type="button"
                            aria-pressed={on}
                            onClick={() => setRulePatch({ days: on ? rule.days.filter((x) => x !== d) : [...rule.days, d] })}
                            className={cn("h-8 min-w-10 rounded-md border px-2 text-ui", on ? "border-accent bg-accent-soft font-semibold" : "border-border text-fg-muted")}
                          >
                            {new Date(2026, 9, 25 + d).toLocaleDateString(locale, { weekday: "short" })}
                          </button>
                        );
                      })}
                    </div>
                    {timeInput}
                  </>
                ) : null}
                {rule.mode === "monthly" ? (
                  <div className="flex flex-wrap gap-3">
                    <Field label={t("dayOfMonth")} hint={rule.day > 28 ? t("monthlyHint") : undefined}>
                      <Input type="number" min={1} max={31} value={rule.day} onChange={(e) => setRulePatch({ day: Number(e.target.value) })} className="w-24" />
                    </Field>
                    {timeInput}
                  </div>
                ) : null}
                {rule.mode === "advanced" ? (
                  <Field label={t("cron")} hint={t("cronHint")}>
                    <Input value={rule.cron} onChange={(e) => setRulePatch({ cron: e.target.value })} className="font-mono" spellCheck={false} />
                  </Field>
                ) : null}

                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label={t("timezone")}>
                    <Input list="auto-zones" value={zone} onChange={(e) => setZone(e.target.value)} aria-invalid={!zoneOk} />
                    <datalist id="auto-zones">
                      {allZones.map((z) => (
                        <option key={z} value={z} />
                      ))}
                    </datalist>
                  </Field>
                  <div role="radiogroup" aria-label={t("catchUp")} className="flex flex-col gap-1">
                    <span className="text-meta font-semibold text-fg-muted">{t("catchUp")}</span>
                    <div className="flex gap-3 text-ui">
                      {(["once", "skip"] as const).map((c) => (
                        <label key={c} className="flex items-center gap-1.5">
                          <input type="radio" name="auto_catch_up" checked={catchUp === c} onChange={() => setCatchUp(c)} className="accent-(--color-accent)" />
                          {t(c === "once" ? "catchOnce" : "catchSkip")}
                        </label>
                      ))}
                    </div>
                  </div>
                </div>

                <section aria-live="polite" className="rounded-md border border-border bg-surface-sunken p-3">
                  <p className="font-semibold">
                    {describeRule(rule, t, locale)} ({zone})
                  </p>
                  {preview.isError ? (
                    <p className="mt-1 text-ui text-danger">{t("previewError", { error: preview.error.message })}</p>
                  ) : runs.length ? (
                    <ol className="mt-1 text-ui tabular-nums">
                      {runs.map((r) => (
                        <li key={r}>{fmtRun(r)}</li>
                      ))}
                    </ol>
                  ) : null}
                </section>
              </>
            ) : null}

            {triggerCategory === "message" ? (
              <div className="flex flex-col gap-3">
                <Field label={t("automation.triggerChannel")}>
                  <Select value={effectiveTriggerCh} onChange={(e) => setTriggerChannelId(e.target.value)}>
                    {openChannels.map((c) => (
                      <option key={c.id} value={c.id}>
                        {actors.data ? conversationTitle(c, actors.data, meId) : c.name}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label={t("automation.contains")} hint={t("automation.containsHint")}>
                  <Input value={triggerContains} onChange={(e) => setTriggerContains(e.target.value)} placeholder="ALERT" />
                </Field>
              </div>
            ) : null}

            {triggerCategory === "webhook" ? (
              <p className="rounded-md border border-border bg-surface-sunken p-3 text-ui text-fg-muted">{t("automation.webhookHint")}</p>
            ) : null}
          </div>
        ) : null}

        {step === 2 ? (
          <div className="flex flex-col gap-3">
            <div role="radiogroup" aria-label={t("what")} className="flex flex-wrap rounded-md border border-border p-0.5">
              {(["post_message", "ask_agent", "run_tool"] as const).map((k) => {
                const disabled = k === "run_tool" && !admin;
                return (
                  <button
                    key={k}
                    type="button"
                    role="radio"
                    aria-checked={actionKind === k}
                    disabled={disabled}
                    onClick={() => {
                      if (disabled) return;
                      setActionKind(k);
                      if (k === "run_tool" && selectedConnector && selectedTool && toolInputText === "{}") {
                        setToolInputText(buildInputTemplate(selectedTool.input_schema));
                      }
                    }}
                    className={cn(
                      "flex-1 rounded-sm px-2.5 py-1 text-ui",
                      actionKind === k ? "bg-accent-soft font-semibold text-fg" : "text-fg-muted",
                      disabled && "cursor-not-allowed opacity-50",
                    )}
                  >
                    {t(`automation.actions.${k}`)}
                  </button>
                );
              })}
            </div>
            {!admin ? <p className="text-meta text-fg-subtle">{t("automation.runToolAdminOnly")}</p> : null}

            {actionKind === "post_message" ? (
              <Field label={t("message")}>
                <Textarea rows={4} value={postBody} onChange={(e) => setPostBody(e.target.value)} />
              </Field>
            ) : null}

            {actionKind === "ask_agent" ? (
              <>
                <Field label={t("automation.agent")}>
                  <Select value={effectiveAgent} onChange={(e) => setAgentHandle(e.target.value)}>
                    {agents.map((a) => (
                      <option key={a.id} value={a.handle}>
                        @{a.handle} ({a.display_name || a.handle})
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label={t("automation.prompt")}>
                  <Textarea rows={4} value={agentPrompt} onChange={(e) => setAgentPrompt(e.target.value)} />
                </Field>
              </>
            ) : null}

            {actionKind === "run_tool" ? (
              mcpConnectors.length === 0 ? (
                <p className="rounded-md border border-border bg-surface-sunken p-3 text-ui text-fg-muted">{t("automation.noConnectors")}</p>
              ) : (
                <>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field label={t("automation.connector")}>
                      <Select
                        value={effectiveConnectorSlug}
                        onChange={(e) => {
                          const nextSlug = e.target.value;
                          const nextC = mcpConnectors.find((c) => c.slug === nextSlug);
                          handleToolChange(nextSlug, nextC?.tools[0]?.name ?? "");
                        }}
                      >
                        {mcpConnectors.map((c) => (
                          <option key={c.id} value={c.slug}>
                            {c.title} ({c.slug})
                          </option>
                        ))}
                      </Select>
                    </Field>
                    <Field label={t("automation.tool")}>
                      <Select value={effectiveToolName} onChange={(e) => handleToolChange(effectiveConnectorSlug, e.target.value)}>
                        {(selectedConnector?.tools ?? []).map((tl) => (
                          <option key={tl.name} value={tl.name}>
                            {tl.name}
                          </option>
                        ))}
                      </Select>
                    </Field>
                  </div>
                  {selectedTool ? (
                    <div className="flex flex-wrap items-center gap-2 text-meta text-fg-muted">
                      <Badge tone={selectedTool.effective_risk === "read" ? "success" : "warning"}>{selectedTool.effective_risk}</Badge>
                      <span>{selectedTool.description}</span>
                    </div>
                  ) : null}
                  <Field label={t("automation.toolInput")} hint={t("automation.toolInputHint")}>
                    <Textarea
                      rows={5}
                      value={toolInputText}
                      onChange={(e) => setToolInputText(e.target.value)}
                      className="font-mono text-meta"
                      spellCheck={false}
                      aria-invalid={Boolean(toolValidation.error)}
                    />
                  </Field>
                  {toolValidation.error ? <p className="text-meta text-danger">{toolValidation.error}</p> : null}
                </>
              )
            ) : null}
          </div>
        ) : null}

        {step === 3 ? (
          <div className="flex flex-col gap-3">
            <Field label={t("channel")}>
              <Select value={effectiveOutputCh} onChange={(e) => setOutputChannelId(e.target.value)}>
                {openChannels.map((c) => (
                  <option key={c.id} value={c.id}>
                    {actors.data ? conversationTitle(c, actors.data, meId) : c.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t("automation.threadOptional")} hint={t("automation.threadHint")}>
              <Input value={outputThreadId} onChange={(e) => setOutputThreadId(e.target.value)} placeholder="UUID" className="font-mono text-meta" />
            </Field>
            <section className="rounded-md border border-border bg-surface-sunken p-3 text-ui">
              <p className="font-semibold">{title}</p>
              <p className="text-meta text-fg-muted">
                {triggerCategory === "schedule"
                  ? `${describeRule(rule, t, locale)} (${zone})`
                  : triggerCategory === "message"
                    ? t("automation.triggers.message")
                    : t("automation.triggers.webhook")}{" "}
                → {t(`automation.actions.${actionKind}`)}
              </p>
            </section>
          </div>
        ) : null}
      </div>
    </Dialog>
  );
}
