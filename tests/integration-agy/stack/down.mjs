// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Stops the guard and removes the stack's containers and volumes. The
// agents' folders stay unless --purge is given.
import { dc, GUARD_DIR, sh, UNIT, WORK_DIR } from "./lib.mjs";

sh(`systemctl stop ${UNIT} 2>/dev/null || true`);
dc(["down", "-v"]);
if (process.argv.includes("--purge")) sh(`rm -rf ${GUARD_DIR} ${WORK_DIR}`);
