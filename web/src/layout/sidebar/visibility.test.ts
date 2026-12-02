// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { pages, pagesFor } from "./pages";
import { parseHidden, setPageVisible, showAllPages, useHiddenPages, visiblePages } from "./visibility";

afterEach(() => showAllPages());

test("parseHidden keeps only strings and survives junk", () => {
  expect(parseHidden(null)).toEqual([]);
  expect(parseHidden("not json")).toEqual([]);
  expect(parseHidden('{"a":1}')).toEqual([]);
  expect(parseHidden('["tasks",3,"wiki"]')).toEqual(["tasks", "wiki"]);
});

test("switching a page off and on again is stored", () => {
  setPageVisible("tasks", false);
  setPageVisible("wiki", false);
  setPageVisible("tasks", false);
  expect(useHiddenPages.getState().hidden).toEqual(["wiki", "tasks"]);
  expect(JSON.parse(localStorage.getItem("colony.sidebar.pagesHidden")!)).toEqual(["wiki", "tasks"]);
  setPageVisible("tasks", true);
  expect(useHiddenPages.getState().hidden).toEqual(["wiki"]);
  showAllPages();
  expect(useHiddenPages.getState().hidden).toEqual([]);
});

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
