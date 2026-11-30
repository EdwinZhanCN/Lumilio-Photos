import { useOptimistic, useTransition } from "react";
import type { Asset } from "@/lib/http-commons";
import { useAssetActions } from "../../../api/useAssetActions";

/**
 * The two edits the info panel makes in place, rating and description, with
 * optimistic state that reverts on failure. Shared by every kind's info view.
 */
export function useAssetEdits(asset: Asset, onAssetUpdate?: (updated: Asset) => void) {
  const [isPending, startTransition] = useTransition();
  const { updateRating, updateDescription } = useAssetActions();
  const [rating, setRating] = useOptimistic(asset.rating || 0, (_, next: number) => next);
  const [description, setDescription] = useOptimistic(
    asset.specific_metadata?.description || "",
    (_, next: string) => next,
  );

  const changeRating = (next: number) => {
    if (!asset.asset_id || isPending) return;
    startTransition(async () => {
      setRating(next);
      try {
        await updateRating(asset.asset_id!, next);
        onAssetUpdate?.({ ...asset, rating: next } as Asset);
      } catch (error) {
        console.error("Failed to update rating:", error);
      }
    });
  };

  const changeDescription = (next: string) => {
    if (!asset.asset_id || isPending) return;
    startTransition(async () => {
      setDescription(next);
      try {
        await updateDescription(asset.asset_id!, next);
        onAssetUpdate?.({
          ...asset,
          specific_metadata: { ...asset.specific_metadata, description: next },
        } as Asset);
      } catch (error) {
        console.error("Failed to update description:", error);
      }
    });
  };

  return { isPending, rating, description, changeRating, changeDescription };
}
