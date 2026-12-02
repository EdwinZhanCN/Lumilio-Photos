import { useContextStore } from "@/lib/assistant";
import { useLumilioChatStore } from "./chatStore";
import { useIslandStore } from "./islandStore";

/** Clear all user-scoped Lumilio state at the application session boundary. */
export function resetLumilioSession(): void {
  useLumilioChatStore.getState().resetSession();
  useContextStore.getState().resetSession();
  useIslandStore.getState().setMode("search");
}
