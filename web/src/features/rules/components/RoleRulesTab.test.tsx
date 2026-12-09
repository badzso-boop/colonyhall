// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import RulesPage from "../pages/RulesPage";

afterEach(() => {
  vi.unstubAllGlobals();
});

test("RulesPage shows Role rules tab when focus feature is enabled and saves edited role rule", async () => {
  const calls = stubApi(({ method, path }) => {
    if (path === "/version") return json({ version: "dev", features: { focus: true } });
    if (path === "/auth/session") return json({ actor: { id: "u1", kind: "human", handle: "norbi", display_name: "Norbi", role: "owner", state: "active", created_at: "" }, csrf_token: "x" });
    if (path === "/actors") return json({ actors: [] });
    if (path === "/agent-rules") return json({ version: 1, text: "Shared text", history: [] });
    if (path === "/agent-rules/roles") {
      return json({
        roles: [
          {
            role: "architect",
            run_mode: "full",
            git_right: "plan_branch",
            suggested_models: { "claude-code": "opus" },
            allowed_tools: ["plan_submit"],
            default_text: "Default architect rule",
            version: 0,
            text: "Default architect rule",
          },
        ],
      });
    }
    if (method === "PUT" && path === "/agent-rules/roles/architect") {
      return json({ role: "architect", run_mode: "full", git_right: "plan_branch", suggested_models: {}, allowed_tools: [], default_text: "Default architect rule", version: 1, text: "Updated rule" });
    }
    return undefined;
  });

  renderWithProviders(<RulesPage />, { path: "/rules" });
  const roleTab = await screen.findByRole("tab", { name: "Szerepköri szabályok" });
  fireEvent.mouseDown(roleTab, { button: 0 });

  expect(await screen.findByText("Default architect rule")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Szerkesztés" }));
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "Updated rule" } });
  fireEvent.click(screen.getByRole("button", { name: "Mentés új verzióként" }));

  await waitFor(() =>
    expect(calls.some((c) => c.method === "PUT" && c.path === "/agent-rules/roles/architect")).toBe(true),
  );
});
