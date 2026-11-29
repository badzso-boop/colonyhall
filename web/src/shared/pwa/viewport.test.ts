// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { trackVisualViewport } from "./viewport";

function fakeWindow(innerHeight: number) {
  const listeners: Record<string, () => void> = {};
  const vv = {
    height: innerHeight,
    scale: 1,
    addEventListener: (t: string, f: () => void) => (listeners[t] = f),
    removeEventListener: vi.fn(),
  };
  const root = document.createElement("html");
  const win = { visualViewport: vv, innerHeight, scrollY: 0, scrollTo: vi.fn(), document: { documentElement: root } };
  return { win, vv, root, fire: (t: string) => listeners[t]?.() };
}

test("sizes the app to the visual viewport and undoes the keyboard scroll", () => {
  const { win, vv, root, fire } = fakeWindow(800);
  trackVisualViewport(win as unknown as Window);
  expect(root.style.getPropertyValue("--app-height")).toBe("800px");
  expect(root.hasAttribute("data-keyboard")).toBe(false);

  vv.height = 450; // keyboard opened, iOS scrolled the page up
  win.scrollY = 300;
  fire("resize");
  expect(root.style.getPropertyValue("--app-height")).toBe("450px");
  expect(root.hasAttribute("data-keyboard")).toBe(true);
  expect(win.scrollTo).toHaveBeenCalledWith(0, 0);
});

test("pinch zoom does not shrink the app", () => {
  const { win, vv, root, fire } = fakeWindow(800);
  trackVisualViewport(win as unknown as Window);
  vv.scale = 2;
  vv.height = 400;
  win.scrollY = 100;
  fire("resize");
  expect(root.style.getPropertyValue("--app-height")).toBe("800px");
  expect(root.hasAttribute("data-keyboard")).toBe(false);
  expect(win.scrollTo).not.toHaveBeenCalled();
});

test("does nothing without the visual viewport API", () => {
  const stop = trackVisualViewport({ visualViewport: null } as unknown as Window);
  expect(stop).toBeTypeOf("function");
});
