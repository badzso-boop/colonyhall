// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import { useFeature } from "./api";

const json = (b: unknown) => new Response(JSON.stringify(b), { status: 200, headers: { "Content-Type": "application/json" } });

afterEach(() => vi.unstubAllGlobals());

function wrapper({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      {children}
    </QueryClientProvider>
  );
}

function serve(focus: boolean) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json({ version: "dev", license: "AGPL-3.0-only", source_url: "https://example.com", features: { focus } })),
  );
}

// docs/27 16.1: a screen behind COLONY_FEATURE_FOCUS shows only when the
// server says the feature is on, and stays hidden while that is unknown.
test("useFeature follows the server's switch", async () => {
  serve(true);
  const on = renderHook(() => useFeature("focus"), { wrapper });
  expect(on.result.current).toBe(false);
  await waitFor(() => expect(on.result.current).toBe(true));
});

test("useFeature is false when the server has the feature off", async () => {
  const fetch = vi.fn(async () =>
    json({ version: "dev", license: "AGPL-3.0-only", source_url: "https://example.com", features: { focus: false } }),
  );
  vi.stubGlobal("fetch", fetch);
  const off = renderHook(() => useFeature("focus"), { wrapper });
  await waitFor(() => expect(fetch).toHaveBeenCalled());
  expect(off.result.current).toBe(false);
});
