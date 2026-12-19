// web/'s MusicTrackTable on the shared Table: the Tracks tab, an artist's
// tracks, a playlist's entries (`browse`: 32 px artwork, the title with its
// artists beneath as links, the Music Album column) and a Music Album
// (`album`: numbered by track number, a "Disc N" row where the disc changes,
// no artwork). Then Like, the time and the row's menu. A press on the row plays
// it from the list's source; the playing row takes `accent-soft` and its title
// `accent-text`. The artwork opens the album, as web/'s hidden artwork link.
//
// web/ reorders a playlist by dragging; here each entry's menu moves it up or
// down (one reorder at the playlist's revision each), with the same result.
import { signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Icon, IconButton } from "lumilio-ui";
import { Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow, TableSectionRow } from "lumilio-ui/controls";
import { Menu, type MenuEntry } from "lumilio-ui/overlays";
import { AddToPlaylistDialog } from "./AddToPlaylistDialog";
import { formatMusicDuration, trackAlbum, trackArtist, trackId, trackTitle, type MusicPlaybackSource, type MusicTrack } from "./model";
import { Credits, isLiked, LikeButton, likePending, MusicArtwork, TextLinkMuted, toggleLike } from "./MusicParts";
import { current, enqueue, playSource, playTracks } from "./player";

export interface TrackTableProps {
  tracks: MusicTrack[];
  /** Where playing a row starts from (web/'s source); without one the listed tracks are the queue. */
  source?: MusicPlaybackSource;
  variant?: "browse" | "album";
  /** Album variant only: draw a "Disc N" row where the disc changes (default true). */
  groupByDisc?: boolean;
  /** Offset of the first row (pagination), for the album's numbers without a track number. */
  indexOffset?: number;
  navigate: (path: string) => void;
  /** A playlist's entry id for each row, which tells repeated tracks apart. */
  entryId?: (index: number) => string | undefined;
  /** A playlist: Remove entry in the row's menu. */
  onRemove?: (index: number) => void;
  /** A playlist: Move up and Move down in the row's menu. */
  onMove?: (from: number, to: number) => void;
  /** Liked changed on the Server (the list reads again). */
  onChanged?: () => void;
  busy?: boolean;
}

