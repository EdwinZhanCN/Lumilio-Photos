import type { RepositoryOption } from "@/features/repositories";

/** Why an upload cannot start right now. */
export type BlockedReason = "offline" | "low_space" | "unavailable";

/**
 * The reason an upload to this target cannot start, or `undefined` when it can.
 * Eligibility is the Server's admission decision on the target; the client does
 * not derive it. A missing target counts as unavailable.
 */
export function blockedReasonFor(input: {
  online: boolean;
  target: RepositoryOption | undefined;
}): BlockedReason | undefined {
  if (!input.online) return "offline";
  const { target } = input;
  if (!target || !target.upload.allowed) {
    const lowSpace =
      target !== undefined &&
      target.upload.reasons.some((reason) => reason === "low_space" || reason === "paused");
    return lowSpace ? "low_space" : "unavailable";
  }
  return undefined;
}
