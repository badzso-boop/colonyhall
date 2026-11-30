// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { DEFAULT_THREAD_SHARE, MAX_LOOKS, MAX_THREAD_SHARE, MIN_THREAD_SHARE, clampShare, parseLooks, threadMode, threadShare, withLook } from "./look";

test("threads open side by side up to two columns, over the whole column from three, unless the viewer chose", () => {
  expect(threadMode(undefined, 1)).toBe("side");
  expect(threadMode(undefined, 2)).toBe("side");
  expect(threadMode(undefined, 3)).toBe("full");
  expect(threadMode({ mode: "side" }, 3)).toBe("side");
  expect(threadMode({ mode: "full" }, 2)).toBe("full");
});

test("the threads' share stays within bounds", () => {
  expect(threadShare(undefined)).toBe(DEFAULT_THREAD_SHARE);
  expect(clampShare(0)).toBe(MIN_THREAD_SHARE);
  expect(clampShare(1)).toBe(MAX_THREAD_SHARE);
  expect(clampShare(Number.NaN)).toBe(DEFAULT_THREAD_SHARE);
  expect(threadShare({ share: 0.5 })).toBe(0.5);
});

test("stored looks are read defensively", () => {
  expect(parseLooks(null)).toEqual({});
  expect(parseLooks([1, 2])).toEqual({});
  expect(parseLooks({ c1: { mode: "full", share: 5, hue: "blue" }, c2: { mode: "wide", hue: "#ff0000" }, c3: "x" })).toEqual({ c1: { mode: "full", share: MAX_THREAD_SHARE, hue: "blue" } });
});

test("a change merges, null resets a field, an empty look is forgotten, the oldest goes past the limit", () => {
  let looks = withLook({}, "c1", { hue: "teal" });
  looks = withLook(looks, "c1", { share: 0.6 });
  expect(looks).toEqual({ c1: { hue: "teal", share: 0.6 } });
  expect(withLook(looks, "c1", { share: null })).toEqual({ c1: { hue: "teal" } });
  expect(withLook(looks, "c1", { hue: null, share: null })).toEqual({});
  let many = {};
  for (let i = 0; i <= MAX_LOOKS; i++) many = withLook(many, `c-${i}`, { mode: "full" });
  expect(Object.keys(many)).toHaveLength(MAX_LOOKS);
  expect(many).not.toHaveProperty("c-0");
});
