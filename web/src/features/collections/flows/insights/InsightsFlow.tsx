import { useMemo } from "react";
import { LedgerPage, PageHeader } from "@/components/page";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useBrowseScope } from "@/features/repositories";
import { useI18n } from "@/lib/i18n.tsx";
import {
  useCameraLensStats,
  useFocalLengthStats,
  useHourlyStats,
  useYearStats,
} from "../../api/useShootingStats";
import { ScopeSelect } from "../../components/ScopeSelect";
import { InsightSection, type InsightRow } from "./InsightSection";

const FOCAL_LENGTH_ROWS = 8;

/** Insights: shooting statistics as Ledger sections of rows with one neutral bar each. */
export default function Insights() {
  const { t, i18n } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const focal = useFocalLengthStats(scopedRepositoryId);
  const cameras = useCameraLensStats(scopedRepositoryId);
  const hours = useHourlyStats(scopedRepositoryId);
  const years = useYearStats(scopedRepositoryId);
  const language = i18n.resolvedLanguage || i18n.language;
  const unknown = t("collections.insights.unknown", "Unknown");

  useBreadcrumbs([
    { label: t("collections.sections.utilities", "Utilities"), to: "/collections/utilities" },
    { label: t("collections.utilities.insights.title", "Insights") },
  ]);

  const focalRows = useMemo<InsightRow[]>(
    () =>
      [...(focal.data?.data ?? [])]
        .filter((bucket) => (bucket.count ?? 0) > 0)
        .sort((a, b) => (b.count ?? 0) - (a.count ?? 0))
        .slice(0, FOCAL_LENGTH_ROWS)
        .map((bucket) => ({
          key: String(bucket.focal_length),
          name: t("collections.insights.focalLengthValue", {
            value: bucket.focal_length ?? 0,
            defaultValue: "{{value}} mm",
          }),
          value: bucket.count ?? 0,
        })),
    [focal.data, t],
  );

  const cameraRows = useMemo<InsightRow[]>(
    () =>
      (cameras.data?.data ?? [])
        .filter((combination) => (combination.count ?? 0) > 0)
        .map((combination) => ({
          key: `${combination.camera_model}:${combination.lens_model}`,
          name: combination.camera_model || unknown,
          qualifier: combination.lens_model || unknown,
          value: combination.count ?? 0,
        })),
    [cameras.data, unknown],
  );

  const hourRows = useMemo<InsightRow[]>(() => {
    const format = new Intl.DateTimeFormat(language, { hour: "numeric" });
    return [...(hours.data?.data ?? [])]
      .filter((bucket) => (bucket.count ?? 0) > 0)
      .sort((a, b) => (a.value ?? 0) - (b.value ?? 0))
      .map((bucket) => ({
        key: String(bucket.value),
        name: format.format(new Date(2000, 0, 1, bucket.value ?? 0)),
        value: bucket.count ?? 0,
      }));
  }, [hours.data, language]);

  const yearRows = useMemo<InsightRow[]>(
    () =>
      [...years.data]
        .filter((entry) => entry.count > 0)
        .sort((a, b) => b.year - a.year)
        .map((entry) => ({
          key: String(entry.year),
          name: String(entry.year),
          value: entry.count,
        })),
    [years.data],
  );

  return (
    <LedgerPage
      header={
        <PageHeader
          title={t("collections.utilities.insights.title", "Insights")}
          actions={<ScopeSelect />}
        />
      }
    >
      <InsightSection
        label={t("collections.insights.focalLengths.title", "Focal lengths")}
        description={t(
          "collections.insights.focalLengths.sentence",
          "The focal lengths you shoot at most.",
        )}
        nameLabel={t("collections.insights.focalLengths.name", "Focal length")}
        rows={focalRows}
        pending={focal.isPending}
        error={focal.error}
        onRetry={() => void focal.refetch()}
        emptySentence={t(
          "collections.insights.focalLengths.empty",
          "No asset records its focal length yet.",
        )}
      />
      <InsightSection
        label={t("collections.insights.bodies.title", "Bodies and lenses")}
        description={t(
          "collections.insights.bodies.sentence",
          "The camera and lens pairs you use most.",
        )}
        nameLabel={t("collections.insights.bodies.name", "Camera")}
        rows={cameraRows}
        pending={cameras.isPending}
        error={cameras.error}
        onRetry={() => void cameras.refetch()}
        emptySentence={t(
          "collections.insights.bodies.empty",
          "No asset records its camera and lens yet.",
        )}
      />
      <InsightSection
        label={t("collections.insights.hours.title", "Hours")}
        description={t(
          "collections.insights.hours.sentence",
          "The hours of the day you take pictures.",
        )}
        nameLabel={t("collections.insights.hours.name", "Hour")}
        rows={hourRows}
        pending={hours.isPending}
        error={hours.error}
        onRetry={() => void hours.refetch()}
        emptySentence={t(
          "collections.insights.hours.empty",
          "No asset records the time it was taken yet.",
        )}
      />
      <InsightSection
        label={t("collections.insights.years.title", "Years")}
        description={t("collections.insights.years.sentence", "How many assets each year holds.")}
        nameLabel={t("collections.insights.years.name", "Year")}
        rows={yearRows}
        pending={years.isPending}
        error={years.error}
        onRetry={() => void years.refetch()}
        emptySentence={t(
          "collections.insights.years.empty",
          "No asset records the year it was taken yet.",
        )}
      />
    </LedgerPage>
  );
}
