// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import {
  MAX_COLUMNS,
  MAX_COLUMN_THREADS,
  MAX_PRESETS,
  emptySplit,
  hasConversation,
  parsePresets,
  placeChannel,
  reduceSplit,
  splitFromParam,
  splitToParam,
  withPreset,
  withoutPreset,
  type SplitState,
} from "./split";

const A = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b";
const B = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c";
const C = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5d";
const T1 = "0190a1b2-0000-7000-8000-000000000001";
const T2 = "0190a1b2-0000-7000-8000-000000000002";
const T3 = "0190a1b2-0000-7000-8000-000000000003";

const two = (): SplitState => ({ cols: [{ channel: A, threads: [] }, { channel: B, threads: [] }] });

test("the URL form round-trips, with empty columns", () => {
  const s: SplitState = { cols: [{ channel: A, threads: [T1, T2] }, { channel: null, threads: [] }, { channel: B, threads: [] }] };
  const raw = splitToParam(s);
  expect(raw).toBe(`${A}.${T1}.${T2}~~${B}`);
  expect(splitFromParam(raw)).toEqual(s);
});

test("no parameter means two empty columns; an empty one means one", () => {
  expect(splitFromParam(null)).toEqual(emptySplit());
  expect(splitFromParam("")).toEqual({ cols: [{ channel: null, threads: [] }] });
});

test("reading enforces the rules: column and thread caps, no repeated conversation, no junk", () => {
  const many = [A, B, C, A].join("~");
  expect(splitFromParam(many).cols).toHaveLength(MAX_COLUMNS);
  expect(splitFromParam(`${A}~${A}`).cols[1]).toEqual({ channel: null, threads: [] });
  expect(splitFromParam(`${A}.${T1}.${T2}.${T3}.${T1}`).cols[0]!.threads).toEqual([T2, T3].slice(-MAX_COLUMN_THREADS));
  expect(splitFromParam(`<script>~${B}.bad/id`)).toEqual({ cols: [{ channel: null, threads: [] }, { channel: B, threads: [] }] });
});

test("opening threads: at most two per column, the oldest goes; reopening is a no-op", () => {
  let s = two();
  s = reduceSplit(s, { type: "openThread", col: 0, rootId: T1 });
  s = reduceSplit(s, { type: "openThread", col: 0, rootId: T2 });
  const same = reduceSplit(s, { type: "openThread", col: 0, rootId: T2 });
  expect(same).toBe(s);
  s = reduceSplit(s, { type: "openThread", col: 0, rootId: T3 });
  expect(s.cols[0]!.threads).toEqual([T2, T3]);
  expect(s.cols[1]!.threads).toEqual([]);
  s = reduceSplit(s, { type: "closeThread", col: 0, rootId: T2 });
  expect(s.cols[0]!.threads).toEqual([T3]);
});

test("an empty column has no threads", () => {
  const s = emptySplit();
  expect(reduceSplit(s, { type: "openThread", col: 0, rootId: T1 })).toBe(s);
});

test("changing a column's conversation closes its threads; a conversation shown elsewhere is refused", () => {
  let s = reduceSplit(two(), { type: "openThread", col: 0, rootId: T1 });
  const refused = reduceSplit(s, { type: "setChannel", col: 0, channelId: B });
  expect(refused).toBe(s);
  s = reduceSplit(s, { type: "setChannel", col: 0, channelId: C });
  expect(s.cols[0]).toEqual({ channel: C, threads: [] });
});

test("columns: add up to the cap, move, close; the last one stays (empty)", () => {
  let s = reduceSplit(two(), { type: "addColumn" });
  expect(s.cols).toHaveLength(3);
  expect(reduceSplit(s, { type: "addColumn" })).toBe(s);
  s = reduceSplit(s, { type: "moveColumn", col: 0, dir: 1 });
  expect(s.cols.map((c) => c.channel)).toEqual([B, A, null]);
  expect(reduceSplit(s, { type: "moveColumn", col: 0, dir: -1 })).toBe(s);
  s = reduceSplit(s, { type: "closeColumn", col: 2 });
  s = reduceSplit(s, { type: "closeColumn", col: 0 });
  s = reduceSplit(s, { type: "closeColumn", col: 0 });
  expect(s).toEqual({ cols: [{ channel: null, threads: [] }] });
  expect(hasConversation(s)).toBe(false);
});

test("a conversation from the sidebar: its own column, else the first empty one, else the focused one", () => {
  expect(placeChannel(two(), 0, B)).toEqual({ state: two(), col: 1 });
  const withEmpty: SplitState = { cols: [{ channel: A, threads: [T1] }, { channel: null, threads: [] }] };
  expect(placeChannel(withEmpty, 0, C)).toEqual({ state: { cols: [{ channel: A, threads: [T1] }, { channel: C, threads: [] }] }, col: 1 });
  const placed = placeChannel(two(), 1, C);
  expect(placed.col).toBe(1);
  expect(placed.state.cols.map((c) => c.channel)).toEqual([A, C]);
});

test("saved layouts: same name overwrites in place, a new one goes last, capped; junk dropped", () => {
  let list = withPreset([], "dev", "a");
  list = withPreset(list, "  ops ", "b");
  list = withPreset(list, "dev", "c");
  expect(list).toEqual([
    { name: "dev", cols: "c" },
    { name: "ops", cols: "b" },
  ]);
  expect(withPreset(list, "   ", "x")).toBe(list);
  expect(withoutPreset(list, "dev")).toEqual([{ name: "ops", cols: "b" }]);
  for (let i = 0; i < MAX_PRESETS + 5; i++) list = withPreset(list, `p${i}`, "x");
  expect(list).toHaveLength(MAX_PRESETS);
  expect(list.at(-1)!.name).toBe(`p${MAX_PRESETS + 4}`);

  expect(parsePresets("nope")).toEqual([]);
  expect(parsePresets([{ name: "ok", cols: A }, { name: "", cols: A }, { name: "ok", cols: B }, 3, { name: "x" }])).toEqual([{ name: "ok", cols: A }]);
});
