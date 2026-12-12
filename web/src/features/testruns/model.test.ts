// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { TestCase, TestRun } from "./api";
import {
  attachmentUrl,
  buildFlakySet,
  classifyAttachment,
  diffCases,
  findPreviousRun,
  formatDuration,
  groupCasesByFile,
  isCaseFlaky,
  parseCasesEvent,
  parseLocation,
  parseRunEvent,
  pickLevelRuns,
  resolvePlanId,
  resolveProjectId,
  shortCommit,
} from "./model";

const makeRun = (overrides: Partial<TestRun>): TestRun => ({
  id: "r1",
  source: "guard",
  requested_by: "u1",
  level: "unit",
  command: "go test -json ./...",
  format: "go-json",
  status: "passed",
  ref: "main",
  commit: "3f2a1c9b",
  url: "",
  total: 10,
  passed: 10,
  failed: 0,
  skipped: 0,
  flaky: 0,
  duration_ms: 1200,
  created_at: "2026-12-09T10:00:00Z",
  ...overrides,
});

const makeCase = (overrides: Partial<TestCase>): TestCase => ({
  id: "c1",
  run_id: "r1",
  seq: 1,
  file: "a.spec.ts",
  name: "works",
  status: "passed",
  duration_ms: 100,
  message: "",
  location: "",
  retried: false,
  attachments: [],
  created_at: "2026-12-09T10:00:00Z",
  ...overrides,
});

test("parseRunEvent and parseCasesEvent validate untyped WebSocket payloads", () => {
  expect(parseRunEvent(null)).toBeNull();
  expect(parseRunEvent({ run_id: "r1", level: "bad", status: "running", source: "guard" })).toBeNull();
  expect(
    parseRunEvent({
      run_id: "r1",
      level: "e2e",
      status: "running",
      source: "human",
      total: 24,
      passed: 10,
      failed: 1,
    }),
  ).toEqual({
    run_id: "r1",
    project_id: undefined,
    plan_id: undefined,
    work_item_id: undefined,
    host_id: undefined,
    source: "human",
    level: "e2e",
    ref: undefined,
    commit: undefined,
    status: "running",
    exit_code: undefined,
    total: 24,
    passed: 10,
    failed: 1,
    skipped: 0,
    flaky: 0,
  });

  expect(parseCasesEvent({ run_id: "r1" })).toBeNull();
  expect(
    parseCasesEvent({
      run_id: "r1",
      cases: [
        { seq: 1, file: "a.test.ts", name: "ok", status: "passed", duration_ms: 12 },
        { seq: 2, file: "a.test.ts", name: "bad-status", status: "unknown" },
      ],
    }),
  ).toEqual({
    run_id: "r1",
    cases: [{ seq: 1, file: "a.test.ts", name: "ok", status: "passed", duration_ms: 12, location: undefined }],
  });
});

test("pickLevelRuns and findPreviousRun select per-level runs and comparison baseline", () => {
  const rUnitNew = makeRun({ id: "u-new", level: "unit", project_id: "p1" });
  const rUnitOld = makeRun({ id: "u-old", level: "unit", project_id: "p1" });
  const rInt = makeRun({ id: "i-1", level: "integration", project_id: "p1" });
  const runs = [rUnitNew, rInt, rUnitOld];

  expect(pickLevelRuns(runs).unit?.id).toBe("u-new");
  expect(pickLevelRuns(runs, "u-old").unit?.id).toBe("u-old");
  expect(pickLevelRuns(runs).integration?.id).toBe("i-1");
  expect(pickLevelRuns(runs).e2e).toBeUndefined();

  expect(findPreviousRun(rUnitNew, runs)?.id).toBe("u-old");
  expect(findPreviousRun(rUnitOld, runs)).toBeUndefined();
});

