import { useCallback, useEffect, useState } from "react";
import {
  clearRecentEdits,
  readRecentEdits,
  STUDIO_RECENT_EDITS_KEY,
  type RecentEditRecord,
} from "./recentEdits";

export type RecentEdits = {
  /** The assets last edited in Studio, newest first. */
  edits: RecentEditRecord[];
  clear: () => void;
};

/**
 * The assets last edited in Studio, for the "Edited" view in Utilities. The
 * list is browser-local convenience state: it follows this browser's edits
 * (including other tabs) and is not the server's record of sidecars.
 */
export function useRecentEdits(): RecentEdits {
  const [edits, setEdits] = useState<RecentEditRecord[]>(() => readRecentEdits());

  useEffect(() => {
    const onStorage = (event: StorageEvent) => {
      if (event.key === null || event.key === STUDIO_RECENT_EDITS_KEY) setEdits(readRecentEdits());
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, []);

  const clear = useCallback(() => {
    clearRecentEdits();
    setEdits([]);
  }, []);

  return { edits, clear };
}
