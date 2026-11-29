// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useEffect, useMemo, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { ArrowLeft, ArrowRight, Columns2, Link2, Maximize2, Plus, Save, X } from "lucide-react";
import { useLocalStorage, useWidth } from "@/shared/hooks";
import { ActivePaneContext, cn } from "@/shared/lib";
import {
  MAX_COLUMNS,
  MAX_PRESET_NAME,
  ThreadHostContext,
  emptySplit,
  hasConversation,
  parsePresets,
  splitFromParam,
  splitToParam,
  withPreset,
  withoutPreset,
  type SplitAction,
  type SplitColumn,
  type SplitPreset,
  type ThreadHost,
} from "@/shared/panes";
import { Button, IconButton, Input, Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger, Popover, PopoverContent, PopoverTrigger, toast } from "@/shared/ui";
import { ConversationView, ThreadPane, useConversationOrder } from "@/features/conversation";
import { LAST_KEY, PRESETS_KEY, focusColumn, splitHref, useSplit, useSplitFocus } from "./useSplit";

/**
 * The split view (/split?cols=…): conversations side by side, each column
 * with its own open threads. Wide screens show every column; narrower ones
 * one column at a time with tabs. The focused column holds the shortcuts
 * and takes a conversation picked in the sidebar.
 */
export default function SplitPage() {
  const { t } = useTranslation("layout");
  const navigate = useNavigate();
  const { state, raw, dispatch } = useSplit();
  const [last, setLast] = useLocalStorage<string | null>(LAST_KEY, null);
  const focus = Math.min(useSplitFocus((s) => s.col), state.cols.length - 1);
  const width = useWidth();
  const rows = useConversationOrder();
  const titles = useMemo(() => new Map(rows.map((r) => [r.channel.id, r.title])), [rows]);

  // No layout in the address: the last one (or two empty columns), without a history entry.
  useEffect(() => {
    if (raw !== null) return;
    const cols = typeof last === "string" && hasConversation(splitFromParam(last)) ? last : splitToParam(emptySplit());
    void navigate(splitHref(splitToParam(splitFromParam(cols))), { replace: true });
  }, [raw, last, navigate]);
  // Remember the layout for the sidebar entry.
  const current = splitToParam(state);
  useEffect(() => {
    if (raw !== null && hasConversation(state) && current !== last) setLast(current);
  }, [raw, state, current, last, setLast]);

  const title = (c: SplitColumn) => (c.channel ? (titles.get(c.channel) ?? t("split.loading")) : t("split.empty"));
  const wide = width === "wide";
  const shown = wide ? state.cols.map((c, i) => [c, i] as const) : state.cols.flatMap((c, i) => (i === focus ? [[c, i] as const] : []));

  return (
    <div className="flex h-full min-h-0 flex-col">
      <Toolbar current={current} count={state.cols.length} dispatch={dispatch} />
      {!wide && state.cols.length > 1 ? (
        <div role="tablist" aria-label={t("split.columns")} className="flex shrink-0 gap-1 overflow-x-auto border-b border-border bg-surface px-2 py-1">
          {state.cols.map((c, i) => (
            <button
              key={i}
              type="button"
              role="tab"
              aria-selected={i === focus}
              onClick={() => focusColumn(i)}
              className={cn("h-7 max-w-48 shrink-0 truncate rounded-md px-2 text-ui text-fg-muted hover:bg-surface-sunken", i === focus && "bg-accent-soft font-semibold text-fg")}
            >
              {title(c)}
            </button>
          ))}
        </div>
      ) : null}
      <div className="flex min-h-0 flex-1">
        {shown.map(([c, i]) => (
          <Column key={c.channel ?? `empty-${i}`} col={c} index={i} count={state.cols.length} focused={i === focus} marked={wide && state.cols.length > 1 && i === focus} narrow={width === "narrow"} dispatch={dispatch} label={title(c)} />
        ))}
      </div>
    </div>
  );
}

