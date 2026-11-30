import type { BrowseGroup } from "../../../types";

export interface AssetGalleryProps {
  browseGroups: BrowseGroup[];
  openCarousel: (assetId: string, opts?: { bestTsMs?: number }) => void;
  onLoadMore: () => void;
  hasMore: boolean;
  isLoadingMore: boolean;
  isLoading?: boolean;
  columns?: number;
  className?: string;
  emptyStateTitle?: string;
  emptyStateDescription?: string;
  /**
   * The key of the group holding the best matches of a semantic search. It is
   * drawn as one taller row; the wall continues at the normal height.
   */
  bestMatchGroupKey?: string;
}

/** Search groups carry no date and no header; only dated groups are labelled. */
export const groupHasHeader = (groupKey: string) =>
  !groupKey.startsWith("search:") && !groupKey.startsWith("flat:");
