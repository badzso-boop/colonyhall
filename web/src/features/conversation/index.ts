// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { lazy } from "react";

export { conversationKeys, useChannels, useDefaultView, useFocusEnabled, useHiddenPages, useMessages, useSendMessage, useSetDefaultView, useSetFocusEnabled, useSetPageVisible, useThread, type DefaultView, type Message } from "./api";
export { ConversationList, useConversationOrder, useMentionTotal } from "./components/ConversationList";
export { ProfileTrigger } from "./components/ProfilePopover";
export { ThreadPane } from "./components/ThreadPane";
export { ConversationView } from "./components/ConversationView";
export { registerConversationEvents } from "./events";
export { notifyLevel, type NotifyLevel } from "./channel";
export { buildSidebar, classifyConversation, conversationTitle, type Channel, type ConversationKind } from "./model";
export { DraftsEntry } from "./components/DraftsEntry";
export const ConversationPage = lazy(() => import("./pages/ConversationPage"));
export const MyThreadsList = lazy(() => import("./pages/MyThreadsList"));
export const DraftsPage = lazy(() => import("./pages/DraftsPage"));
export const DeletedChannelsPage = lazy(() => import("./pages/DeletedChannelsPage"));
