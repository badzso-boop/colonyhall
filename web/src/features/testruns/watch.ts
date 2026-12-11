// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { create } from "zustand";
import { toast } from "@/shared/ui";

export interface WatchEntry {
  runId: string;
  label: string;
  href?: string;
}

interface WatchState {
  watched: Record<string, WatchEntry>;
  watch: (entry: WatchEntry) => void;
  unwatch: (runId: string) => void;
  consume: (runId: string) => WatchEntry | undefined;
}

/** Tracks runs a user tapped "Watch" ("Figyelem") on for a single notification at completion. */
export const useWatchRuns = create<WatchState>((set, get) => ({
  watched: {},
  watch: (entry) => set((s) => ({ watched: { ...s.watched, [entry.runId]: entry } })),
  unwatch: (runId) =>
    set((s) => {
      if (!s.watched[runId]) return s;
      const next = { ...s.watched };
      delete next[runId];
      return { watched: next };
    }),
  consume: (runId) => {
    const entry = get().watched[runId];
    if (!entry) return undefined;
    set((s) => {
      const next = { ...s.watched };
      delete next[runId];
      return { watched: next };
    });
    return entry;
  },
}));

export function requestWatchPermission(): void {
  if (typeof Notification === "undefined") return;
  if (Notification.permission === "default") {
    void Notification.requestPermission().catch(() => {});
  }
}

export function deliverWatchNotification(title: string, body: string, failed: boolean): void {
  toast(`${title}: ${body}`, { tone: failed ? "danger" : "neutral" });
  if (typeof Notification === "undefined" || Notification.permission !== "granted") return;
  try {
    if (typeof navigator !== "undefined" && navigator.serviceWorker?.controller) {
      void navigator.serviceWorker.ready.then((reg) => reg.showNotification(title, { body })).catch(() => {});
      return;
    }
    new Notification(title, { body });
  } catch {
    // Notification constructor can fail in non-SW mobile contexts; toast already notified the user.
  }
}
