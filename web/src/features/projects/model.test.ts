// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import {
  cleanCommands,
  parseSecretNames,
  proposalChange,
  rulesText,
  sectionKey,
  sectionsProblem,
  validName,
} from "./model";

test("validName matches the server's rule", () => {
  expect(validName("quiz-app")).toBe(true);
  expect(validName("Quiz")).toBe(false);
  expect(validName("-a")).toBe(false);
  expect(validName("a".repeat(64))).toBe(false);
});

test("sectionKey turns a title into a key", () => {
  expect(sectionKey("Database migrations")).toBe("database_migrations");
  expect(sectionKey("Tesztírás")).toBe("tesztiras");
  expect(sectionKey("2. Git")).toBe("git");
  expect(sectionKey("!!!")).toBe("");
});

test("sectionsProblem names what blocks saving", () => {
  const s = (key: string, title = "T", body = "x") => ({ key, title, body });
  expect(sectionsProblem([s("migrations")])).toBeNull();
  expect(sectionsProblem([s("Bad Key")])).toBe("invalidKey");
  expect(sectionsProblem([s("a"), s("a")])).toBe("duplicateKey");
  expect(sectionsProblem([s("a", " ")])).toBe("noTitle");
  expect(sectionsProblem([s("a", "T", "  ")])).toBe("empty");
  expect(sectionsProblem([])).toBe("empty");
});

test("rulesText joins the sections as Markdown", () => {
  expect(
    rulesText([{ key: "git", title: "Git", body: "English commits" }]),
  ).toBe("## Git (git)\n\nEnglish commits");
});

test("parseSecretNames keeps env-var names and reports the rest", () => {
  expect(parseSecretNames("DB_URL, TEST_PASSWORD\nDB_URL bad-name")).toEqual({
    names: ["DB_URL", "TEST_PASSWORD"],
    invalid: ["bad-name"],
  });
});

test("cleanCommands drops empty commands", () => {
  expect(cleanCommands({ ci: "make ci", lint: " " })).toEqual({
    ci: "make ci",
  });
});

test("a proposal adds, changes or removes its section", () => {
  expect(proposalChange({ remove: false, base_title: "" })).toBe("add");
  expect(proposalChange({ remove: false, base_title: "Git" })).toBe("change");
  expect(proposalChange({ remove: true, base_title: "Git" })).toBe("remove");
});
