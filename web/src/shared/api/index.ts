// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

export { ApiError, api, createApi, getCsrfToken, onUnauthorized, setCsrfToken, unwrap, type Problem, type Schemas } from "./client";
export {
  dispatch,
  onActivity,
  onEvent,
  onProgress,
  onUntypedEvent,
  onResync,
  onTyping,
  type ActivityFrame,
  type AppEvent,
  type EventPayloads,
  type KnownEvent,
  type ProgressFrame,
  type TypingFrame,
} from "./events";
export { createQueryClient } from "./queryClient";
export { WsClient, sendTyping, useConnection, wsURL, type ConnectionState } from "./ws";
export { uploadFile } from "./upload";
