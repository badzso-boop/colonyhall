// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { create } from "zustand";
import type { PageEntry } from "./pages";

const storageKey = "colony.sidebar.pagesHidden";

/** The stored list, or none when missing, blocked or malformed. */
export function parseHidden(raw: string | null): string[] {
  if (raw === null) return [];
  try {
    const v: unknown = JSON.parse(raw);
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function load(): string[] {
  try {
    return parseHidden(localStorage.getItem(storageKey));
  } catch {
    return [];
  }
}

/**
 * The sidebar pages the viewer switched off on the settings page (per
 * browser, localStorage). Everything is shown by default; the page stays
 * reachable by its address and the command palette.
 */
export const useHiddenPages = create<{ hidden: string[] }>(() => ({ hidden: load() }));

function save(hidden: string[]): void {
  useHiddenPages.setState({ hidden });
  try {
    localStorage.setItem(storageKey, JSON.stringify(hidden));
  } catch {
    // storage blocked: the choice lasts until reload
  }
}

/** Shows or hides one page in the sidebar. */
export function setPageVisible(id: string, visible: boolean): void {
  const rest = useHiddenPages.getState().hidden.filter((h) => h !== id);
  save(visible ? rest : [...rest, id]);
}

/** Shows every page again. */
export function showAllPages(): void {
  save([]);
}

/** The entries left after the viewer's choice. */
export function visiblePages(entries: PageEntry[], hidden: string[]): PageEntry[] {
  return entries.filter((p) => !hidden.includes(p.id));
}

// Another tab of the same browser changed the choice.
if (typeof window !== "undefined") {
  window.addEventListener("storage", (e) => {
    if (e.key === storageKey) useHiddenPages.setState({ hidden: parseHidden(e.newValue) });
  });
}