function Column({ col, index, count, focused, marked, narrow, dispatch, label }: {
  col: SplitColumn;
  index: number;
  count: number;
  focused: boolean;
  marked: boolean;
  narrow: boolean;
  dispatch: (a: SplitAction) => void;
  label: string;
}) {
  const host = useMemo<ThreadHost>(
    () => ({
      open: (rootId) => dispatch({ type: "openThread", col: index, rootId }),
      close: (rootId) => dispatch({ type: "closeThread", col: index, rootId }),
      restore: false,
    }),
    [dispatch, index],
  );
  // A phone swipes between the conversation and its threads; wider screens show them side by side.
  const pane = narrow ? "w-full shrink-0 snap-start" : "min-w-0";
  return (
    <ActivePaneContext.Provider value={focused}>
      <ThreadHostContext.Provider value={host}>
        <section
          aria-label={label}
          data-focused={focused || undefined}
          onPointerDownCapture={() => focusColumn(index)}
          onFocusCapture={() => focusColumn(index)}
          className={cn("relative flex min-w-0 flex-1 basis-0 border-r border-border last:border-r-0", narrow ? "snap-x snap-mandatory overflow-x-auto" : "overflow-x-auto")}
        >
          {marked ? <span aria-hidden className="pointer-events-none absolute inset-x-0 top-0 z-(--z-pane) h-0.5 bg-accent" /> : null}
          <div className={cn(pane, "h-full", !narrow && "min-w-[300px] flex-[3_1_0%]")}>
            {col.channel ? (
              <ConversationView channelId={col.channel} headerExtra={<ColumnMenu channelId={col.channel} index={index} count={count} dispatch={dispatch} />} />
            ) : (
              <ChannelPicker index={index} count={count} dispatch={dispatch} />
            )}
          </div>
          {col.threads.map((rootId) => (
            <div key={rootId} className={cn(pane, "h-full border-l border-border bg-surface", !narrow && "min-w-[280px] flex-[2_1_0%]")}>
              <ThreadPane rootId={rootId} />
            </div>
          ))}
        </section>
      </ThreadHostContext.Provider>
    </ActivePaneContext.Provider>
  );
}

function ColumnMenu({ channelId, index, count, dispatch }: { channelId: string; index: number; count: number; dispatch: (a: SplitAction) => void }) {
  const { t } = useTranslation("layout");
  const navigate = useNavigate();
  return (
    <Menu>
      <MenuTrigger asChild>
        <IconButton size="sm" label={t("split.columnMenu")} icon={<Columns2 className="size-4" />} />
      </MenuTrigger>
      <MenuContent>
        <MenuItem icon={<ArrowLeft className="size-4" />} disabled={index === 0} onSelect={() => dispatch({ type: "moveColumn", col: index, dir: -1 })}>
          {t("split.moveLeft")}
        </MenuItem>
        <MenuItem icon={<ArrowRight className="size-4" />} disabled={index === count - 1} onSelect={() => dispatch({ type: "moveColumn", col: index, dir: 1 })}>
          {t("split.moveRight")}
        </MenuItem>
        <MenuItem icon={<Maximize2 className="size-4" />} onSelect={() => void navigate(`/c/${channelId}`)}>
          {t("split.openFull")}
        </MenuItem>
        <MenuSeparator />
        <MenuItem icon={<X className="size-4" />} onSelect={() => dispatch({ type: "closeColumn", col: index })}>
          {t("split.closeColumn")}
        </MenuItem>
      </MenuContent>
    </Menu>
  );
}

