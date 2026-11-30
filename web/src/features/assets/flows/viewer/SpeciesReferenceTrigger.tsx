import { ExternalLink, ImageOff, Telescope } from "lucide-react";
import { useMemo, useState } from "react";
import { Badge, IconButton, Popover, Skeleton } from "@lumilio/ui";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import type { ParsedSpeciesPrediction } from "./fieldGuide";

/** A species' reference from iNaturalist and Wikipedia, fetched only when opened. */
export function SpeciesReferenceTrigger({ prediction }: { prediction: ParsedSpeciesPrediction }) {
  const [isOpen, setIsOpen] = useState(false);
  const { t, i18n } = useI18n();
  const locale = useMemo(
    () =>
      (i18n.resolvedLanguage || i18n.language || "en").toLowerCase().startsWith("zh") ? "zh" : "en",
    [i18n.language, i18n.resolvedLanguage],
  );
  const referenceQuery = $api.useQuery(
    "get",
    "/api/v1/species/reference",
    {
      params: {
        query: {
          scientific_name: prediction.scientificName,
          common_name: prediction.commonName ?? prediction.displayName,
          locale,
        },
      },
    },
    {
      enabled: isOpen,
      staleTime: 24 * 60 * 60 * 1000,
      retry: 1,
    },
  );
  const reference = referenceQuery.data;

  return (
    <Popover
      open={isOpen}
      onOpenChange={setIsOpen}
      align="start"
      side="bottom"
      aria-label={t("assets.photos.fullscreen.fieldGuide.reference")}
      trigger={
        <IconButton
          size="sm"
          label={t("assets.photos.fullscreen.fieldGuide.reference")}
          icon={<Telescope />}
        />
      }
    >
      <div className="flex w-80 max-w-full flex-col gap-3">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <p className="text-body font-medium">
              {t("assets.photos.fullscreen.fieldGuide.reference")}
            </p>
            <p className="text-caption text-fg-subtle">
              {t("assets.photos.fullscreen.fieldGuide.fromINaturalist")}
            </p>
          </div>
          {reference?.reference_url && (
            <IconButton
              size="sm"
              label={t("assets.photos.fullscreen.fieldGuide.openINaturalist")}
              icon={<ExternalLink />}
              render={<a href={reference.reference_url} target="_blank" rel="noreferrer" />}
            />
          )}
        </div>
        {referenceQuery.isLoading ? (
          <div className="flex gap-3">
            <Skeleton className="h-20 w-18" />
            <div className="flex flex-1 flex-col gap-2">
              <Skeleton className="h-4 w-32" />
              <Skeleton className="h-3 w-full" />
              <Skeleton className="h-3 w-5/6" />
            </div>
          </div>
        ) : reference ? (
          <div className="flex flex-col gap-3">
            <div className="flex gap-3">
              {reference.image_url ? (
                <img
                  src={reference.image_url}
                  alt={reference.common_name ?? reference.scientific_name ?? prediction.displayName}
                  className="h-20 w-18 shrink-0 rounded-md object-cover"
                  loading="lazy"
                />
              ) : (
                <div className="grid h-20 w-18 shrink-0 place-items-center rounded-md bg-bg-sunken text-fg-faint">
                  <ImageOff className="size-5" aria-hidden />
                </div>
              )}
              <div className="min-w-0">
                <h4 className="truncate text-body font-medium">
                  {reference.common_name ?? prediction.displayName}
                </h4>
                {reference.scientific_name && (
                  <p className="truncate text-caption text-fg-subtle italic">
                    {reference.scientific_name}
                  </p>
                )}
                {reference.wikipedia_summary && (
                  <p className="mt-1.5 line-clamp-3 text-caption text-fg-muted">
                    {reference.wikipedia_summary}
                  </p>
                )}
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2 text-caption text-fg-subtle">
              {reference.image_license && <Badge>{reference.image_license}</Badge>}
              {reference.wikipedia_url && (
                <a
                  href={reference.wikipedia_url}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1 text-accent-text underline-offset-2 hover:underline"
                >
                  {t("assets.photos.fullscreen.fieldGuide.openWikipedia")}
                  <ExternalLink className="size-3" aria-hidden />
                </a>
              )}
              {reference.image_attribution && (
                <span className="min-w-0 truncate">{reference.image_attribution}</span>
              )}
            </div>
          </div>
        ) : (
          <p className="text-caption text-fg-muted">
            {t("assets.photos.fullscreen.fieldGuide.referenceError")}
          </p>
        )}
      </div>
    </Popover>
  );
}
