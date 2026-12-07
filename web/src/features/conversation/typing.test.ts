// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { afterEach, describe, expect, it, vi } from "vitest";
import { dispatch } from "@/shared/api";
import { TYPING_TTL, applyTyping, clearTyping, registerTypingEvents, typingPlace, typistsAt, useTyping } from "./typing";

const frame = (actor: string, thread?: string) => ({
  type: "user.typing" as const,
  actor_id: actor,
  channel_id: "c1",
  ...(thread ? { thread_root_id: thread } : {}),
});

describe("typing map", () => {
  it("adds, expires and keeps channel and thread apart", () => {
    let m = applyTyping({}, frame("anna"), 1000);
    m = applyTyping(m, frame("bella", "t1"), 1000);
    expect(typistsAt(m[typingPlace("c1")], 1000)).toEqual(["anna"]);
    expect(typistsAt(m[typingPlace("c1", "t1")], 1000)).toEqual(["bella"]);
    expect(typistsAt(m[typingPlace("c1")], 1000 + TYPING_TTL)).toEqual([]);
  });

  it("a repeat extends the signal; a sent message clears it", () => {
    let m = applyTyping({}, frame("anna"), 0);
    m = applyTyping(m, frame("anna"), 4000);
    expect(typistsAt(m[typingPlace("c1")], TYPING_TTL + 1)).toEqual(["anna"]);
    m = clearTyping(m, typingPlace("c1"), "anna");
    expect(m).toEqual({});
    expect(clearTyping(m, typingPlace("c1"), "anna")).toBe(m);
  });
});

describe("registerTypingEvents", () => {
  let off = () => {};
  afterEach(() => {
    off();
    useTyping.setState({ typing: {} });
  });

  it("follows frames and the typist's message", () => {
    off = registerTypingEvents();
    dispatch(frame("anna", "t1"));
    expect(typistsAt(useTyping.getState().typing[typingPlace("c1", "t1")], Date.now())).toEqual(["anna"]);
    dispatch({ type: "event", seq: 1, event_type: "message.created", data: { channel_id: "c1", thread_root_id: "t1", author_id: "anna" } });
    expect(useTyping.getState().typing).toEqual({});
  });

  it("forgets everything on resync", () => {
    off = registerTypingEvents();
    dispatch(frame("anna"));
    dispatch({ type: "resync_required", head: 5 });
    expect(useTyping.getState().typing).toEqual({});
  });
});

describe("useTypingNotifier", () => {
  it("throttles the signal", async () => {
    vi.resetModules();
    const send = vi.fn();
    vi.doMock("@/shared/api", async (orig) => ({ ...(await orig<object>()), sendTyping: send }));
    const { renderHook } = await import("@testing-library/react");
    const mod = await import("./typing");
    vi.useFakeTimers();
    try {
      const { result } = renderHook(() => mod.useTypingNotifier("c1", undefined, true));
      result.current();
      result.current();
      expect(send).toHaveBeenCalledTimes(1);
      vi.advanceTimersByTime(mod.SEND_EVERY);
      result.current();
      expect(send).toHaveBeenCalledTimes(2);
      expect(send).toHaveBeenLastCalledWith("c1", undefined);
    } finally {
      vi.useRealTimers();
      vi.doUnmock("@/shared/api");
    }
  });
});
