import type { components, paths } from "@/lib/http-commons/schema.d.ts";

type Schemas = components["schemas"];
type Paths = paths;

export type Asset = Schemas["AssetDTO"];
export type AssetListResponse = Schemas["AssetListResponseDTO"];
export type AssetTypesResponse = Schemas["AssetTypesResponseDTO"];
export type MessageResponse = Schemas["MessageResponseDTO"];
export type AssetFilter = Schemas["AssetFilterDTO"];
export type FilenameFilter = Schemas["FilenameFilterDTO"];
export type DateRange = Schemas["DateRangeDTO"];
export type FilterOptionsResponse = Schemas["OptionsResponseDTO"];
export type UpdateAssetRequest = Schemas["UpdateAssetRequestDTO"];
export type UpdateRatingRequest = Schemas["UpdateRatingRequestDTO"];
export type UpdateLikeRequest = Schemas["UpdateLikeRequestDTO"];
export type UpdateRatingAndLikeRequest = Schemas["UpdateRatingAndLikeRequestDTO"];
export type UpdateDescriptionRequest = Schemas["UpdateDescriptionRequestDTO"];
export type ReprocessAssetRequest = Schemas["ReprocessAssetRequestDTO"];
export type ReprocessAssetResponse = Schemas["ReprocessAssetResponseDTO"];
export type GetAssetByIdParams = NonNullable<
  Paths["/api/v1/assets/{id}"]["get"]["parameters"]["query"]
>;

// ===== Stack Types =====
export type StackPreview = Schemas["StackPreviewDTO"];
export type StackDTO = Schemas["StackDTO"];
export type StackMemberDTO = Schemas["StackMemberDTO"];
export type StackByAssetResponse = Schemas["StackByAssetResponseDTO"];
export type MediaItemDTO = Schemas["MediaItemDTO"];
export type MediaItemComponentDTO = Schemas["MediaItemComponentDTO"];
export type MediaItemByAssetResponse = Schemas["MediaItemByAssetResponseDTO"];
export type AutoDetectStacksResponse = Schemas["AutoDetectStacksResponseDTO"];
export type CreateManualStackRequest = Schemas["CreateManualStackRequestDTO"];
