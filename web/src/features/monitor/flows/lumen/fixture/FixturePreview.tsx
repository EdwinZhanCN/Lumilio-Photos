import { useEffect, useMemo, useState } from "react";
import { Button } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import type { LumenFacts, LumenMapState, LumenRegion } from "../../../model/lumenMap";
import { LumenIntelligenceView } from "../LumenIntelligenceView";
import { renderFixtureAtlas } from "./atlas";
import { generateFixture } from "./generateFixture";
import { createFixtureSource } from "./source";

/**
 * Development only (`/settings/lumen?preview=fixture`): the page fed by a
 * generated collection through the adapter types, with a button that finishes
 * the waiting assets one by one so arrivals can be watched. Nothing here
 * reaches a production bundle.
 */
export default function FixturePreview() {
  const { t } = useI18n();
  const [fixture] = useState(() => {
    const plain = generateFixture();
    return generateFixture({ atlasUrl: renderFixtureAtlas(plain) });
  });
  const [regions, setRegions] = useState<readonly LumenRegion[]>(fixture.regions);
  const source = useMemo(() => createFixtureSource(fixture, setRegions), [fixture]);
  const [released, setReleased] = useState(0);
  const [reading, setReading] = useState(false);

  useEffect(() => {
    if (!reading) return;
    const timer = window.setInterval(() => {
      source.release(1);
      setReleased(source.released);
      if (source.released >= fixture.waiting.length) {
        window.clearInterval(timer);
        setReading(false);
      }
    }, 130);
    return () => window.clearInterval(timer);
  }, [reading, source, fixture]);

  const map = useMemo<LumenMapState>(
    () => ({ status: "ready", data: source.state.data, regions }),
    [source, regions],
  );
  const facts = useMemo<LumenFacts>(() => {
    const understood = fixture.placed.length + released;
    return {
      coverage: {
        status: "ready",
        reindexJobs: 0,
        items: [
          { capability: "semantic", understood, total: fixture.total },
          { capability: "video_semantic", understood: 0, total: 0 },
          {
            capability: "face",
            understood: Math.round(fixture.total * 0.46),
            total: fixture.total,
          },
          { capability: "ocr", understood: Math.round(fixture.total * 0.3), total: fixture.total },
          { capability: "bioclip", understood: 12, total: 31 },
        ],
      },
      nodes: {
        status: "ready",
        discoveryDegraded: false,
        items: [
          {
            id: "nas-n100.local",
            verdict: "active",
            capabilities: ["semantic", "video_semantic", "ocr"],
            ratePerMinute: 12,
            errorCode: null,
          },
          {
            id: "studio-mac.local",
            verdict: "active",
            capabilities: ["semantic", "video_semantic", "face", "ocr", "bioclip"],
            ratePerMinute: 41,
            errorCode: null,
          },
        ],
      },
    };
  }, [fixture, released]);

  return (
    <LumenIntelligenceView
      map={map}
      facts={facts}
      onReindex={() => {}}
      devControl={
        <Button
          size="sm"
          disabled={reading || released >= fixture.waiting.length}
          onClick={() => setReading(true)}
        >
          {t("monitor.lumen.preview.read", "Let Lumen read them")}
        </Button>
      }
    />
  );
}
