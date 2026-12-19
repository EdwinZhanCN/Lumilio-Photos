// web/'s stack carousel data (useStackCarouselAssets): a stack's members in
// their order (/assets/{id}/stack), each member's primary asset read in
// parallel (the opened one reused), failures and duplicates dropped. And a
// fixed list the viewer can walk as it walks the wall (the parts of Browse
// it reads), so a stack opens in the same viewer.
import { signal } from "nsh";
import type { Asset } from "../../lib/assets";
import { api } from "../../lib/session";
import type { Browse } from "./browse";
import type { BrowseItem } from "./types";

type Member = { media_item_id?: string; primary_asset_id?: string; position?: number };

/** web/'s normalizeStackMembers: by position, unknown positions last. */
export const orderMembers = (members: Member[]) => [...members].sort((a, b) => (a.position ?? Number.MAX_SAFE_INTEGER) - (b.position ?? Number.MAX_SAFE_INTEGER));

export async function loadStackAssets(opened: Asset): Promise<Asset[]> {
  const { data, error } = await api.GET("/api/v1/assets/{id}/stack", { params: { path: { id: opened.asset_id } } } as never);
  if (!data) throw error ?? new Error("stack failed");
  const members = orderMembers((data as { stack?: { members?: Member[] } }).stack?.members ?? []);
  const settled = await Promise.allSettled(
    members.map(async (member) => {
      if (!member.primary_asset_id) return undefined;
      if (member.primary_asset_id === opened.asset_id) return opened;
      const response = await api.GET("/api/v1/assets/{id}", { params: { path: { id: member.primary_asset_id } } } as never);
      return response.data as Asset | undefined;
    }),
  );
  const assets = settled.flatMap((result) => (result.status === "fulfilled" && result.value?.asset_id ? [result.value] : []));
  return assets.filter((asset, index) => assets.findIndex((other) => other.asset_id === asset.asset_id) === index);
}

/** A fixed list the viewer walks like the wall: no paging, nothing to reload. */
export function fixedBrowse(assets: Asset[]): Browse {
  const items = signal<Asset[]>(assets);
  // The viewer counts pages as `rows() && loadedCount`: a version from 1, never falsy.
  const rows = signal(1);
  const state = signal({ loading: false, loadingMore: false, hasMore: false, error: null as unknown, total: assets.length });
  const view = {
    item: (index: number): BrowseItem | undefined => {
      const asset = items()[index];
      return asset ? { type: "media_item", id: `media:${asset.asset_id}`, mediaItemId: asset.asset_id, asset } : undefined;
    },
    get loadedCount() {
      return items().length;
    },
    loadMore: async () => undefined,
    reload: async () => undefined,
    rows,
    state,
    patch: (index: number, next: Asset) => {
      items.set(items().map((asset, i) => (i === index ? next : asset)));
      rows.set(rows() + 1);
    },
  };
  return view as unknown as Browse;
}
