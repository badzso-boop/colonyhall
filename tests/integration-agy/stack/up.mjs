// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Starts the throwaway stack: Postgres, the server with the Focus switch on,
// a Gitea, and one guard with the machine's own `agy` login.
import { randomBytes } from "node:crypto";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { api, dc, GITEA, GUARD_DIR, repo, run, saveState, SERVER, sh, stateDir, UNIT, waitFor, WORK_DIR } from "./lib.mjs";

dc(["up", "-d", "--wait", "postgres", "gitea"]);
dc(["exec", "-T", "postgres", "psql", "-q", "-U", "colony", "-d", "colony"], {
  input: readFileSync(join(repo, "deploy", "dev-app-role.sql")),
});

// Gitea: one bot account; its token serves the server and the agents' git.
const giteaPassword = randomBytes(12).toString("hex");
const gitea = (args) => dc(["exec", "-T", "-u", "git", "gitea", "gitea", "admin", "user", ...args]);
gitea(["create", "--username", "bot", "--password", giteaPassword, "--email", "bot@example.com", "--admin", "--must-change-password=false"]);
const giteaToken = gitea(["generate-access-token", "--username", "bot", "--scopes", "all", "--raw"]).trim();
const g = async (method, path, body) => {
  const r = await fetch(`${GITEA}/api/v1${path}`, {
    method,
    headers: { Authorization: `token ${giteaToken}`, "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!r.ok) throw new Error(`gitea ${path}: ${r.status} ${await r.text()}`);
};
await g("POST", "/user/repos", { name: "szamologep", auto_init: true, default_branch: "main", private: false });

dc(["up", "-d", "server"], { env: { ...process.env, IT_GITEA_TOKEN: giteaToken } });
await waitFor("the server", async () => (await fetch(`${SERVER}/readyz`)).ok, 90_000);

// The guard, built from this checkout.
run("go", ["build", "-trimpath", "-o", join(stateDir, "colony"), "./cmd/colony"], {
  cwd: repo,
  env: { ...process.env, GOOS: "linux", GOARCH: "amd64", CGO_ENABLED: "0" },
});
const binary = readFileSync(join(stateDir, "colony")).toString("base64");
const { code } = await api("POST", "/hosts/pairing-codes");
sh(`set -euo pipefail
systemctl stop ${UNIT} 2>/dev/null || true
install -d -m 700 ${GUARD_DIR}/bin ${GUARD_DIR}/logs ${GUARD_DIR}/state ${WORK_DIR}/{norbi,bea,adam,kozos}
base64 -d > ${GUARD_DIR}/bin/colony <<'B64'
${binary.replace(/(.{1000})/g, "$1\n")}
B64
chmod 755 ${GUARD_DIR}/bin/colony
# --no-server: never attach to the user's shared agy server, which runs
# outside this unit's mounts. The raw output is kept for the report.
cat > ${GUARD_DIR}/bin/agy <<'AGY'
#!/bin/bash
log=${GUARD_DIR}/logs/agy.jsonl
if [ -w "\${log%/*}" ]; then set -o pipefail; /root/.local/bin/agy --no-server "$@" | tee -a "$log"; exit $?; fi
exec /root/.local/bin/agy --no-server "$@"
AGY
chmod 755 ${GUARD_DIR}/bin/agy
cat > ${GUARD_DIR}/guard.yaml <<'YAML'
server: ${SERVER}
host_token_file: ${GUARD_DIR}/host.token
sandbox_dir: ${GUARD_DIR}/state/sandbox
roots: [${WORK_DIR}]
allow_unsandboxed: true
tmux_socket: colony-agy-it
preview_ports: 43000-43999
max_concurrent_runs: 2
commands: { antigravity: ${GUARD_DIR}/bin/agy, claude-code: /bin/false }
defaults: { debounce: 2s, idle_timeout: 6m, max_run: 20m }
projects: { scan_depth: 3, run_tests: true }
YAML
if [ ! -d ${WORK_DIR}/kozos/szamologep ]; then
  git clone -q http://bot:${giteaToken}@127.0.0.1:18300/bot/szamologep.git ${WORK_DIR}/kozos/szamologep
  git -C ${WORK_DIR}/kozos/szamologep config user.name "Colonyhall test"
  git -C ${WORK_DIR}/kozos/szamologep config user.email "bot@example.com"
fi
rm -f ${GUARD_DIR}/host.token
${GUARD_DIR}/bin/colony guard enroll -server ${SERVER} -code ${code} -name agy-it -token-file ${GUARD_DIR}/host.token
# Root and Docker like a real full-access machine, but without the Windows
# drives, the user's keys and the production guard's own files.
hide=""
for d in /mnt/*/ /root/.ssh /root/.claude /root/.config/colonyhall /root/.config/gh /root/colonyhall-exchange; do
  d=\${d%/}; case "$d" in /mnt/wsl|/mnt/wslg) continue;; esac
  if [ -e "$d" ]; then hide="$hide --property=InaccessiblePaths=$d"; fi
done
systemctl reset-failed ${UNIT} 2>/dev/null || true
systemd-run --quiet --unit=${UNIT} $hide --setenv=HOME=/root \\
  --setenv=PATH=${GUARD_DIR}/bin:/root/.local/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin \\
  --property=WorkingDirectory=${WORK_DIR} \\
  ${GUARD_DIR}/bin/colony guard -config ${GUARD_DIR}/guard.yaml
`);
const host = await waitFor("the guard's report", async () =>
  (await api("GET", "/hosts")).hosts.find((h) => h.name === "agy-it" && h.last_seen_at), 60_000);
saveState({ hostId: host.id });
console.log(`stack ready: ${SERVER}/agent/ (host ${host.id})`);
