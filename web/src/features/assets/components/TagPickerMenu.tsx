import { Plus } from "lucide-react";
import type { CSSProperties, KeyboardEvent } from "react";
import { Checkbox, cx, Input } from "@lumilio/ui";

export interface TagPickerItem {
  id: string | number;
  name: string;
}

interface TagPickerMenuProps {
  query: string;
  onQueryChange: (q: string) => void;
  /** Already-selected items, rendered checked at the top. */
  checked: TagPickerItem[];
  /** Unselected library matches, rendered unchecked. */
  suggestions: TagPickerItem[];
  onToggleChecked: (item: TagPickerItem) => void;
  onSelectSuggestion: (item: TagPickerItem) => void;
  /** Optional "create new tag" row (omitted in filter mode). */
  showCreate?: boolean;
  createLabel?: string;
  onCreate?: () => void;
  loading?: boolean;
  placeholder: string;
  loadingText: string;
  noResultsText: string;
  autoFocus?: boolean;
  onKeyDown?: (e: KeyboardEvent<HTMLInputElement>) => void;
  /** Disable the search input and all tag rows. */
  disabled?: boolean;
  className?: string;
  style?: CSSProperties;
}

/**
 * A search box over a checkable list of tags. Used both for editing an
 * asset's tags (with "create") and for filtering the wall by tags
 * (multi-select, no "create"). Purely presentational: the parent owns the data
 * and decides what checking or unchecking means.
 */
export default function TagPickerMenu({
  query,
  onQueryChange,
  checked,
  suggestions,
  onToggleChecked,
  onSelectSuggestion,
  showCreate = false,
  createLabel,
  onCreate,
  loading = false,
  placeholder,
  loadingText,
  noResultsText,
  autoFocus = false,
  onKeyDown,
  disabled = false,
  className,
  style,
}: TagPickerMenuProps) {
  const isEmpty = !showCreate && suggestions.length === 0 && checked.length === 0;

  return (
    <div style={style} className={cx("flex flex-col gap-2", className)}>
      <Input
        size="sm"
        // eslint-disable-next-line jsx-a11y/no-autofocus -- opened on purpose from a dialog
        autoFocus={autoFocus}
        value={query}
        placeholder={placeholder}
        aria-label={placeholder}
        disabled={disabled}
        onChange={(e) => onQueryChange(e.target.value)}
        onKeyDown={onKeyDown}
      />
      <ul className="flex max-h-48 flex-col overflow-y-auto rounded-md border border-border p-1">
        {checked.map((item) => (
          <li key={`checked-${item.id}`} className="flex h-8 items-center px-2">
            <Checkbox
              checked
              disabled={disabled}
              onCheckedChange={() => onToggleChecked(item)}
              label={<span className="truncate">{item.name}</span>}
            />
          </li>
        ))}
        {suggestions.map((item) => (
          <li key={`suggest-${item.id}`} className="flex h-8 items-center px-2">
            <Checkbox
              checked={false}
              disabled={disabled}
              onCheckedChange={() => onSelectSuggestion(item)}
              label={<span className="truncate">{item.name}</span>}
            />
          </li>
        ))}
        {showCreate && onCreate ? (
          <li>
            <button
              type="button"
              onClick={onCreate}
              className="flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-left text-body hover:bg-hover"
            >
              <Plus className="size-4 shrink-0" aria-hidden="true" />
              <span className="min-w-0 flex-1 truncate">{createLabel}</span>
            </button>
          </li>
        ) : null}
        {isEmpty ? (
          <li className="px-2 py-1.5 text-caption text-fg-subtle">
            {loading ? loadingText : noResultsText}
          </li>
        ) : null}
      </ul>
    </div>
  );
}
