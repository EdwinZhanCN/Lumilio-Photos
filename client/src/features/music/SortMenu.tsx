// web/'s MusicSortMenu: a quiet "Sort by …" button whose menu checks the
// current order. "" keeps the source's order: recently added for the library,
// the playlist's own order for a playlist (`emptyLabel`).
import { windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, IconButton } from "lumilio-ui";
import { Menu } from "lumilio-ui/overlays";

export type MusicSortValue = "" | "title" | "artist" | "album" | "track";

export function SortMenu(props: { sort: MusicSortValue; onSortChange: (value: MusicSortValue) => void; emptyLabel?: string }) {
  const options = (): Array<[MusicSortValue, string]> => [
    ["", props.emptyLabel ?? t("music.tracks.sort.recent")],
    ["title", t("music.tracks.sort.title")],
    ["artist", t("music.tracks.sort.artist")],
    ["album", t("music.tracks.sort.album")],
    ["track", t("music.tracks.sort.track")],
  ];
  const label = () => t("music.tracks.sortBy", { sort: options().find(([value]) => value === props.sort)?.[1] ?? options()[0][1] });
  // web/ hides the words below `sm`: the button keeps its name and icon.
  const narrow = () => windowSize().width < 640;
  return (
    <Menu
      items={options().map(([value, title]) => ({ id: value || "default", label: title, checked: value === props.sort }))}
      onSelect={(id) => props.onSortChange((id === "default" ? "" : id) as MusicSortValue)}
      trigger={
        <If when={narrow()} else={<Button size="sm" variant="ghost" leadingIcon="lucide/arrow-up-down" label={label()} onPress={() => {}} />}>
          <IconButton size="sm" hasPopup label={label()} icon={<Icon name="lucide/arrow-up-down" />} onPress={() => {}} />
        </If>
      }
    />
  );
}