test("diffCases detects new failures, fixed tests, and 2x slowdowns", () => {
  const prev = [
    makeCase({ id: "p1", file: "f.ts", name: "was-ok", status: "passed", duration_ms: 100 }),
    makeCase({ id: "p2", file: "f.ts", name: "was-bad", status: "failed", duration_ms: 100 }),
    makeCase({ id: "p3", file: "f.ts", name: "got-slow", status: "passed", duration_ms: 50 }),
  ];
  const cur = [
    makeCase({ id: "c1", file: "f.ts", name: "was-ok", status: "failed", duration_ms: 110 }),
    makeCase({ id: "c2", file: "f.ts", name: "was-bad", status: "passed", duration_ms: 90 }),
    makeCase({ id: "c3", file: "f.ts", name: "got-slow", status: "passed", duration_ms: 120 }),
  ];
  const d = diffCases(cur, prev);
  expect(d.get("f.ts\0was-ok")).toEqual({ newFailure: true, fixed: false, slower2x: false, prevDurationMs: 100 });
  expect(d.get("f.ts\0was-bad")).toEqual({ newFailure: false, fixed: true, slower2x: false, prevDurationMs: 100 });
  expect(d.get("f.ts\0got-slow")).toEqual({ newFailure: false, fixed: false, slower2x: true, prevDurationMs: 50 });
});

test("groupCasesByFile puts failing files and failing cases on top and supports filters", () => {
  const flakySet = buildFlakySet([{ file: "pass.ts", name: "flaky-one" }]);
  const cases = [
    makeCase({ id: "1", seq: 1, file: "pass.ts", name: "flaky-one", status: "passed" }),
    makeCase({ id: "2", seq: 2, file: "fail.ts", name: "ok-first", status: "passed" }),
    makeCase({ id: "3", seq: 3, file: "fail.ts", name: "bad-second", status: "failed" }),
  ];
  expect(isCaseFlaky(cases[0]!, flakySet)).toBe(true);
  const groups = groupCasesByFile(cases, new Map(), flakySet, "all", "");
  expect(groups.map((g) => g.file)).toEqual(["fail.ts", "pass.ts"]);
  expect(groups[0]!.cases.map((c) => c.name)).toEqual(["bad-second", "ok-first"]);

  expect(groupCasesByFile(cases, new Map(), flakySet, "flaky", "").map((g) => g.file)).toEqual(["pass.ts"]);
  expect(groupCasesByFile(cases, new Map(), flakySet, "failed", "").map((g) => g.file)).toEqual(["fail.ts"]);
  expect(groupCasesByFile(cases, new Map(), flakySet, "all", "bad-second")).toHaveLength(1);
});

test("location, attachment, formatting and param resolution helpers", () => {
  expect(parseLocation("quiz/result.ts:48")).toEqual({ file: "quiz/result.ts", line: 48 });
  expect(parseLocation("C:\\proj\\a.go:12:3")).toEqual({ file: "C:\\proj\\a.go:12", line: 3 });
  expect(parseLocation("")).toBeNull();

  expect(classifyAttachment({ name: "shot.png", content_type: "image/png", file_id: "f1" })).toBe("image");
  expect(classifyAttachment({ name: "vid.webm", content_type: "video/webm", file_id: "f2" })).toBe("video");
  expect(classifyAttachment({ name: "trace.zip", content_type: "application/zip", file_id: "f3" })).toBe("trace");
  expect(attachmentUrl("r1", "f1")).toBe("/api/v1/test-runs/r1/attachments/f1");

  expect(formatDuration(500)).toBe("500 ms");
  expect(formatDuration(2400)).toBe("2.4 s");
  expect(formatDuration(102_000)).toBe("1:42");
  expect(shortCommit("3f2a1c9b8e")).toBe("3f2a1c9");

  expect(resolvePlanId("p-12", [{ id: "uuid-1", ref: "P-12" }])).toBe("uuid-1");
  expect(resolvePlanId("11111111-1111-1111-1111-111111111111", [])).toBe("11111111-1111-1111-1111-111111111111");
  expect(resolveProjectId("quiz-app", [{ id: "uuid-2", name: "quiz-app" }])).toBe("uuid-2");
});
