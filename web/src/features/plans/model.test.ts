// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import {
  changeKindByBlock,
  chaptersOf,
  filterChangedBlocks,
  invalidTailRevision,
  planStateTone,
  quoteReference,
} from "./model";
import type { PlanBlock, PlanDetail } from "./api";

const blk = (
  id: string,
  number: string,
  kind: PlanBlock["kind"] = "paragraph",
  chapter = 1,
  text = "Hello world",
): PlanBlock => ({
  id,
  number,
  kind,
  chapter,
  text,
});

test("quoteReference formats block ref and truncates long snippets", () => {
  expect(
    quoteReference("P-12", {
      number: "4.2",
      ref: "K1",
      text: "Line   one\nline two",
    }),
  ).toBe("> [P-12 §4.2 (K1)] Line one line two\n\n");
  const longText = "a".repeat(200);
  const q = quoteReference("P-3", { number: "1.1", text: longText }, 20);
  expect(q).toBe(`> [P-3 §1.1] ${"a".repeat(19)}…\n\n`);
});

test("changeKindByBlock and filterChangedBlocks keep changed blocks with their chapters", () => {
  const blocks: PlanBlock[] = [
    blk("c1", "1", "chapter", 1, "Intro"),
    blk("p1", "1.1", "paragraph", 1, "Unchanged"),
    blk("c2", "2", "chapter", 2, "Scope"),
    blk("p2", "2.1", "requirement", 2, "Changed requirement"),
  ];
  const map = changeKindByBlock([{ kind: "added", block: blocks[3]! }]);
  expect(map.get("p2")).toBe("added");
  const filtered = filterChangedBlocks(blocks, new Set(map.keys()));
  expect(filtered.map((b) => b.id)).toEqual(["c2", "p2"]);
  expect(chaptersOf(blocks).map((b) => b.id)).toEqual(["c1", "c2"]);
});

test("invalidTailRevision returns latest invalid revision only when newer than valid", () => {
  const rev = (revision: number, valid: boolean) => ({
    revision,
    commit_sha: "abc",
    valid,
    problems: [],
    submitted_by: "u1",
    created_at: "",
  });
  const base: PlanDetail = {
    plan: {
      id: "p1",
      number: 1,
      ref: "P-1",
      title: "Plan",
      slug: "plan",
      state: "draft",
      channel_id: "c1",
      thread_root_id: "m1",
      file_path: "f",
      plan_branch: "b",
      created_by: "u1",
      created_at: "",
      updated_at: "",
    },
    not_ready: [],
    pending_delete_requests: 0,
  };
  expect(
    invalidTailRevision({
      ...base,
      last_revision: rev(2, false),
      valid_revision: rev(1, true),
    })?.revision,
  ).toBe(2);
  expect(
    invalidTailRevision({
      ...base,
      last_revision: rev(2, true),
      valid_revision: rev(2, true),
    }),
  ).toBeUndefined();
});

test("planStateTone maps lifecycle states to design tokens", () => {
  expect(planStateTone("draft")).toBe("info");
  expect(planStateTone("ready")).toBe("success");
  expect(planStateTone("paused")).toBe("warning");
  expect(planStateTone("cancelled")).toBe("danger");
});
