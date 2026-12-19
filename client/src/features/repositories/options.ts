// Repositories as upload and browse targets (web/'s repositoryOptions and the
// Repository half of storageEntities' display name): /api/v1/storage/targets.
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { api } from "../../lib/session";

type StorageTargetsResponse = components["schemas"]["StorageTargetsResponseDTO"];

export type RepositoryRole = "primary" | "regular" | "unknown";
export type AdmissionDecision = { allowed: boolean; reasons: readonly string[] };
export type RepositoryOption = {
  entityType: "repository";
  id: string;
  rawName: string;
  role: RepositoryRole;
  read: AdmissionDecision;
  upload: AdmissionDecision;
};

export function normalizeRepositoryRole(role?: string, isPrimary = false): RepositoryRole {
  if (isPrimary || role === "primary") return "primary";
  if (!role || role === "regular") return "regular";
  return "unknown";
}

export function normalizeAdmissionDecision(decision?: components["schemas"]["AdmissionDecisionDTO"]): AdmissionDecision {
  return { allowed: decision?.allowed === true, reasons: decision?.reasons ?? [] };
}

export function normalizeRepositoryOptions(data?: StorageTargetsResponse): RepositoryOption[] {
  return (data?.targets ?? []).map((target) => ({
    entityType: "repository",
    id: target.id ?? "",
    rawName: target.name ?? "",
    role: normalizeRepositoryRole(target.role),
    read: normalizeAdmissionDecision(target.read),
    upload: normalizeAdmissionDecision(target.upload),
  }));
}

/** The Primary Repository by its product term, any other by its name. */
export function repositoryDisplayName(repository: RepositoryOption): string {
  return repository.role === "primary" ? t("productTerms.primaryRepository") : repository.rawName;
}

export async function loadRepositoryOptions(): Promise<RepositoryOption[]> {
  const { data } = await api.GET("/api/v1/storage/targets");
  return normalizeRepositoryOptions(data as StorageTargetsResponse | undefined);
}
