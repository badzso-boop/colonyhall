// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { create } from "zustand";

export type Notification = {
  /** The message id: a replayed event does not show twice. */
  id: string;
  href: string;
  authorId: string;
  place: string;
  text: string;
};

/** At most this many on screen, newest last. */
export const MAX_SHOWN = 3;
export const SHOW_MS = 8000;

type State = {
  items: Notification[];
  push: (n: Notification) => void;
  dismiss: (id: string) => void;
};

/** The in-app notifications on screen; each leaves after SHOW_MS unless clicked or closed earlier. */
export const useNotifications = create<State>((set, get) => ({
  items: [],
  push: (n) => {
    if (get().items.some((x) => x.id === n.id)) return;
    set((s) => ({ items: [...s.items, n].slice(-MAX_SHOWN) }));
    setTimeout(() => get().dismiss(n.id), SHOW_MS);
  },
  dismiss: (id) => set((s) => ({ items: s.items.filter((x) => x.id !== id) })),
}));
