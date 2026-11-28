// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { beforeEach, describe, expect, it } from "vitest";
import { MAX_REMEMBERED, forgetThread, parseOpenThreads, rememberThread, rememberedThread, withThread, withoutRoot } from "./openThreads";

describe("openThreads", () => {
  beforeEach(() => localStorage.clear());

  it("parses only string entries and survives garbage", () => {
    expect(parseOpenThreads(null)).toEqual({});
    expect(parseOpenThreads("not json")).toEqual({});
    expect(parseOpenThreads("[1,2]")).toEqual({});
    expect(parseOpenThreads(JSON.stringify({ a: "r1", b: 3, c: "" }))).toEqual({ a: "r1" });
  });

  it("sets, replaces and clears a conversation's thread, newest last", () => {
    let m = withThread({}, "a", "r1");
    m = withThread(m, "b", "r2");
    m = withThread(m, "a", "r3");
    expect(Object.entries(m)).toEqual([
      ["b", "r2"],
      ["a", "r3"],
    ]);
    expect(withThread(m, "a", null)).toEqual({ b: "r2" });
  });

  it("drops the least recently set conversations beyond the cap", () => {
    let m = {};
    for (let i = 0; i <= MAX_REMEMBERED; i++) m = withThread(m, `c${i}`, `r${i}`);
    expect(Object.keys(m)).toHaveLength(MAX_REMEMBERED);
    expect(m).not.toHaveProperty("c0");
    expect(m).toHaveProperty(`c${MAX_REMEMBERED}`);
  });

  it("forgets a root wherever it is", () => {
    expect(withoutRoot({ a: "r1", b: "r2" }, "r1")).toEqual({ b: "r2" });
  });

  it("remembers per viewer and forgets on close", () => {
    rememberThread("me", "a", "r1");
    expect(rememberedThread("me", "a")).toBe("r1");
    expect(rememberedThread("other", "a")).toBeNull();
    forgetThread("me", "r1");
    expect(rememberedThread("me", "a")).toBeNull();
    expect(localStorage.getItem("colony.openThreads.me")).toBeNull();
  });
});
