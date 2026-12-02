import type { components, paths } from "@/lib/http-commons/schema.d.ts";

type Schemas = components["schemas"];
type Paths = paths;

export type DuplicateSummary = Schemas["DuplicateSummaryDTO"];
export type DuplicateGroup = Schemas["DuplicateGroupDTO"];
export type DuplicateAsset = Schemas["DuplicateAssetDTO"];
export type DuplicateEdge = Schemas["DuplicateEdgeDTO"];
export type ListDuplicateGroupsResponse = Schemas["ListDuplicateGroupsResponseDTO"];
export type DetectDuplicatesRequest = Schemas["DetectDuplicatesRequestDTO"];
export type DetectDuplicatesResponse = Schemas["DetectDuplicatesResponseDTO"];
export type MergeDuplicateGroupRequest = Schemas["MergeDuplicateGroupRequestDTO"];
export type MergeDuplicateGroupResponse = Schemas["MergeDuplicateGroupResponseDTO"];
export type MergeDuplicatePolicy = Schemas["MergeDuplicatePolicyDTO"];

export type ListDuplicateGroupsParams = NonNullable<
  Paths["/api/v1/duplicates/groups"]["get"]["parameters"]["query"]
>;

export type DuplicateStatus = "pending" | "merged" | "dismissed";
export type DuplicateMethod = "exact" | "phash" | "mixed";
