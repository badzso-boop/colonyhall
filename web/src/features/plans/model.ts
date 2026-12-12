// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type {
  PlanBlock,
  PlanChange,
  PlanDetail,
  PlanRevision,
  PlanState,
} from "./api";

/** Builds a Markdown quote referencing §N.M for inserting into the plan thread composer. */
export function quoteReference(
  planRef: string,
  block: Pick<PlanBlock, "number" | "ref" | "text">,
  maxSnippet = 140,
): string {
  const compact = block.text.replace(/\s+/g, " ").trim();
  const snippet =
    compact.length > maxSnippet
      ? `${compact.slice(0, maxSnippet - 1)}…`
      : compact;
  const tag = block.ref ? ` (${block.ref})` : "";
  return `> [${planRef} §${block.number}${tag}] ${snippet}\n\n`;
}

/** Maps block id -> change kind from GET /plans/{id}/document?since=N. */
export function changeKindByBlock(
  changes?: PlanChange[],
): Map<string, PlanChange["kind"]> {
  const map = new Map<string, PlanChange["kind"]>();
  for (const ch of changes ?? []) {
    map.set(ch.block.id, ch.kind);
  }
  return map;
}

/** Extracts top-level chapter blocks for the mobile chapter jumper & outline. */
export function chaptersOf(blocks: PlanBlock[]): PlanBlock[] {
  return blocks.filter((b) => b.kind === "chapter");
}

/** Filters plan blocks when "What changed?" mode is active, retaining parent chapter headings for changed blocks. */
export function filterChangedBlocks(
  blocks: PlanBlock[],
  changedIds: ReadonlySet<string>,
): PlanBlock[] {
  const activeChapters = new Set<number>();
  for (const b of blocks) {
    if (changedIds.has(b.id)) activeChapters.add(b.chapter);
  }
  return blocks.filter(
    (b) =>
      changedIds.has(b.id) ||
      (b.kind === "chapter" && activeChapters.has(b.chapter)),
  );
}

/** Returns the latest invalid revision if it is newer than the current valid revision. */
export function invalidTailRevision(
  detail?: PlanDetail,
): PlanRevision | undefined {
  const last = detail?.last_revision;
  if (!last || last.valid) return undefined;
  if (detail.valid_revision && last.revision <= detail.valid_revision.revision)
    return undefined;
  return last;
}

/** Design-token Badge tone per plan lifecycle state. */
export function planStateTone(
  state: PlanState,
): "neutral" | "info" | "success" | "warning" | "danger" {
  switch (state) {
    case "ready":
    case "in_progress":
    case "integration_test":
    case "closed":
      return "success";
    case "breakdown":
    case "paused":
    case "acceptance":
      return "warning";
    case "cancelled":
      return "danger";
    case "draft":
    default:
      return "info";
  }
}
