import type { ReactNode } from "react";
import { Spinner } from "@lumilio/ui";

/** Full-route fallback used by every lazy application route. */
export default function RouteLoadingFallback(): ReactNode {
  return (
    <div className="flex h-full items-start px-6 py-10">
      <Spinner size={20} className="text-fg-subtle" />
    </div>
  );
}
