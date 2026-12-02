import type { components } from "@/lib/http-commons/schema.d.ts";

type PeopleSchemas = components["schemas"];

export type PersonSummary = PeopleSchemas["PersonSummaryDTO"];
export type PersonDetail = PeopleSchemas["PersonDetailDTO"];
export type ListPeopleResponse = PeopleSchemas["ListPeopleResponseDTO"];
export type FaceClusterRebuildResponse = PeopleSchemas["FaceClusterRebuildResponseDTO"];
export type PersonSummaryList = NonNullable<ListPeopleResponse["people"]>;
export type UpdatePersonRequest = PeopleSchemas["UpdatePersonRequestDTO"];

export type PersonFace = PeopleSchemas["PersonFaceDTO"];
export type ListPersonFacesResponse = PeopleSchemas["ListPersonFacesResponseDTO"];
export type PersonFaceList = NonNullable<ListPersonFacesResponse["faces"]>;
export type MergePeopleRequest = PeopleSchemas["MergePeopleRequestDTO"];
export type MoveFaceRequest = PeopleSchemas["MoveFaceRequestDTO"];
export type SetPersonCoverRequest = PeopleSchemas["SetPersonCoverRequestDTO"];
export type SetPersonHiddenRequest = PeopleSchemas["SetPersonHiddenRequestDTO"];
export type PersonCorrectionResponse = PeopleSchemas["PersonCorrectionResponseDTO"];
