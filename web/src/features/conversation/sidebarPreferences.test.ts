// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { nextHidden } from "./api";

test("nextHidden hides once, shows again, and clears on show all", () => {
  expect(nextHidden([], "tasks", false)).toEqual(["tasks"]);
  expect(nextHidden(["tasks"], "tasks", false)).toEqual(["tasks"]);
  expect(nextHidden(["wiki", "tasks"], "tasks", true)).toEqual(["wiki"]);
  expect(nextHidden(["wiki", "tasks"], null, true)).toEqual([]);
});
