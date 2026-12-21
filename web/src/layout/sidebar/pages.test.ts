// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { pages, pagesFor, sectionTabsFor, visiblePages } from "./pages";

test("visiblePages drops the hidden ones", () => {
  const ids = visiblePages(pages, ["tasks", "calendar"]).map((p) => p.id);
  expect(ids).not.toContain("tasks");
  expect(ids).not.toContain("calendar");
  expect(ids).toContain("notes");
});

test("pagesFor gives members no admin pages and admins no owner-only ones", () => {
  expect(pagesFor("member").admin).toEqual([]);
  expect(pagesFor("member").workspace.map((p) => p.id)).not.toContain("workshop");
  expect(pagesFor("admin").admin.map((p) => p.id)).not.toContain("adminUsers");
  expect(pagesFor("owner").admin.map((p) => p.id)).toContain("adminUsers");
});

test("a page behind a server feature shows only while it is on", () => {
  expect(pagesFor("admin").workspace.map((p) => p.id)).not.toContain("projects");
  expect(pagesFor("member", { focus: true }).workspace.map((p) => p.id)).toContain("projects");
  expect(pagesFor("member", { focus: true }).workspace.map((p) => p.id)).toContain("focus");
});

test("focus page is off by default until enabled per user", () => {
  const ws = pagesFor("member", { focus: true }).workspace;
  expect(visiblePages(ws, [], false).map((p) => p.id)).not.toContain("focus");
  expect(visiblePages(ws, [], true).map((p) => p.id)).toContain("focus");
});

test("issue 127: the merged pages are tabs, not sidebar entries", () => {
  const all = [...pagesFor("owner", { focus: true }).workspace, ...pagesFor("owner", { focus: true }).admin].map((p) => p.id);
  for (const gone of ["search", "hosts", "decisions", "sessions", "design", "adminSettings", "adminTokens"]) expect(all).not.toContain(gone);
  expect(sectionTabsFor("agents", "member").map((t) => t.route)).toEqual(["/agents", "/hosts"]);
  expect(sectionTabsFor("settings", "member").map((t) => t.route)).toEqual(["/settings"]);
  expect(sectionTabsFor("settings", "admin").map((t) => t.route)).toEqual(["/settings", "/settings/workspace", "/settings/tokens"]);
  expect(sectionTabsFor("audit", "admin").map((t) => t.route)).toEqual(["/admin/audit", "/admin/audit/decisions", "/admin/audit/channels"]);
  // Issue 131: only admins see the deleted channels.
  expect(sectionTabsFor("audit", "member").map((t) => t.route)).not.toContain("/admin/audit/channels");
  expect(sectionTabsFor("audit", "admin", { focus: true }).map((t) => t.route)).toContain("/admin/audit/sessions");
});
