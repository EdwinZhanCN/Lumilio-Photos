// Events (web/'s useEvents and useEvent).
import { api } from "../../lib/session";
import type { EventDetail, EventPatch, EventSummary } from "./model";

export const EVENTS_PAGE = 50;

export async function listEvents(includeHidden: boolean, cursor = "", limit = EVENTS_PAGE): Promise<{ events: EventSummary[]; nextCursor?: string; total?: number }> {
  const { data, error } = await api.GET("/api/v1/events", { params: { query: { include_hidden: includeHidden, limit: Math.min(limit, 100), cursor: cursor || undefined } } } as never);
  if (!data) throw error ?? new Error("events failed");
  const page = data as { events?: EventSummary[]; next_cursor?: string; total?: number };
  return { events: page.events ?? [], nextCursor: page.next_cursor || undefined, total: page.total };
}

export async function getEvent(id: string): Promise<EventDetail> {
  const { data, error } = await api.GET("/api/v1/events/{id}", { params: { path: { id } } } as never);
  if (!data) throw error ?? new Error("event failed");
  return data as EventDetail;
}

export async function patchEvent(id: string, body: EventPatch): Promise<void> {
  const { response, error } = await api.PATCH("/api/v1/events/{id}", { params: { path: { id } }, body });
  if (!response.ok) throw error;
}

export async function rebuildEvents(): Promise<void> {
  const { response, error } = await api.POST("/api/v1/events/rebuild", { body: {} as never });
  if (!response.ok) throw error;
}

/** A new Event begins at the media item (web/'s split). */
export async function splitEvent(id: string, beforeMediaItemId: string): Promise<void> {
  const { response, error } = await api.POST("/api/v1/events/{id}/split", { params: { path: { id } }, body: { before_media_item_id: beforeMediaItemId } });
  if (!response.ok) throw error;
}

/** The Events become the survivor; their old addresses redirect to it. */
export async function mergeEvents(eventIds: string[], survivorEventId: string): Promise<void> {
  const { response, error } = await api.POST("/api/v1/events/merge", { body: { event_ids: eventIds, survivor_event_id: survivorEventId } });
  if (!response.ok) throw error;
}

/** Assets join the Event (and leave any other: a move). */
export async function addToEvent(id: string, assetIds: string[]): Promise<void> {
  const { response, error } = await api.POST("/api/v1/events/{id}/members", { params: { path: { id } }, body: { asset_ids: assetIds } as never });
  if (!response.ok) throw error;
}

export async function removeFromEvent(id: string, mediaItemId: string): Promise<void> {
  const { response, error } = await api.DELETE("/api/v1/events/{id}/members/{mediaItemId}", { params: { path: { id, mediaItemId } } });
  if (!response.ok) throw error;
}
