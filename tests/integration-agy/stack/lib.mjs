// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

export const here = dirname(fileURLToPath(import.meta.url));
export const suite = join(here, "..");
export const repo = join(suite, "..", "..");
export const stateDir = join(suite, ".state");
export const SERVER = "http://127.0.0.1:18080";
export const GITEA = "http://127.0.0.1:18300";
export const UNIT = "colony-agy-it-guard";
// Under ~/.local: the guard's bwrap sandbox mounts that folder read-only.
export const GUARD_DIR = "/root/.local/share/colony-agy-it";
export const WORK_DIR = "/root/colony-agy-it-work";
// Fixed credentials of the development seed (localhost only).
export const ADMIN_TOKEN = "col_dev_admin_token_do_not_use_in_production";

const compose = ["compose", "-f", join(here, "compose.yaml")];

export function run(cmd, args, opts = {}) {
  return execFileSync(cmd, args, { encoding: "utf8", stdio: ["pipe", "pipe", "inherit"], maxBuffer: 1 << 28, ...opts });
}
export const dc = (args, opts) => run("docker", [...compose, ...args], opts);

/** Runs a bash script as root on the Linux side (WSL on Windows). */
export function sh(script, opts = {}) {
  const input = script.replaceAll("\r\n", "\n");
  if (process.platform === "win32") {
    const distro = process.env.IT_WSL_DISTRO ?? "Ubuntu-24.04";
    return run("wsl.exe", ["-d", distro, "-u", "root", "--", "bash", "-s"], { input, ...opts });
  }
  return run("bash", ["-s"], { input, ...opts });
}

export async function api(method, path, body, token = ADMIN_TOKEN) {
  const res = await fetch(SERVER + "/api/v1" + path, {
    method,
    headers: { Authorization: `Bearer ${token}`, ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  if (!res.ok) throw Object.assign(new Error(`${method} ${path}: ${res.status} ${text}`), { status: res.status, body: text });
  return text ? JSON.parse(text) : undefined;
}

export async function waitFor(what, fn, ms = 60_000, every = 1000) {
  const end = Date.now() + ms;
  let last;
  while (Date.now() < end) {
    try {
      const v = await fn();
      if (v) return v;
    } catch (e) {
      last = e;
    }
    await new Promise((r) => setTimeout(r, every));
  }
  throw new Error(`timed out waiting for ${what}${last ? `: ${last.message}` : ""}`);
}

export function saveState(v) {
  mkdirSync(stateDir, { recursive: true });
  writeFileSync(join(stateDir, "stack.json"), JSON.stringify(v, null, 2));
}
export const loadState = () => JSON.parse(readFileSync(join(stateDir, "stack.json"), "utf8"));
