// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";
import { usePanes } from "@/shared/panes";
import { rememberThread, rememberedThread } from "./openThreads";
import { useRestoredThread } from "./useRestoredThread";

function setup(url: string, enabled = true) {
  const wrapper = ({ children }: { children: ReactNode }) => <MemoryRouter initialEntries={[url]}>{children}</MemoryRouter>;
  return renderHook(
    () => {
      useRestoredThread("chan", "me", enabled);
      return { panes: usePanes(), search: useLocation().search };
    },
    { wrapper },
  );
}

describe("useRestoredThread", () => {
  beforeEach(() => localStorage.clear());

  it("reopens the thread last open in the conversation", () => {
    rememberThread("me", "chan", "root1");
    const { result } = setup("/c/chan");
    expect(result.current.panes[0].thread).toBe("root1");
  });

  it("keeps a thread given in the link", () => {
    rememberThread("me", "chan", "root1");
    const { result } = setup("/c/chan?thread=root2");
    expect(result.current.panes[0].thread).toBe("root2");
  });

  it("forgets the thread when it is closed here", () => {
    rememberThread("me", "chan", "root1");
    const { result } = setup("/c/chan");
    act(() => result.current.panes[1]({ type: "closeThread" }));
    expect(result.current.panes[0].thread).toBeNull();
    expect(rememberedThread("me", "chan")).toBeNull();
  });

  it("opens nothing when nothing is remembered", () => {
    const { result } = setup("/c/chan?work=terminal:a:x");
    expect(result.current.search).toBe("?work=terminal:a:x");
  });

  it("does nothing where the conversation has threads of its own (a split view column)", () => {
    rememberThread("me", "chan", "root1");
    const { result } = setup("/split?cols=chan", false);
    expect(result.current.panes[0].thread).toBeNull();
    expect(rememberedThread("me", "chan")).toBe("root1");
  });
});
