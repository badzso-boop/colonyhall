// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { render } from "@testing-library/react";
import { ActivePaneContext } from "./activePane";
import { handleKey, useShortcut, useShortcuts } from "./shortcuts";

function Pane({ onKey }: { onKey: () => void }) {
  useShortcut("r", "conversation", "replyThread", onKey);
  return null;
}

const press = (k: string) =>
  handleKey({ key: k, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, target: document.body, preventDefault: vi.fn() } as unknown as KeyboardEvent);

test("the same conversation shortcut in two panes: only the active one registers and fires", () => {
  const left = vi.fn();
  const right = vi.fn();
  const ui = (active: "left" | "right") => (
    <>
      <ActivePaneContext.Provider value={active === "left"}>
        <Pane onKey={left} />
      </ActivePaneContext.Provider>
      <ActivePaneContext.Provider value={active === "right"}>
        <Pane onKey={right} />
      </ActivePaneContext.Provider>
    </>
  );
  const { rerender, unmount } = render(ui("left"));
  expect(useShortcuts.getState().list.filter((s) => s.keys === "r")).toHaveLength(1);
  press("r");
  // Switching the active pane moves the registration without a clash.
  rerender(ui("right"));
  press("r");
  expect([left.mock.calls.length, right.mock.calls.length]).toEqual([1, 1]);
  unmount();
  expect(useShortcuts.getState().list.filter((s) => s.keys === "r")).toHaveLength(0);
});
