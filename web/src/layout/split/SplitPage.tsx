// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type FormEvent, type KeyboardEvent, type PointerEvent as RPointerEvent, type RefObject } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { ArrowLeft, ArrowRight, Ban, Columns2, Link2, Maximize2, MessageSquare, MessagesSquare, Palette, PanelTop, Plus, Save, X } from "lucide-react";
import { useLocalStorage, useWidth } from "@/shared/hooks";
import { ActivePaneContext, cn, hueVar, hues, isHue } from "@/shared/lib";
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
import { Button, IconButton, Input, Menu, MenuContent, MenuItem, MenuRadioGroup, MenuRadioItem, MenuSeparator, MenuSub, MenuTrigger, Popover, PopoverContent, PopoverTrigger, toast } from "@/shared/ui";
import { ConversationView, ThreadPane, useConversationOrder, useThread } from "@/features/conversation";
import { MAX_THREAD_SHARE, MIN_THREAD_SHARE, clampShare, parseLooks, threadMode, threadShare, withLook, type ColumnLook, type LookPatch, type ThreadMode } from "./look";
import { LAST_KEY, LOOKS_KEY, PRESETS_KEY, focusColumn, splitHref, useSplit, useSplitFocus } from "./useSplit";

/**
 * The split view (/split?cols=…): conversations side by side, each column
 * with its own open threads. Wide screens show every column; narrower ones
 * one column at a time with tabs. The focused column holds the shortcuts
 * and takes a conversation picked in the sidebar. Each column opens its
 * threads beside the conversation (the edge between them drags) or over
 * the whole column, and may have a colour of its own (see look.ts).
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
  const [storedLooks, setStoredLooks] = useLocalStorage<unknown>(LOOKS_KEY, {});
  const looks = useMemo(() => parseLooks(storedLooks), [storedLooks]);
  const setLook = useCallback((channelId: string, patch: LookPatch) => setStoredLooks(withLook(looks, channelId, patch)), [looks, setStoredLooks]);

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
  const framed = wide && state.cols.length > 1;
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
              {c.channel && looks[c.channel]?.hue ? <span aria-hidden className="mr-1.5 inline-block size-2 rounded-full" style={{ background: hueVar(looks[c.channel]?.hue) }} /> : null}
              {title(c)}
            </button>
          ))}
        </div>
      ) : null}
      <div className={cn("flex min-h-0 flex-1", framed && "gap-1.5 bg-border p-1.5")}>
        {shown.map(([c, i]) => (
          <Column
            key={c.channel ?? `empty-${i}`}
            col={c}
            index={i}
            count={state.cols.length}
            visible={shown.length}
            focused={i === focus}
            framed={framed}
            narrow={width === "narrow"}
            dispatch={dispatch}
            label={title(c)}
            look={c.channel ? looks[c.channel] : undefined}
            setLook={setLook}
          />
        ))}
      </div>
    </div>
  );
}

function Column({
  col,
  index,
  count,
  visible,
  focused,
  framed,
  narrow,
  dispatch,
  label,
  look,
  setLook,
}: {
  col: SplitColumn;
  index: number;
  count: number;
  /** Columns on screen at once (the narrower screens show one at a time). */
  visible: number;
  focused: boolean;
  /** Several columns side by side: each is a card with its own frame. */
  framed: boolean;
  narrow: boolean;
  dispatch: (a: SplitAction) => void;
  label: string;
  look: ColumnLook | undefined;
  setLook: (channelId: string, patch: LookPatch) => void;
}) {
  const { t } = useTranslation("layout");
  // A phone swipes between the conversation and its threads, whatever the mode.
  const mode = narrow ? "side" : threadMode(look, visible);
  // Full mode shows one thing at a time: the conversation (null) or one of its threads.
  const [view, setView] = useState<string | null>(() => col.threads.at(-1) ?? null);
  const shownThread = view !== null && col.threads.includes(view) ? view : null;
  const channelId = col.channel;
  const host = useMemo<ThreadHost>(
    () => ({
      open: (rootId) => {
        dispatch({ type: "openThread", col: index, rootId });
        setView(rootId);
      },
      close: (rootId) => dispatch({ type: "closeThread", col: index, rootId }),
      restore: false,
      actions: (rootId) =>
        narrow || !channelId ? null : mode === "full" ? (
          <>
            <IconButton size="sm" label={t("split.backToConversation")} icon={<ArrowLeft className="size-4" />} onClick={() => setView(null)} />
            <IconButton size="sm" label={t("split.threadSide")} icon={<Columns2 className="size-4" />} onClick={() => setLook(channelId, { mode: "side" })} />
          </>
        ) : (
          <IconButton
            size="sm"
            label={t("split.threadFull")}
            icon={<Maximize2 className="size-4" />}
            onClick={() => {
              setLook(channelId, { mode: "full" });
              setView(rootId);
            }}
          />
        ),
    }),
    [dispatch, index, narrow, channelId, mode, setLook, t],
  );
  const color = hueVar(look?.hue) ?? "var(--color-accent)";
  const bar = framed && (focused || look?.hue !== undefined);
  return (
    <ActivePaneContext.Provider value={focused}>
      <ThreadHostContext.Provider value={host}>
        <section
          aria-label={label}
          data-focused={focused || undefined}
          data-mode={col.threads.length ? mode : undefined}
          onPointerDownCapture={() => focusColumn(index)}
          onFocusCapture={() => focusColumn(index)}
          style={{ "--col": color } as CSSProperties}
          className={cn("relative flex min-w-0 flex-1 basis-0 flex-col bg-bg", framed ? cn("overflow-hidden rounded-md", focused ? "ring-2 ring-(--col)" : "ring-1 ring-border-strong/40") : "border-r border-border last:border-r-0")}
        >
          {bar ? <span aria-hidden data-testid="column-bar" className="h-1 shrink-0 bg-(--col)" /> : null}
          {col.channel && mode === "full" && col.threads.length ? <ViewTabs label={label} threads={col.threads} shown={shownThread} onShow={setView} /> : null}
          <ColumnBody col={col} index={index} count={count} narrow={narrow} mode={mode} shownThread={shownThread} dispatch={dispatch} look={look} setLook={setLook} />
        </section>
      </ThreadHostContext.Provider>
    </ActivePaneContext.Provider>
  );
}

