import type { components } from "@/lib/http-commons/schema";

type Schemas = components["schemas"];

export type CloudCredential = Schemas["CloudCredentialDTO"];
export type CloudProvider = Schemas["CloudProviderDTO"];
export type CloudAuthChallenge = Schemas["CloudAuthChallengeDTO"];
export type CloudProviderField = Schemas["CloudProviderFieldDTO"];
export type CloudImportRun = Schemas["CloudImportRunDTO"];
export type RepositoryCloudStatus = Schemas["RepositoryCloudStatusDTO"];
