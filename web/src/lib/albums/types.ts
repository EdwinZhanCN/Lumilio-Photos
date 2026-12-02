import type { components, paths } from "@/lib/http-commons/schema.d.ts";

type Schemas = components["schemas"];
type Paths = paths;

export type Album = Schemas["GetAlbumResponseDTO"];
export type ListAlbumsResponse = Schemas["ListAlbumsResponseDTO"];
export type CreateAlbumRequest = Schemas["CreateAlbumRequestDTO"];
export type UpdateAlbumRequest = Schemas["UpdateAlbumRequestDTO"];
export type AddAssetToAlbumRequest = Schemas["AddAssetToAlbumRequestDTO"];
export type UpdateAssetPositionRequest = Schemas["UpdateAssetPositionRequestDTO"];
export type MessageResponse = Schemas["MessageResponseDTO"];

export type ListAlbumsParams = NonNullable<Paths["/api/v1/albums"]["get"]["parameters"]["query"]>;
