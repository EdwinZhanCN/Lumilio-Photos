import { lazy, Suspense } from "react";
import { useSearchParams } from "react-router-dom";
import { LumenIntelligencePage } from "../flows/lumen/LumenIntelligencePage";

/**
 * The development preview feeds the page a deterministic fixture through the
 * same adapter types the Server will fill. `import.meta.env.DEV` is replaced
 * by a constant at build time, so the preview and the fixture are absent from
 * a production bundle.
 */
const FixturePreview = import.meta.env.DEV
  ? lazy(() => import("../flows/lumen/fixture/FixturePreview"))
  : null;

/** `/settings/lumen`: the map of meaning. */
export default function LumenIntelligence() {
  const [params] = useSearchParams();
  if (import.meta.env.DEV && FixturePreview && params.get("preview") === "fixture") {
    return (
      <Suspense fallback={null}>
        <FixturePreview />
      </Suspense>
    );
  }
  return <LumenIntelligencePage />;
}
