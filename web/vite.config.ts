// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { readFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { defineConfig, type Plugin } from "vitest/config";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// The PWA is served by the Go server at /agent/ (internal/httpserver/app.go).
// `npm run dev` proxies the API and the WebSocket to `make dev` / `make run-mem`.
// Emits sw.js with a build id derived from the bundle, so each deploy
// installs a new service worker (web/sw/sw.js).
function serviceWorker(): Plugin {
  return {
    name: "colonyhall-sw",
    apply: "build",
    generateBundle(_options, bundle) {
      const id = createHash("sha256").update(Object.keys(bundle).sort().join("\n")).digest("hex").slice(0, 12);
      const source = readFileSync(new URL("./sw/sw.js", import.meta.url), "utf8").replace('"__BUILD_ID__"', JSON.stringify(id));
      if (source.includes("__BUILD_ID__")) throw new Error("sw.js: build id placeholder not replaced");
      this.emitFile({ type: "asset", fileName: "sw.js", source });
    },
  };
}

export default defineConfig({
  base: "/agent/",
  plugins: [react(), tailwindcss(), serviceWorker()],
  resolve: {
    // "@/…" is src/ (docs/08-frontend-architektura.md, 11.); also in tsconfig.json "paths".
    alias: { "@": decodeURIComponent(new URL("./src", import.meta.url).pathname) },
  },
  build: {
    outDir: "dist",
    assetsDir: "assets",
    emptyOutDir: true,
  },
  server: {
    proxy: {
      "/api": "http://localhost:8080",
      "/ws": { target: "ws://localhost:8080", ws: true },
    },
  },
  test: {
    // The persistent transform cache keeps stale import.meta.glob results
    // (a new feature's locales/*.json would be missing from the tests).
    fsModuleCache: false,
    environment: "jsdom",
    // The calendar's tests need a zone with a clock change (Europe/Budapest).
    env: { TZ: "Europe/Budapest" },
    globals: true,
    // Each file builds its own jsdom; with a worker per core, workers on a
    // busy WSL host miss the start-up timeout.
    maxWorkers: "25%",
    // Coverage instrumentation and a host running every CI job at once
    // (make ci) slow a long component test past the default 5 s.
    testTimeout: 15_000,
    include: ["src/**/*.test.{ts,tsx,mjs}"],
    setupFiles: ["src/app/test-setup.ts"],
    // Coverage (web/RULES.md UI-T1), measured by `make web-coverage` and the
    // CI's web-test job on the whole suite (never on a --changed subset):
    // below a threshold the run fails. Lines and statements must stay at
    // 75%; functions and branches have a floor just under today's value, to
    // be raised towards 75% as tests are added.
    coverage: {
      provider: "v8",
      include: ["src/**/*.{ts,tsx}"],
      exclude: ["src/**/*.test.{ts,tsx}", "src/**/*.d.ts", "src/shared/testing/**", "src/app/test-setup.ts"],
      reporter: ["text-summary", "json-summary"],
      reportsDirectory: "coverage",
      thresholds: { lines: 75, statements: 75, functions: 65, branches: 65 },
    },
  },
});
