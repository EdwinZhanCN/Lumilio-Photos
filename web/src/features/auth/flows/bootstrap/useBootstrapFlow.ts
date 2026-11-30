import { useState } from "react";
import { useNavigate } from "react-router-dom";
import type { RepositoryStorageStrategy } from "@/features/repositories";
import { usePreference } from "@/lib/preferences/preferences";
import { useRegistrationFlow } from "../registration/useRegistrationFlow.ts";

export function buildBootstrapPrimaryRepositoryRequest(
  name: string,
  storageStrategy: RepositoryStorageStrategy,
  assessmentToken?: string,
  acknowledgedRisks?: readonly string[],
) {
  return { name, storageStrategy, assessmentToken, acknowledgedRisks };
}

/** First-run setup has four numbered steps: account, storage, security, first photographs. */
export const BOOTSTRAP_STEP_COUNT = 4;

/**
 * Composes first-admin registration with the Primary Repository setup step.
 * The account is created first because the storage step needs the signed-in
 * administrator; the optional two-factor steps follow storage, then the first
 * photographs. The storage step itself is the shared primary-setup flow,
 * which reads the Server's review of the target and creates or adopts
 * accordingly.
 */
export function useBootstrapFlow() {
  const navigate = useNavigate();
  const [storageDone, setStorageDone] = useState(false);
  const [securityDone, setSecurityDone] = useState(false);
  const [language, setLanguage] = usePreference("language");
  const [region, setRegion] = usePreference("region");

  const registration = useRegistrationFlow({ onComplete: () => setSecurityDone(true) });
  const accountCreated = registration.step !== "credentials";
  const current = securityDone ? 4 : storageDone ? 3 : accountCreated ? 2 : 1;

  return {
    ...registration,
    current,
    total: BOOTSTRAP_STEP_COUNT,
    completeStorage: () => setStorageDone(true),
    language,
    setLanguage,
    region,
    setRegion,
    openLibrary: () => void navigate("/", { replace: true }),
  };
}
