import { useState, type KeyboardEvent } from "react";
import { Check, Plus } from "lucide-react";
import { Badge, Button, IconButton, Input, Popover, Spinner } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { $api } from "@/lib/http-commons/queryClient";
import type { components } from "@/lib/http-commons/schema.d.ts";
import { useAssetTags, isManualTag, type AssetTag } from "../../../api/useAssetTags";
import { InfoSection } from "./InfoParts";

type TagSuggestion = components["schemas"]["dto.TagDTO"];

interface TagListProps {
  assetId?: string;
}

/**
 * Tags of the asset in the info panel. Manual tags are managed in a popover
 * (search, check to remove, create); tags the classifier wrote are read-only.
 */
export default function TagList({ assetId }: TagListProps) {
  const { t } = useI18n();
  const { tags, isLoading, addTag, removeTag } = useAssetTags(assetId);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  const manualTags = tags.filter(isManualTag);
  const appliedIds = new Set(tags.map((tag: AssetTag) => tag.tag_id));
  const appliedNames = new Set(tags.map((tag: AssetTag) => (tag.tag_name ?? "").toLowerCase()));

  // Autocomplete suggestions from the whole tag library; only while open.
  const suggestionsQuery = $api.useQuery(
    "get",
    "/api/v1/assets/tags",
    { params: { query: { q: query, limit: 20 } } },
    { enabled: open, staleTime: 30_000 },
  );
  const rawSuggestions: TagSuggestion[] = suggestionsQuery.data?.tags ?? [];
  const suggestions = rawSuggestions.filter(
    (tag) => tag.tag_id != null && !appliedIds.has(tag.tag_id),
  );

  const trimmed = query.trim();
  const exactExists =
    trimmed.length > 0 && appliedNames.has(trimmed.toLowerCase())
      ? true
      : suggestions.some((tag) => (tag.tag_name ?? "").toLowerCase() === trimmed.toLowerCase());
  const showCreate = trimmed.length > 0 && !exactExists;

  const handleCreate = async () => {
    if (!trimmed) return;
    await addTag(trimmed);
    setQuery("");
  };

  const onInputKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key !== "Enter") return;
    event.preventDefault();
    if (showCreate) void handleCreate();
    else if (suggestions[0]?.tag_name) void addTag(suggestions[0].tag_name);
  };

  const picker = (
    <div className="flex w-64 flex-col gap-2">
      <Input
        size="sm"
        autoFocus
        value={query}
        aria-label={t("assets.tags.searchPlaceholder")}
        placeholder={t("assets.tags.searchPlaceholder")}
        onChange={(event) => setQuery(event.target.value)}
        onKeyDown={onInputKeyDown}
      />
      <ul className="flex max-h-56 flex-col overflow-y-auto">
        {manualTags.map((tag) => (
          <li key={tag.tag_id}>
            <Button
              fullWidth
              variant="ghost"
              size="sm"
              className="justify-start"
              leadingIcon={<Check />}
              onClick={() => void removeTag(Number(tag.tag_id))}
            >
              {tag.tag_name}
            </Button>
          </li>
        ))}
        {suggestions.map((tag) => (
          <li key={tag.tag_id}>
            <Button
              fullWidth
              variant="ghost"
              size="sm"
              className="justify-start pl-7"
              onClick={() => void addTag(tag.tag_name ?? "")}
            >
              {tag.tag_name}
            </Button>
          </li>
        ))}
        {showCreate && (
          <li>
            <Button
              fullWidth
              variant="ghost"
              size="sm"
              className="justify-start"
              leadingIcon={<Plus />}
              onClick={() => void handleCreate()}
            >
              {t("assets.tags.create")} {trimmed}
            </Button>
          </li>
        )}
      </ul>
      {suggestionsQuery.isFetching ? (
        <p className="flex items-center gap-2 text-caption text-fg-subtle">
          <Spinner size={12} label={null} />
          {t("assets.tags.loading")}
        </p>
      ) : !showCreate && suggestions.length === 0 && manualTags.length === 0 ? (
        <p className="text-caption text-fg-subtle">{t("assets.tags.noResults")}</p>
      ) : null}
    </div>
  );

  return (
    <InfoSection
      label={t("assets.tags.title")}
      trailing={
        <Popover
          align="end"
          open={open}
          onOpenChange={(next) => {
            setQuery("");
            setOpen(next);
          }}
          aria-label={t("assets.tags.title")}
          trigger={
            <IconButton
              size="sm"
              label={t("assets.tags.add")}
              icon={<Plus />}
              disabled={!assetId}
              pressed={open}
            />
          }
        >
          {picker}
        </Popover>
      }
    >
      {isLoading && tags.length === 0 ? (
        <Spinner size={12} />
      ) : tags.length === 0 ? (
        <p className="text-body text-fg-muted">{t("assets.tags.empty")}</p>
      ) : (
        <div className="flex flex-wrap gap-1.5">
          {tags.map((tag: AssetTag) => (
            <Badge key={tag.tag_id}>{tag.tag_name}</Badge>
          ))}
        </div>
      )}
    </InfoSection>
  );
}
