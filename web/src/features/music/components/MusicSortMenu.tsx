import { ArrowUpDown, Check } from "lucide-react";
import { Button, Menu, MenuItem } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";

export type MusicSortValue = "" | "title" | "artist" | "album" | "track";

export default function MusicSortMenu({
  sort,
  onSortChange,
  emptyLabel,
}: {
  sort: MusicSortValue;
  onSortChange: (value: MusicSortValue) => void;
  /** Label for the "" (default) option. Defaults to "Recently added"; playlists pass "Playlist order". */
  emptyLabel?: string;
}) {
  const { t } = useI18n();
  const defaultLabel = emptyLabel ?? t("music.tracks.sort.recent", "Recently added");
  const options: Array<[MusicSortValue, string]> = [
    ["", defaultLabel],
    ["title", t("music.tracks.sort.title", "Title")],
    ["artist", t("music.tracks.sort.artist", "Artist")],
    ["album", t("music.tracks.sort.album", "Album")],
    ["track", t("music.tracks.sort.track", "Track number")],
  ];
  const current = options.find(([value]) => value === sort)?.[1] ?? defaultLabel;
  const label = t("music.tracks.sortBy", "Sort by {{sort}}", { sort: current });
  return (
    <Menu
      align="end"
      trigger={
        <Button size="sm" variant="ghost" leadingIcon={<ArrowUpDown />} aria-label={label}>
          <span className="hidden sm:inline">{label}</span>
        </Button>
      }
    >
      {options.map(([value, label]) => (
        <MenuItem
          key={value}
          icon={value === sort ? <Check /> : <span className="size-4" />}
          onSelect={() => onSortChange(value)}
        >
          {label}
        </MenuItem>
      ))}
    </Menu>
  );
}