function ColumnBody({
  col,
  index,
  count,
  narrow,
  mode,
  shownThread,
  dispatch,
  look,
  setLook,
}: {
  col: SplitColumn;
  index: number;
  count: number;
  narrow: boolean;
  mode: ThreadMode;
  shownThread: string | null;
  dispatch: (a: SplitAction) => void;
  look: ColumnLook | undefined;
  setLook: (channelId: string, patch: LookPatch) => void;
}) {
  const row = useRef<HTMLDivElement>(null);
  // The threads' part while dragging; stored when the drag ends.
  const [dragged, setDragged] = useState<number | null>(null);
  const share = dragged ?? threadShare(look);
  if (!col.channel) {
    return (
      <div className="min-h-0 flex-1">
        <ChannelPicker index={index} count={count} dispatch={dispatch} />
      </div>
    );
  }
  const channelId = col.channel;
  const conversation = <ConversationView channelId={channelId} headerExtra={<ColumnMenu channelId={channelId} index={index} count={count} mode={mode} look={look} setLook={setLook} dispatch={dispatch} />} />;

  if (narrow) {
    // A phone swipes between the conversation and its threads.
    return (
      <div className="flex min-h-0 flex-1 snap-x snap-mandatory overflow-x-auto">
        <div className="h-full w-full shrink-0 snap-start">{conversation}</div>
        {col.threads.map((rootId) => (
          <div key={rootId} className="h-full w-full shrink-0 snap-start border-l border-border bg-surface">
            <ThreadPane rootId={rootId} />
          </div>
        ))}
      </div>
    );
  }
  if (mode === "full") {
    // One at a time; the others stay mounted (hidden) so drafts and scroll positions survive.
    return (
      <div className="relative min-h-0 flex-1">
        <div hidden={shownThread !== null} className="h-full">
          {conversation}
        </div>
        {col.threads.map((rootId) => (
          <div key={rootId} hidden={rootId !== shownThread} className="h-full bg-surface">
            <ThreadPane rootId={rootId} />
          </div>
        ))}
      </div>
    );
  }
  return (
    <div ref={row} className="flex min-h-0 flex-1 overflow-x-auto">
      <div className="h-full min-w-[200px]" style={{ flex: `${col.threads.length ? 1 - share : 1} 1 0%` }}>
        {conversation}
      </div>
      {col.threads.length ? <ShareHandle row={row} share={share} onDrag={setDragged} onSet={(next) => setLook(channelId, { share: next })} /> : null}
      {col.threads.map((rootId) => (
        <div key={rootId} className="h-full min-w-[200px] border-l border-border bg-surface" style={{ flex: `${share / col.threads.length} 1 0%` }}>
          <ThreadPane rootId={rootId} />
        </div>
      ))}
    </div>
  );
}

const SHARE_STEP = 0.05;

