import type { AssetsBulkActionId, AssetsBulkActionInput } from "@/lib/assets/bulkActions";
import type { BrowseItem } from "../../../types";

export interface SelectionActionOptions {
  browseItems?: BrowseItem[];
  bulkActions?: AssetsBulkActionInput;
  hiddenBulkActions?: readonly AssetsBulkActionId[];
}
