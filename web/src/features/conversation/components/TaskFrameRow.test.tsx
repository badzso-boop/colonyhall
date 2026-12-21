// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, render, screen } from "@testing-library/react";
import type { Message } from "../api";
import { TaskFrameRow, taskFrameOf } from "./TaskFrameRow";

const frame = "@for-humanity-agy P-3/4 is yours: Adatkezelési tájékoztató: /privacy oldal\nPlan: P-3 Csak valódi ember (docs/plans/p3.md). Size: S.\n\n## Task\nHosszú leírás…";
const msg = (over: Partial<Message> = {}): Message =>
  ({ id: "m1", channel_id: "c1", author_id: "norbi", kind: "system", body: frame, mentions: [], reply_count: 3, created_at: "2026-12-17T11:51:00Z", ...over }) as Message;

test("a Focus assignment is recognised from its first line", () => {
  expect(taskFrameOf(msg())).toEqual({ handle: "for-humanity-agy", ref: "P-3/4", title: "Adatkezelési tájékoztató: /privacy oldal" });
  expect(taskFrameOf(msg({ kind: "text" }))).toBeNull();
  expect(taskFrameOf(msg({ thread_root_id: "r1" }))).toBeNull();
  expect(taskFrameOf(msg({ body: "**P-1** · For Humanity naplo" }))).toBeNull();
});

test("issue 127 follow-up: the channel shows one line that opens the item's thread", () => {
  const open = vi.fn();
  const m = msg();
  render(<TaskFrameRow message={m} frame={taskFrameOf(m)!} onOpenThread={open} />);
  const row = screen.getByRole("button");
  expect(row.textContent).toContain("P-3/4");
  expect(row.textContent).toContain("@for-humanity-agy");
  expect(row.textContent).toContain("3 válasz");
  expect(row.textContent).not.toContain("Hosszú leírás");
  fireEvent.click(row);
  expect(open).toHaveBeenCalledWith("m1");
});
