import { Search } from "lucide-react";
import { Button, Input } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import type { LumenRegion } from "../../model/lumenMap";

interface LumenBarProps {
  /** The named top-level regions, largest first; empty while there is no map. */
  subjects: readonly LumenRegion[];
  query: string;
  onQueryChange: (query: string) => void;
  /** The subject whose region is lit, or `null`. */
  chip: string | null;
  onChipChange: (regionId: string | null) => void;
  /** The search is disabled while there is no map to search. */
  disabled: boolean;
  /** A search that matches no subject says so. */
  noMatch: boolean;
}

/**
 * The one bar over the map: the title, a search field, and subject chips.
 * Pressing a chip lights its region and dims the rest; pressing it again
 * puts everything back.
 */
export function LumenBar({
  subjects,
  query,
  onQueryChange,
  chip,
  onChipChange,
  disabled,
  noMatch,
}: LumenBarProps) {
  const { t } = useI18n();
  return (
    <div className="pointer-events-none absolute inset-x-0 top-0 flex flex-wrap items-center gap-x-4 gap-y-2 bg-scrim px-4 py-3">
      <h1 className="pointer-events-auto text-title">
        {t("settings.nav.lumen", "Lumen Intelligence")}
      </h1>
      <div className="pointer-events-auto w-48 max-w-full">
        <Input
          size="sm"
          type="search"
          leadingIcon={<Search />}
          value={query}
          disabled={disabled}
          aria-label={t("monitor.lumen.search.label", "Search subjects")}
          placeholder={t("monitor.lumen.search.placeholder", "Search subjects")}
          onChange={(event) => onQueryChange(event.target.value)}
        />
      </div>
      {subjects.length > 0 ? (
        <div
          role="group"
          aria-label={t("monitor.lumen.chips.label", "Subjects")}
          className="pointer-events-auto flex flex-wrap gap-1"
        >
          {subjects.map((region) => (
            <Button
              key={region.id}
              size="sm"
              aria-pressed={chip === region.id}
              className="aria-pressed:border-on-media-border aria-pressed:bg-hover aria-pressed:text-fg"
              onClick={() => onChipChange(chip === region.id ? null : region.id)}
            >
              {region.name}
            </Button>
          ))}
        </div>
      ) : null}
      {noMatch ? (
        <p role="status" className="pointer-events-auto text-caption text-on-media-muted">
          {t("monitor.lumen.search.noMatch", "No subject matches that.")}
        </p>
      ) : null}
    </div>
  );
}
