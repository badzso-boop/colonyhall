// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import { NewTopicDialog } from "./NewTopicDialog";

afterEach(() => vi.unstubAllGlobals());

test("a new topic: title, tags as chips, the opening post, then its page", async () => {
  const calls = stubApi(({ method, path }) => (method === "POST" && path === "/wiki" ? json({ slug: "deploy-notes" }, 201) : undefined));
  const onOpenChange = vi.fn();
  renderWithProviders(
    <Routes>
      <Route path="/" element={<NewTopicDialog open onOpenChange={onOpenChange} knownTags={["ops", "homelab"]} />} />
      <Route path="/wiki/:slug" element={<p>topic page</p>} />
    </Routes>,
  );
  const dialog = await screen.findByRole("dialog", { name: "Új téma" });
  const create = within(dialog).getByRole("button", { name: "Létrehozás" }) as HTMLButtonElement;
  expect(create.disabled).toBe(true);
  fireEvent.change(within(dialog).getByRole("textbox", { name: "Cím" }), { target: { value: " Deploy notes " } });

  const tags = within(dialog).getByRole("combobox", { name: "Címkék" });
  fireEvent.change(tags, { target: { value: "#Ops" } });
  fireEvent.keyDown(tags, { key: "Enter" });
  fireEvent.change(tags, { target: { value: "ops" } });
  fireEvent.keyDown(tags, { key: "," }); // a duplicate is not added twice
  fireEvent.change(tags, { target: { value: "temp" } });
  fireEvent.blur(tags);
  expect(within(dialog).getByText("#ops")).toBeTruthy();
  fireEvent.click(within(dialog).getByRole("button", { name: "temp eltávolítása" }));
  fireEvent.change(tags, { target: { value: "x" } });
  fireEvent.keyDown(tags, { key: "Enter" });
  fireEvent.keyDown(tags, { key: "Backspace" }); // an empty field drops the last chip
  expect(within(dialog).queryByText("#x")).toBeNull();
  fireEvent.change(tags, { target: { value: "Homelab" } }); // typed but not yet a chip: sent too

  fireEvent.change(within(dialog).getByRole("textbox", { name: "Szöveg" }), { target: { value: "# Steps" } });
  expect(create.disabled).toBe(false);
  fireEvent.click(create);
  await waitFor(() => expect(calls.find((c) => c.method === "POST")?.body).toEqual({ title: "Deploy notes", body: "# Steps", tags: ["ops", "homelab"] }));
  await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
  expect(await screen.findByText("topic page")).toBeTruthy();
});
