// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { components } from "./schema";

type S = components["schemas"];

/** Event type → its payload (the mapping in the WsEvent description). */
export type EventPayloads = {
  "message.created": S["EventMessageCreated"];
  "message.retracted": S["EventMessageRetracted"];
  "file.deleted": S["EventFileDeleted"];
  "workspace.storage_state_changed": S["EventStorageState"];
  "reaction.added": S["EventReaction"];
  "reaction.removed": S["EventReaction"];
  "channel.created": S["EventChannelCreated"];
  "channel.member_added": S["EventMemberAdded"];
  "channel.member_updated": S["EventMemberAdded"];
  "channel.member_removed": S["EventMemberRemoved"];
  "channel.updated": S["EventChannelUpdated"];
  "channel.archived": S["EventChannelArchived"];
  "channel.unarchived": S["EventChannelArchived"];
  "channel.locked": S["EventChannelArchived"];
  "channel.unlocked": S["EventChannelArchived"];
  "channel.mute_changed": S["EventMuteChanged"];
  "channel.deleted": S["EventChannelArchived"];
  "channel.restored": S["EventChannelArchived"];
  "channel.dm_closed": S["EventDMClosed"];
  "actor.created": S["EventActorCreated"];
  "actor.state_changed": S["EventActorStateChanged"];
  "actor.profile_updated": S["EventActorProfileUpdated"];
  "workspace.emergency_activated": S["EventEmergency"];
  "workspace.emergency_cleared": S["EventEmergency"];
  "delivery.item_created": S["EventDeliveryItemCreated"];
  "draft.changed": S["EventDraftChanged"];
  "message.pinned": S["EventPin"];
  "message.unpinned": S["EventPin"];
  "saved.changed": S["EventSaved"];
  "saved.reminded": S["EventSaved"];
  "activity.created": S["EventActivity"];
  "activity.read": S["EventActivity"];
};

export type KnownEvent = keyof EventPayloads;
/** The envelope of a durable event, with its typed payload. */
export type AppEvent<T extends KnownEvent> = Omit<S["WsEvent"], "data" | "event_type"> & { event_type: T; data: EventPayloads[T] };

export type ActivityFrame = S["WsActivity"];
export type ProgressFrame = S["WsProgress"];
export type TypingFrame = S["WsUserTyping"];

type Handler = (e: never) => void;

const eventHandlers = new Map<string, Set<Handler>>();
const activityHandlers = new Set<(f: ActivityFrame) => void>();
const progressHandlers = new Set<(f: ProgressFrame) => void>();
const typingHandlers = new Set<(f: TypingFrame) => void>();
const resyncHandlers = new Set<() => void>();

function add<T>(set: Set<T>, h: T): () => void {
  set.add(h);
  return () => void set.delete(h);
}

/**
 * Subscribe to a durable event type. Features do this in their events.ts
 * (docs/08, 5.) and update their query cache. Returns the unsubscribe.
 */
export function onEvent<T extends KnownEvent>(type: T, handler: (e: AppEvent<T>) => void): () => void {
  let set = eventHandlers.get(type);
  if (!set) eventHandlers.set(type, (set = new Set()));
  return add(set, handler as Handler);
}

/**
 * Subscribe to an event type whose payload the contract does not describe
 * (yet): use it to refetch. The handler gets the raw payload, which is
 * unknown: read it only through a checking function (e.g. a feature's
 * parse function with a test), never by casting.
 */
export function onUntypedEvent(type: string, handler: (data: unknown) => void): () => void {
  let set = eventHandlers.get(type);
  if (!set) eventHandlers.set(type, (set = new Set()));
  const h = (frame: { data?: unknown }) => handler(frame.data);
  return add(set, h as Handler);
}

/** An agent started or stopped working somewhere (ephemeral). */
export function onActivity(handler: (f: ActivityFrame) => void): () => void {
  return add(activityHandlers, handler);
}

/** Live steps of an agent's running work (ephemeral). */
export function onProgress(handler: (f: ProgressFrame) => void): () => void {
  return add(progressHandlers, handler);
}

/** A person is typing somewhere (ephemeral; repeated while they type). */
export function onTyping(handler: (f: TypingFrame) => void): () => void {
  return add(typingHandlers, handler);
}

/** The server could not replay the gap: every feature refetches its data. */
export function onResync(handler: () => void): () => void {
  return add(resyncHandlers, handler);
}

/** Called by the WebSocket client for each frame. Unknown types are ignored. */
export function dispatch(frame: { type: string } & Record<string, unknown>): void {
  switch (frame.type) {
    case "event": {
      const set = eventHandlers.get(frame.event_type as string);
      set?.forEach((h) => (h as (e: unknown) => void)(frame));
      return;
    }
    case "agent.activity":
      activityHandlers.forEach((h) => h(frame as unknown as ActivityFrame));
      return;
    case "agent.progress":
      progressHandlers.forEach((h) => h(frame as unknown as ProgressFrame));
      return;
    case "user.typing":
      typingHandlers.forEach((h) => h(frame as unknown as TypingFrame));
      return;
    case "resync_required":
      resyncHandlers.forEach((h) => h());
      return;
  }
}
