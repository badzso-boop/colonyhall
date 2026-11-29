// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// A standalone iOS PWA does not shrink the layout viewport when the on-screen
// keyboard opens: it scrolls the whole page up instead, which leaves an empty
// gap and pushes the header off screen. Sizing the app to the visual viewport
// (--app-height) and undoing that scroll keeps the layout above the keyboard.
// Android gets the same effect from `interactive-widget=resizes-content`.

/** Below this many pixels of lost height we treat the change as browser chrome, not a keyboard. */
const KEYBOARD_MIN_PX = 120;

export function trackVisualViewport(win: Window = window): () => void {
  const vv = win.visualViewport;
  if (!vv) return () => {};
  const root = win.document.documentElement;
  const update = () => {
    // vv.height shrinks with pinch zoom too; scale it back so zooming doesn't resize the app.
    const height = Math.round(vv.height * vv.scale);
    root.style.setProperty("--app-height", `${height}px`);
    root.toggleAttribute("data-keyboard", win.innerHeight - height > KEYBOARD_MIN_PX);
    if (vv.scale === 1 && win.scrollY !== 0) win.scrollTo(0, 0);
  };
  update();
  vv.addEventListener("resize", update);
  vv.addEventListener("scroll", update);
  return () => {
    vv.removeEventListener("resize", update);
    vv.removeEventListener("scroll", update);
  };
}
