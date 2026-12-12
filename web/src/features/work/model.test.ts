// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { Actor } from "@/features/identity";
import type { PlanBlock } from "@/features/plans";
import type { WorkItem } from "./api";
import {
  actorLabel,
  formatDurationMs,
  formatElapsed,
  groupByWave,
  resolveRefBlocks,
  reviewSummary,
  testSummary,
  workStateTone,
} from "./model";

function makeItem(overrides: Partial<WorkItem> = {}): WorkItem {
  return {
    id: "w1",
    plan_id: "p1",
    ref: "P-1/1",
    number: 1,
    title: "Task 1",
    description: "Desc",
    state: "new",
    size: "S",
    wave: 1,
    skip_test: false,
    test_kind: "api",
    environment: "",
    refs: [],
    areas: [],
    rule_sections: [],
    depends_on: [],
    branch: "",
    pr_url: "",
    commit_sha: "",
    review_commit: "",
    rounds: 0,
    open_questions: 0,
    human_touch: false,
    blocked_reason: "",
    summary: "",
    checklist: [],
    findings: [],
    created_by: "u1",
    created_at: "2026-12-10T10:00:00Z",
    updated_at: "2026-12-10T10:00:00Z",
    ...overrides,
  };
}

test("workStateTone maps every work item state to a token tone", () => {
  expect(workStateTone("new")).toBe("neutral");
  expect(workStateTone("assigned")).toBe("info");
  expect(workStateTone("in_progress")).toBe("info");
  expect(workStateTone("review")).toBe("warning");
  expect(workStateTone("fix")).toBe("warning");
  expect(workStateTone("test")).toBe("warning");
  expect(workStateTone("integration")).toBe("warning");
  expect(workStateTone("blocked")).toBe("danger");
  expect(workStateTone("cancelled")).toBe("danger");
  expect(workStateTone("integrated")).toBe("success");
});

test("groupByWave sorts waves ascending and items by number inside each wave", () => {
  const items = [
    makeItem({ id: "w3", number: 3, wave: 2 }),
    makeItem({ id: "w2", number: 2, wave: 1 }),
    makeItem({ id: "w1", number: 1, wave: 1 }),
  ];
  const groups = groupByWave(items);
  expect(groups.map((g) => g.wave)).toEqual([1, 2]);
  expect(groups[0]!.items.map((i) => i.number)).toEqual([1, 2]);
  expect(groups[1]!.items.map((i) => i.number)).toEqual([3]);
});

test("reviewSummary and testSummary summarize review and test states", () => {
  expect(reviewSummary(makeItem({ state: "review" }))).toEqual({
    status: "pending",
    blockingCount: 0,
    suggestedCount: 0,
  });
  expect(
    reviewSummary(
      makeItem({
        state: "fix",
        findings: [
          { severity: "blocking", reason: "Missing check" },
          { severity: "suggested", reason: "Nit" },
        ],
      }),
    ),
  ).toEqual({ status: "failed", blockingCount: 1, suggestedCount: 1 });
  expect(reviewSummary(makeItem({ state: "integrated" }))).toEqual({
    status: "passed",
    blockingCount: 0,
    suggestedCount: 0,
  });

  expect(testSummary(makeItem({ skip_test: true }))).toEqual({
    status: "skipped",
    kind: "api",
  });
  expect(
    testSummary(makeItem({ state: "integration", test_kind: "web" })),
  ).toEqual({ status: "passed", kind: "web" });
  expect(
    testSummary(
      makeItem({
        state: "fix",
        test_kind: "web",
        findings: [{ severity: "blocking", reason: "Fail" }],
      }),
    ),
  ).toEqual({ status: "failed", kind: "web" });
  expect(testSummary(makeItem({ state: "test", test_kind: "api" }))).toEqual({
    status: "pending",
    kind: "api",
  });
});

test("resolveRefBlocks matches block ids, K/E refs and §numbers", () => {
  const blocks: PlanBlock[] = [
    {
      id: "b1",
      kind: "requirement",
      number: "3.1",
      chapter: 3,
      ref: "K1",
      text: "Req 1",
    },
    { id: "b2", kind: "paragraph", number: "4.2", chapter: 4, text: "Sol 2" },
  ];
  const res = resolveRefBlocks(["k1", "§4.2", "b2", "missing"], blocks);
  expect(res[0]?.block?.id).toBe("b1");
  expect(res[1]?.block?.id).toBe("b2");
  expect(res[2]?.block?.id).toBe("b2");
  expect(res[3]?.block).toBeUndefined();
});

test("formatElapsed, formatDurationMs, and actorLabel format values cleanly", () => {
  const now = Date.parse("2026-12-10T12:30:00Z");
  expect(formatElapsed("2026-12-10T12:15:00Z", now)).toBe("15p");
  expect(formatElapsed("2026-12-10T10:00:00Z", now)).toBe("2ó");
  expect(formatElapsed("2026-12-08T10:00:00Z", now)).toBe("2n");
  expect(formatElapsed(undefined, now)).toBe("—");

  expect(formatDurationMs(450)).toBe("450 ms");
  expect(formatDurationMs(2300)).toBe("2.3 s");
  expect(formatDurationMs(125000)).toBe("2m 5s");

  const actors = new Map<string, Actor>([
    [
      "a1",
      {
        id: "a1",
        kind: "agent",
        handle: "coder-1",
        display_name: "Coder 1",
        role: "member",
        state: "active",
        created_at: "",
      },
    ],
    [
      "u1",
      {
        id: "u1",
        kind: "human",
        handle: "norbi",
        display_name: "Norbi",
        role: "owner",
        state: "active",
        created_at: "",
      },
    ],
  ]);
  expect(actorLabel(actors, "a1")).toBe("@coder-1");
  expect(actorLabel(actors, "u1")).toBe("Norbi");
  expect(actorLabel(actors, undefined)).toBe("—");
});
