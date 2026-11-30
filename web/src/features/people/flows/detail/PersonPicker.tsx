import { useMemo, useState } from "react";
import { Search } from "lucide-react";
import { Alert, Avatar, Checkbox, Input, RadioGroup, Skeleton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { assetUrls } from "@/lib/assets/assetUrls";
import { usePeople } from "../../api/usePeople";

type PersonPickerProps = {
  /** Person IDs to exclude from the list (e.g. the target/self). */
  excludeIds?: number[];
  /** Currently selected person IDs. */
  selectedIds: number[];
  onChange: (next: number[]) => void;
  /** Allow selecting more than one person. Defaults to single-select. */
  multiSelect?: boolean;
  /** Include hidden people in the searchable list. */
  includeHidden?: boolean;
};

/**
 * Searchable list of people with single or multiple choice, shared by the
 * merge and move-face dialogs so both have one mental model. Hidden people are
 * left out unless `includeHidden` is set.
 */
export default function PersonPicker({
  excludeIds = [],
  selectedIds,
  onChange,
  multiSelect = false,
  includeHidden = false,
}: PersonPickerProps) {
  const { t } = useI18n();
  const [search, setSearch] = useState("");
  const { people, isLoading, isError } = usePeople({ includeHidden, limit: 100 });

  const options = useMemo(() => {
    const needle = search.trim().toLowerCase();
    const excluded = new Set(excludeIds);
    return people
      .filter((person) => !excluded.has(person.person_id ?? -1))
      .filter((person) => !needle || (person.name ?? "").toLowerCase().includes(needle))
      .map((person) => {
        const id = person.person_id ?? 0;
        const name = person.name || t("people.unnamed", "Unnamed");
        return {
          id,
          name,
          count: person.asset_count ?? 0,
          label: (
            <span className="inline-flex items-center gap-2">
              <Avatar
                size={24}
                name={person.name ?? ""}
                src={person.has_cover ? assetUrls.getPersonCoverUrl(id) : null}
              />
              {name}
            </span>
          ),
        };
      });
  }, [excludeIds, people, search, t]);

  const countOf = (count: number) => t("people.photosCount", "{{count}} assets", { count });

  return (
    <div className="flex flex-col gap-3">
      <Input
        type="search"
        size="sm"
        leadingIcon={<Search />}
        aria-label={t("people.picker.searchPlaceholder", "Search people")}
        placeholder={t("people.picker.searchPlaceholder", "Search people")}
        value={search}
        onChange={(event) => setSearch(event.target.value)}
      />
      <div className="max-h-72 overflow-y-auto">
        {isLoading ? (
          <div className="flex flex-col gap-3" aria-busy="true">
            {Array.from({ length: 4 }, (_, index) => (
              <Skeleton key={index} className="h-9 w-full" />
            ))}
          </div>
        ) : isError ? (
          <Alert tone="danger">{t("people.loadError", "People could not be loaded.")}</Alert>
        ) : options.length === 0 ? (
          <p className="py-4 text-fg-muted">{t("people.picker.empty", "No matching people")}</p>
        ) : multiSelect ? (
          <div
            className="flex flex-col gap-3"
            role="group"
            aria-label={t("collections.sections.people", "People")}
          >
            {options.map((option) => (
              <Checkbox
                key={option.id}
                label={option.label}
                description={countOf(option.count)}
                checked={selectedIds.includes(option.id)}
                onCheckedChange={(checked) =>
                  onChange(
                    checked
                      ? [...selectedIds, option.id]
                      : selectedIds.filter((id) => id !== option.id),
                  )
                }
              />
            ))}
          </div>
        ) : (
          <RadioGroup
            aria-label={t("collections.sections.people", "People")}
            value={selectedIds[0] ? String(selectedIds[0]) : ""}
            onValueChange={(next) => onChange([Number(next)])}
            options={options.map((option) => ({
              value: String(option.id),
              label: option.label,
              description: countOf(option.count),
            }))}
          />
        )}
      </div>
    </div>
  );
}
