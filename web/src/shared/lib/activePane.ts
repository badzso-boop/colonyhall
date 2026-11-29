// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { createContext, useContext } from "react";

/**
 * Whether the pane a component sits in is the active one. Everything is
 * active by default; where several conversations are on screen (the split
 * view) only the focused one is, so its shortcuts are the ones registered
 * and text sent from elsewhere lands in its composer.
 */
export const ActivePaneContext = createContext(true);

export function useActivePane(): boolean {
  return useContext(ActivePaneContext);
}
