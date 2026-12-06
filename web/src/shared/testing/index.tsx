// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Test helpers for page and component tests (web/RULES.md UI-T2): a fake
// API behind fetch and the providers every page needs. Only tests import it.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router";
import { TooltipProvider } from "@/shared/ui";

/** A JSON response with the given status (200 by default). */
export const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

/** One request the fake API received: method, path without /api/v1, query and parsed body. */
export type ApiCall = { method: string; path: string; query: URLSearchParams; body: unknown };

/** Answers a request, or returns undefined to fall back to an empty 200. */
export type ApiHandler = (call: ApiCall) => Response | undefined | Promise<Response | undefined>;

/**
 * Replaces fetch with a fake API and returns the list of calls it saw. Each
 * request goes to handler first; anything it does not answer gets `{}`.
 * Undo it with vi.unstubAllGlobals() (afterEach).
 */
export function stubApi(handler: ApiHandler): ApiCall[] {
  const calls: ApiCall[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req = typeof input === "string" ? new Request(new URL(input, "http://localhost"), init) : input;
      const url = new URL(req.url);
      const text = req.method === "GET" || req.method === "HEAD" ? "" : await req.clone().text();
      let body: unknown;
      try {
        body = text ? JSON.parse(text) : undefined;
      } catch {
        body = text;
      }
      const call = { method: req.method, path: url.pathname.replace(/^\/api\/v1/, ""), query: url.searchParams, body };
      calls.push(call);
      return (await handler(call)) ?? json({});
    }),
  );
  return calls;
}

/** A query client for one test: no retries, so an error shows at once. */
export const testQueryClient = () => new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });

/** Renders ui inside the query client, tooltips and a router at path. */
export function renderWithProviders(ui: ReactNode, { client = testQueryClient(), path = "/" }: { client?: QueryClient; path?: string } = {}) {
  return {
    client,
    ...render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <MemoryRouter initialEntries={[path]}>{ui}</MemoryRouter>
        </TooltipProvider>
      </QueryClientProvider>,
    ),
  };
}