/** The edge between a conversation and its threads: drag it (or use the arrow keys) to share the column. */
function ShareHandle({ row, share, onDrag, onSet }: { row: RefObject<HTMLDivElement | null>; share: number; onDrag: (share: number | null) => void; onSet: (share: number | null) => void }) {
  const { t } = useTranslation("layout");
  const onPointerDown = (e: RPointerEvent<HTMLDivElement>) => {
    const rect = row.current?.getBoundingClientRect();
    if (e.button !== 0 || !rect || rect.width <= 0) return;
    e.preventDefault();
    const target = e.currentTarget;
    let last = share;
    target.setPointerCapture(e.pointerId);
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
    const move = (ev: PointerEvent) => {
      last = clampShare((rect.right - ev.clientX) / rect.width);
      onDrag(last);
    };
    const up = () => {
      target.removeEventListener("pointermove", move);
      target.removeEventListener("pointerup", up);
      target.removeEventListener("pointercancel", up);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
      if (last !== share) onSet(last);
      onDrag(null);
    };
    target.addEventListener("pointermove", move);
    target.addEventListener("pointerup", up);
    target.addEventListener("pointercancel", up);
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const next = e.key === "ArrowLeft" ? share + SHARE_STEP : e.key === "ArrowRight" ? share - SHARE_STEP : e.key === "Home" ? MAX_THREAD_SHARE : e.key === "End" ? MIN_THREAD_SHARE : null;
    if (next === null) return;
    e.preventDefault();
    onSet(clampShare(next));
  };
  const percent = Math.round(share * 100);
  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={t("split.threadWidth")}
      aria-valuenow={percent}
      aria-valuemin={Math.round(MIN_THREAD_SHARE * 100)}
      aria-valuemax={Math.round(MAX_THREAD_SHARE * 100)}
      aria-valuetext={t("split.threadWidthValue", { percent })}
      tabIndex={0}
      title={t("split.threadWidthHint")}
      onPointerDown={onPointerDown}
      onKeyDown={onKeyDown}
      onDoubleClick={() => onSet(null)}
      className="relative z-(--z-pane) -mx-0.75 w-1.5 shrink-0 cursor-col-resize touch-none transition-colors hover:bg-accent/40 focus-visible:bg-accent/60 focus-visible:outline-none"
    />
  );
}

/** Full mode: switch between the conversation and its threads. */
function ViewTabs({ label, threads, shown, onShow }: { label: string; threads: string[]; shown: string | null; onShow: (rootId: string | null) => void }) {
  const { t } = useTranslation("layout");
  const tab = (selected: boolean) => cn("flex h-7 max-w-48 min-w-0 shrink items-center gap-1.5 rounded-md px-2 text-ui text-fg-muted hover:bg-surface-sunken", selected && "bg-accent-soft font-semibold text-fg");
  return (
    <div role="tablist" aria-label={t("split.views")} className="flex shrink-0 items-center gap-1 overflow-x-auto border-b border-border bg-surface px-2 py-1">
      <button type="button" role="tab" aria-selected={shown === null} onClick={() => onShow(null)} className={tab(shown === null)}>
        <MessageSquare aria-hidden className="size-3.5 shrink-0" />
        <span className="truncate">{label}</span>
      </button>
      {threads.map((rootId, i) => (
        <button key={rootId} type="button" role="tab" aria-selected={shown === rootId} onClick={() => onShow(rootId)} className={tab(shown === rootId)}>
          <MessagesSquare aria-hidden className="size-3.5 shrink-0" />
          <ThreadLabel rootId={rootId} fallback={threads.length > 1 ? t("split.threadN", { n: i + 1 }) : t("split.thread")} />
        </button>
      ))}
    </div>
  );
}

/** A thread's tab: the start of its first message. */
function ThreadLabel({ rootId, fallback }: { rootId: string; fallback: string }) {
  const thread = useThread(rootId);
  const text = thread.data?.root?.body?.replace(/\s+/g, " ").trim().slice(0, 60);
  return <span className="truncate">{text || fallback}</span>;
}

function ColumnMenu({
  channelId,
  index,
  count,
  mode,
  look,
  setLook,
  dispatch,
}: {
  channelId: string;
  index: number;
  count: number;
  mode: ThreadMode;
  look: ColumnLook | undefined;
  setLook: (channelId: string, patch: LookPatch) => void;
  dispatch: (a: SplitAction) => void;
}) {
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
        {mode === "full" ? (
          <MenuItem icon={<Columns2 className="size-4" />} onSelect={() => setLook(channelId, { mode: "side" })}>
            {t("split.threadsSide")}
          </MenuItem>
        ) : (
          <MenuItem icon={<PanelTop className="size-4" />} onSelect={() => setLook(channelId, { mode: "full" })}>
            {t("split.threadsFull")}
          </MenuItem>
        )}
        <MenuSub label={t("split.color")} icon={<Palette className="size-4" style={{ color: hueVar(look?.hue) }} />}>
          <MenuRadioGroup value={look?.hue ?? ""} onValueChange={(v) => setLook(channelId, { hue: isHue(v) ? v : null })}>
            <MenuRadioItem value="" icon={<Ban className="size-4 text-fg-subtle" />}>
              {t("split.noColor")}
            </MenuRadioItem>
            {hues.map((h) => (
              <MenuRadioItem key={h} value={h} icon={<span aria-hidden className="size-4 rounded-full" style={{ background: hueVar(h) }} />}>
                {t(`split.hues.${h}`)}
              </MenuRadioItem>
            ))}
          </MenuRadioGroup>
        </MenuSub>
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
