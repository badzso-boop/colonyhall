// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { create } from "zustand";

/**
 * A request to open the schedule builder (round 32, part 6), from the
 * composer's "+" menu or the schedules page. The builder lives in the
 * schedules feature; this store keeps the composer from importing it.
 */
export type ScheduleDraft = {
  /** Present when editing an existing schedule instead of creating a new one. */
  id?: string;
  body: string;
  channelId?: string;
  threadRootId?: string;
  /** ISO timestamp for pre-filling a one-off schedule in edit mode. */
  at?: string;
  cron?: string;
  timezone?: string;
  catchUp?: "once" | "skip";
  /** Called after the schedule is saved (the composer clears its text). */
  onSaved?: () => void;
};

export const useScheduleDraft = create<{ draft: ScheduleDraft | null }>(() => ({ draft: null }));

export function openScheduleBuilder(draft: ScheduleDraft): void {
  useScheduleDraft.setState({ draft });
}

export function closeScheduleBuilder(): void {
  useScheduleDraft.setState({ draft: null });
}
