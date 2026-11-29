// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

export { MAX_TABS, empty, fromQuery, place, reduce, tabKey, toQuery, type PaneAction, type PaneState, type Placement, type Width, type WorkKind, type WorkTab } from "./panes";
export { MIN_MAIN, MIN_SLOT, clampSlot, defaultSlotWidth, type SlotContent } from "./sizes";
export { usePanes } from "./usePanes";
export { MAX_COLUMNS, MAX_COLUMN_THREADS, MAX_PRESETS, MAX_PRESET_NAME, columnOf, emptySplit, hasConversation, parsePresets, placeChannel, reduceSplit, splitFromParam, splitToParam, withPreset, withoutPreset, type SplitAction, type SplitColumn, type SplitPreset, type SplitState } from "./split";
export { ThreadHostContext, useThreadHost, type ThreadHost } from "./threadHost";
