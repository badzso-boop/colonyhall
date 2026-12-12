// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient } from "@tanstack/react-query";
import { planKeys } from "@/features/plans";
import { dispatch } from "@/shared/api";
import { workKeys } from "./api";
import { registerWorkEvents } from "./events";

test("registerWorkEvents invalidates work and plan queries on work.* events", () => {
  const qc = new QueryClient();
  const spy = vi.spyOn(qc, "invalidateQueries");
  const off = registerWorkEvents(qc);
  try {
    dispatch({
      type: "event",
      event_type: "work.state_changed",
      data: {
        item_id: "w1",
        plan_id: "p1",
        ref: "P-1/1",
        title: "Task",
        state: "review",
      },
    });
    expect(spy).toHaveBeenCalledWith({ queryKey: workKeys.all });
    expect(spy).toHaveBeenCalledWith({ queryKey: planKeys.all });
  } finally {
    off();
  }
});
