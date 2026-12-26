// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import "./i18n";
import { configure } from "@testing-library/react";

// findBy* and waitFor give up after 1 s by default. With every CI job on one
// machine a first render can take longer (FocusPage failed that way).
configure({ asyncUtilTimeout: 5_000 });
