import { Skeleton } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { useI18n } from "@/lib/i18n";
import {
  formatSpeciesScore,
  getSpeciesScorePercent,
  TAXONOMY_RANKS,
  type ParsedSpeciesPrediction,
  type TaxonomyRank,
} from "./fieldGuide";
import { InfoSection } from "./info/InfoParts";
import { SpeciesReferenceTrigger } from "./SpeciesReferenceTrigger";

function getRankLabel(t: (key: string) => string, rank: TaxonomyRank) {
  return t(`assets.photos.fullscreen.fieldGuide.ranks.${rank}`);
}

type AssetFieldGuideProps = {
  loading: boolean;
  error: boolean;
  predictions: ParsedSpeciesPrediction[];
};

/**
 * BioCLIP species recognition as a section of the info panel: the best
 * matches with their scores, and the taxonomy of the first. Shown only while
 * there is something to say; the base viewer never depends on it.
 */
export function AssetFieldGuide({ loading, error, predictions }: AssetFieldGuideProps) {
  const { t } = useI18n();
  const primary = predictions[0];
  if (!loading && !error && predictions.length === 0) return null;

  return (
    <InfoSection
      label={t("assets.photos.fullscreen.fieldGuide.topLabels", "BioCLIP Species Recognition")}
      trailing={
        <span className="text-caption text-fg-subtle">
          {loading
            ? t("assets.photos.fullscreen.fieldGuide.loading")
            : error
              ? t("assets.photos.fullscreen.fieldGuide.loadError")
              : t("assets.photos.fullscreen.fieldGuide.predictionsCount", {
                  count: predictions.length,
                })}
        </span>
      }
    >
      {loading ? (
        <div className="flex flex-col gap-3">
          {[0, 1, 2].map((item) => (
            <Skeleton key={item} className="h-8 w-full" />
          ))}
        </div>
      ) : (
        <>
          <ol className="flex flex-col gap-3">
            {predictions.map((prediction, index) => (
              <li key={`${prediction.label}-${index}`} className="flex flex-col gap-1.5">
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex min-w-0 items-center gap-1">
                      <span className="truncate text-body font-medium">
                        {prediction.displayName}
                      </span>
                      <SpeciesReferenceTrigger prediction={prediction} />
                    </div>
                    {prediction.scientificName !== prediction.displayName && (
                      <p className="truncate text-caption text-fg-subtle italic">
                        {prediction.scientificName}
                      </p>
                    )}
                  </div>
                  <span className="shrink-0 text-body font-medium">
                    {formatSpeciesScore(prediction.score)}
                  </span>
                </div>
                <div className="h-1 rounded-full bg-hover">
                  <div
                    className="h-full rounded-full bg-fg-muted"
                    style={{ width: `${getSpeciesScorePercent(prediction.score)}%` }}
                  />
                </div>
              </li>
            ))}
          </ol>
          <DefinitionList
            items={TAXONOMY_RANKS.map((rank) => ({
              label: getRankLabel(t, rank),
              value: primary?.taxonomy[rank],
            }))}
          />
        </>
      )}
    </InfoSection>
  );
}
