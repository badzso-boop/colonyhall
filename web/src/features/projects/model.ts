// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { RulesProposal, RulesSection } from "./api";

/** The section keys docs/27 6.2 recommends, in order; the editor offers the missing ones. */
export const recommendedSections = [
  "architecture",
  "naming",
  "testing",
  "api_contract",
  "clean_code",
  "migrations",
  "errors_logging",
  "security",
  "git",
  "definition_of_done",
  "review_checklist",
  "testing_guide",
  "documentation",
] as const;

export const projectTypes = [
  "web",
  "api",
  "cli",
  "library",
  "mobile",
  "desktop",
  "other",
] as const;
export const commandNames = [
  "ci_quick",
  "ci",
  "test",
  "lint",
  "build",
  "dev",
] as const;
export const testLevels = ["unit", "integration", "e2e"] as const;
export const testFormats = [
  "go-json",
  "junit",
  "jest-json",
  "playwright-json",
  "bruno-json",
  "raw",
] as const;
export const environmentKinds = [
  "preview",
  "compose-remote",
  "script",
  "static",
] as const;
export const approvals = ["none", "first", "always", "human_only"] as const;
export const suiteKinds = [
  "unit",
  "api",
  "web",
  "cli",
  "e2e",
  "other",
] as const;
export const providers = ["github", "gitea", "other"] as const;

const nameRe = /^[a-z0-9][a-z0-9-]{0,62}$/;
const keyRe = /^[a-z][a-z0-9_]{0,62}$/;
const secretRe = /^[A-Z][A-Z0-9_]{0,99}$/;

/** A project or environment name: lowercase letters, digits and hyphens. */
export function validName(name: string): boolean {
  return nameRe.test(name);
}

/** A section key from a title the user typed: "Database migrations" → "database_migrations". */
export function sectionKey(title: string): string {
  const key = title
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^[^a-z]+|_+$/g, "")
    .slice(0, 63);
  return keyRe.test(key) ? key : "";
}

/** Why the sections cannot be saved, or null: a key is missing or repeated, or every body is empty. */
export function sectionsProblem(
  sections: RulesSection[],
): "invalidKey" | "duplicateKey" | "noTitle" | "empty" | null {
  const seen = new Set<string>();
  for (const s of sections) {
    if (!keyRe.test(s.key)) return "invalidKey";
    if (seen.has(s.key)) return "duplicateKey";
    if (!s.title.trim()) return "noTitle";
    seen.add(s.key);
  }
  return sections.some((s) => s.body.trim()) ? null : "empty";
}

/** The whole rules as one Markdown text (the history diff compares these). */
export function rulesText(sections: RulesSection[]): string {
  return sections
    .map((s) => `## ${s.title} (${s.key})\n\n${s.body}`)
    .join("\n\n");
}

/** Comma- or line-separated secret names, cleaned; invalid ones are returned apart. */
export function parseSecretNames(text: string): {
  names: string[];
  invalid: string[];
} {
  const parts = text
    .split(/[\s,]+/)
    .map((p) => p.trim())
    .filter(Boolean);
  const names = [...new Set(parts.filter((p) => secretRe.test(p)))];
  return { names, invalid: parts.filter((p) => !secretRe.test(p)) };
}

/** The commands with an empty value dropped (an empty value removes a command). */
export function cleanCommands(
  commands: Record<string, string>,
): Record<string, string> {
  return Object.fromEntries(
    Object.entries(commands).filter(([, v]) => v.trim() !== ""),
  );
}

/** What a rules proposal does to its section: adds it, changes it or removes it. */
export function proposalChange(
  p: Pick<RulesProposal, "remove" | "base_title">,
): "add" | "change" | "remove" {
  if (p.remove) return "remove";
  return p.base_title ? "change" : "add";
}