/** An empty column: pick its conversation here (or in the sidebar). */
function ChannelPicker({ index, count, dispatch }: { index: number; count: number; dispatch: (a: SplitAction) => void }) {
  const { t } = useTranslation("layout");
  const rows = useConversationOrder();
  const { state } = useSplit();
  const [q, setQ] = useState("");
  const shown = new Set(state.cols.map((c) => c.channel));
  const needle = q.trim().toLowerCase();
  const list = rows.filter((r) => !needle || r.title.toLowerCase().includes(needle));
  return (
    <div className="flex h-full min-h-0 flex-col bg-bg">
      <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border bg-surface px-4">
        <h2 className="flex-1 truncate text-title font-semibold">{t("split.pick")}</h2>
        {count > 1 ? <IconButton size="sm" label={t("split.closeColumn")} icon={<X className="size-4" />} onClick={() => dispatch({ type: "closeColumn", col: index })} /> : null}
      </header>
      <div className="flex min-h-0 flex-1 flex-col gap-2 p-4">
        <p className="text-ui text-fg-muted">{t("split.pickHint")}</p>
        <Input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("split.filter")} aria-label={t("split.filter")} />
        <ul className="min-h-0 flex-1 overflow-y-auto">
          {list.map((r) => {
            const taken = shown.has(r.channel.id);
            return (
              <li key={r.channel.id}>
                <button
                  type="button"
                  disabled={taken}
                  onClick={() => dispatch({ type: "setChannel", col: index, channelId: r.channel.id })}
                  className="flex h-8 w-full items-center gap-2 rounded-md px-2 text-left text-ui text-fg hover:bg-surface-sunken disabled:cursor-default disabled:text-fg-subtle disabled:hover:bg-transparent"
                >
                  <span className="min-w-0 flex-1 truncate">{r.channel.kind === "dm" ? r.title : `# ${r.title}`}</span>
                  {taken ? <span className="shrink-0 text-meta">{t("split.alreadyOpen")}</span> : null}
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}

/** The bar above the columns: saved layouts, save, copy link, add a column. */
function Toolbar({ current, count, dispatch }: { current: string; count: number; dispatch: (a: SplitAction) => void }) {
  const { t } = useTranslation("layout");
  const navigate = useNavigate();
  const [stored, setStored] = useLocalStorage<unknown>(PRESETS_KEY, []);
  const presets = useMemo(() => parsePresets(stored), [stored]);
  const setPresets = (list: SplitPreset[]) => setStored(list);
  const copy = () =>
    navigator.clipboard.writeText(window.location.href).then(
      () => toast(t("split.linkCopied")),
      () => toast(t("split.copyFailed"), { tone: "danger" }),
    );
  return (
    <div className="flex h-10 shrink-0 items-center gap-2 border-b border-border bg-surface px-3">
      <Columns2 aria-hidden className="size-4 shrink-0 text-fg-subtle" />
      <h1 className="shrink-0 text-ui font-semibold max-md:sr-only">{t("split.title")}</h1>
      <ul aria-label={t("split.presets")} className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
        {presets.map((p) => (
          <li key={p.name} className={cn("flex shrink-0 items-center rounded-md border border-border", p.cols === current && "border-accent bg-accent-soft")}>
            <button type="button" aria-pressed={p.cols === current} onClick={() => void navigate(splitHref(p.cols))} className="h-6 max-w-40 truncate pr-1 pl-2 text-meta font-medium text-fg">
              {p.name}
            </button>
            <button
              type="button"
              aria-label={t("split.deletePreset", { name: p.name })}
              title={t("split.deletePreset", { name: p.name })}
              onClick={() => setPresets(withoutPreset(presets, p.name))}
              className="grid h-6 w-5 place-items-center rounded-r-md text-fg-subtle hover:text-fg"
            >
              <X aria-hidden className="size-3" />
            </button>
          </li>
        ))}
      </ul>
      <SavePreset
        disabled={!hasConversation(splitFromParam(current))}
        initial={presets.find((p) => p.cols === current)?.name ?? ""}
        onSave={(name) => {
          setPresets(withPreset(presets, name, current));
          toast(t("split.saved", { name: name.trim() }));
        }}
      />
      <IconButton size="sm" label={t("split.copyLink")} icon={<Link2 className="size-4" />} onClick={() => void copy()} />
      <IconButton size="sm" label={t("split.addColumn")} icon={<Plus className="size-4" />} disabled={count >= MAX_COLUMNS} onClick={() => dispatch({ type: "addColumn" })} />
    </div>
  );
}

function SavePreset({ disabled, initial, onSave }: { disabled: boolean; initial: string; onSave: (name: string) => void }) {
  const { t } = useTranslation("layout");
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(initial);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    onSave(name);
    setOpen(false);
  };
  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        setOpen(o);
        if (o) setName(initial);
      }}
    >
      <PopoverTrigger asChild>
        <Button size="sm" variant="ghost" icon={<Save className="size-4" />} disabled={disabled} aria-label={t("split.save")} title={t("split.save")}>
          <span className="max-md:hidden">{t("split.save")}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent label={t("split.save")} align="end" className="w-72">
        <form onSubmit={submit} className="flex flex-col gap-2">
          <label className="text-ui font-medium" htmlFor="split-preset-name">
            {t("split.presetName")}
          </label>
          <Input id="split-preset-name" autoFocus maxLength={MAX_PRESET_NAME} value={name} onChange={(e) => setName(e.target.value)} placeholder={t("split.presetPlaceholder")} />
          <p className="text-meta text-fg-muted">{t("split.saveHint")}</p>
          <Button type="submit" size="sm" variant="primary" disabled={!name.trim()}>
            {t("split.save")}
          </Button>
        </form>
      </PopoverContent>
    </Popover>
  );
}