export function TrackTable(props: TrackTableProps) {
  const variant = () => props.variant ?? "browse";
  // web/'s Music Album column steps aside below `sm`.
  const wide = () => windowSize().width >= 640;
  const playlistFor = signal<string | null>(null);
  const discs = () => new Set(props.tracks.map((track) => track.disc_number ?? 1)).size;
  const groupByDisc = () => variant() === "album" && props.groupByDisc !== false && discs() > 1;

  const isCurrent = (track: MusicTrack, index: number) => {
    const playing = current();
    if (!playing || trackId(playing.track) !== trackId(track)) return false;
    const entry = props.entryId?.(index);
    return !entry || playing.entryId === entry;
  };
  // web/'s playTrack: from the list's source at this row (this entry, in a playlist).
  const play = (index: number) => {
    const track = props.tracks[index];
    if (!track || !trackId(track)) return;
    if (props.source) void playSource(props.source, track, props.entryId?.(index));
    else playTracks(props.tracks, index);
  };
  const albumPath = (track: MusicTrack) => (track.album_id ? `/music/albums/${track.album_id}` : `/music/tracks/${trackId(track)}`);
  const menu = (track: MusicTrack, index: number): MenuEntry[] => [
    { id: "play", label: t("music.player.play"), icon: "lucide/play" },
    { id: "queue", label: t("music.queue.add"), icon: "lucide/list-plus" },
    { id: "like", label: isLiked(track) ? t("music.actions.unlike") : t("music.actions.like"), icon: "lucide/heart", disabled: likePending(track) },
    { id: "playlist", label: t("music.playlists.addLabel"), icon: "lucide/list-plus" },
    { id: "details", label: t("music.track.details") },
    ...(props.onMove
      ? [
          { id: "up", label: t("music.agent.moveUp", { title: trackTitle(track) }), icon: "lucide/arrow-up" as const, disabled: props.busy || index === 0, separatorBefore: true },
          { id: "down", label: t("music.agent.moveDown", { title: trackTitle(track) }), icon: "lucide/arrow-down" as const, disabled: props.busy || index === props.tracks.length - 1 },
        ]
      : []),
    ...(props.onRemove ? [{ id: "remove", label: t("music.playlist.remove"), icon: "lucide/trash-2" as const, destructive: true, disabled: props.busy, separatorBefore: true }] : []),
  ];
  const choose = (track: MusicTrack, index: number, id: string) => {
    // web/'s menu Play plays this one track.
    if (id === "play") playTracks([track]);
    else if (id === "queue") enqueue(track);
    else if (id === "like") void toggleLike(track).then(() => props.onChanged?.(), () => undefined);
    else if (id === "playlist") playlistFor.set(trackId(track));
    else if (id === "details") props.navigate(`/music/tracks/${trackId(track)}`);
    else if (id === "up") props.onMove?.(index, index - 1);
    else if (id === "down") props.onMove?.(index, index + 1);
    else if (id === "remove") props.onRemove?.(index);
  };

  return (
    <>
      <If when={props.tracks.length > 0}>
        <Table label={t("music.views.tracks")}>
          <TableHead>
            <TableRow header>
              <If when={variant() === "album"}>
                <TableHeaderCell align="right" width={48}>{t("music.columns.number")}</TableHeaderCell>
              </If>
              <TableHeaderCell>{t("music.columns.track")}</TableHeaderCell>
              <If when={variant() === "browse" && wide()}>
                <TableHeaderCell width={224}>{t("music.album.label")}</TableHeaderCell>
              </If>
              {/* web/'s Liked and More heads are read by screen readers only. */}
              <TableHeaderCell width={40}>{""}</TableHeaderCell>
              <TableHeaderCell align="right" width={64}>{t("music.columns.time")}</TableHeaderCell>
              <TableHeaderCell width={40}>{""}</TableHeaderCell>
            </TableRow>
          </TableHead>
          <TableBody>
            <Each of={props.tracks} key={(track, index) => props.entryId?.(index) ?? `${trackId(track)}:${index}`}>
              {(track, index) => {
                const playing = () => isCurrent(track(), index());
                const disc = () => track().disc_number ?? 1;
                const discStarts = () => groupByDisc() && (index() === 0 || (props.tracks[index() - 1]?.disc_number ?? 1) !== disc());
                return (
                  <>
                    <If when={discStarts()}>
                      <TableSectionRow>{t("music.album.disc", { number: disc() })}</TableSectionRow>
                    </If>
                    <TableRow selected={playing()} label={t("music.player.playNamed", { title: trackTitle(track()) })} onPress={() => play(index())}>
                      <If when={variant() === "album"}>
                        <TableCell width={48} numeric muted>{String(track().track_number ?? (props.indexOffset ?? 0) + index() + 1)}</TableCell>
                      </If>
                      <TableCell>
                        <View class="min-w-0 max-w-full flex-row items-center gap-3">
                          <If when={variant() === "browse"}>
                            {/* web/'s artwork link: out of the tab order and hidden from
                                assistive technology (the album column names it). */}
                            <View
                              accessibilityElementsHidden
                              class="cursor-pointer"
                              style={{ pointerEvents: "auto" }}
                              onPress={() => props.navigate(albumPath(track()))}
                            >
                              <MusicArtwork assetId={trackId(track())} alt="" size="row" />
                            </View>
                          </If>
                          <View class="min-w-0 flex-1">
                            <Text class={`truncate text-sm font-medium ${playing() ? "text-accent-text" : "text-fg"}`}>{trackTitle(track())}</Text>
                            <Credits
                              names={(track().artists ?? []).filter((credit) => credit.display_name).map((credit) => ({ id: credit.artist_id, name: credit.display_name }))}
                              fallback={trackArtist(track())}
                              onOpen={(id) => props.navigate(`/music/artists/${id}`)}
                            />
                          </View>
                        </View>
                      </TableCell>
                      <If when={variant() === "browse" && wide()}>
                        <TableCell width={224} interactive>
                          <TextLinkMuted
                            size="sm"
                            label={trackAlbum(track())}
                            onPress={() => props.navigate(track().album_id ? `/music/albums/${track().album_id}` : "/music?view=albums")}
                          />
                        </TableCell>
                      </If>
                      <TableCell width={40} interactive>
                        <LikeButton track={track()} onChanged={props.onChanged} />
                      </TableCell>
                      <TableCell width={64} numeric muted>{formatMusicDuration(track().duration)}</TableCell>
                      <TableCell width={40} interactive>
                        <Menu
                          items={menu(track(), index())}
                          onSelect={(id) => choose(track(), index(), id)}
                          trigger={<IconButton size="sm" hasPopup label={t("music.actions.more")} icon={<Icon name="lucide/ellipsis" />} onPress={() => {}} />}
                        />
                      </TableCell>
                    </TableRow>
                  </>
                );
              }}
            </Each>
          </TableBody>
        </Table>
      </If>
      <If when={playlistFor()}>
        {(id) => <AddToPlaylistDialog open trackId={id()} onClose={() => playlistFor.set(null)} />}
      </If>
    </>
  );
}
