import {
  Fragment,
  useState,
  type CSSProperties,
  type MouseEvent,
  type ReactNode,
  type Ref,
} from "react";
import { CSS } from "@dnd-kit/utilities";
import {
  DndContext,
  closestCenter,
  PointerSensor,
  KeyboardSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  SortableContext,
  verticalListSortingStrategy,
  useSortable,
  sortableKeyboardCoordinates,
} from "@dnd-kit/sortable";
import { GripVertical, Heart, ListPlus, MoreHorizontal, Play, Trash2 } from "lucide-react";
import {
  IconButton,
  Menu,
  MenuItem,
  MenuSeparator,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  cx,
} from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import Link from "./MusicLink";
import MusicArtwork from "./MusicArtwork";
import MusicLikeButton, { useTrackLike } from "./MusicLikeButton";
import { MusicPlaylistDialog } from "./MusicPlaylistAction";
import {
  formatMusicDuration,
  trackAlbum,
  trackArtist,
  trackId,
  trackTitle,
  type MusicPlaybackSource,
  type MusicTrack,
} from "../model/music";
import { useMusicPlayer } from "../state/MusicPlayerProvider";

export type MusicTrackTableProps = {
  tracks: MusicTrack[];
  source: MusicPlaybackSource;
  /**
   * `library`: 32 px artwork, title with artist beneath, Music Album column.
   * `album`: numbered by track number and grouped by disc, no artwork.
   */
  variant?: "library" | "album";
  /** Album variant only: draw a "Disc N" row where the disc changes (default true). */
  groupByDisc?: boolean;
  /** Map a track to the playlist entry id (used to tell duplicate occurrences apart). */
  getEntryId?: (track: MusicTrack, index: number) => string | undefined;
  /** Offset applied to the on-screen index (e.g. pagination). */
  indexOffset?: number;
  /** Called with the list index when a row's Remove action is chosen. */
  onRemove?: (index: number) => void;
  /** Enable drag-to-reorder. `getKey` maps a row to a stable sortable id; `onReorder` is called on drop. */
  sortable?: {
    getKey: (track: MusicTrack, index: number) => string;
    onReorder: (activeId: string, overId: string) => void;
  };
};

type RowProps = {
  track: MusicTrack;
  index: number;
  source: MusicPlaybackSource;
  variant: "library" | "album";
  entryId?: string;
  indexOffset: number;
  onRemove?: () => void;
  handle?: ReactNode;
  rowRef?: Ref<HTMLTableRowElement>;
  rowStyle?: CSSProperties;
};

function ArtistLinks({ track }: { track: MusicTrack }) {
  if (!track.artists?.length) return <>{trackArtist(track)}</>;
  return (
    <>
      {track.artists.map((artist, position) => (
        <Fragment key={artist.artist_id ?? position}>
          {position > 0 ? ", " : null}
          <Link className="hover:text-fg hover:underline" to={`/music/artists/${artist.artist_id}`}>
            {artist.display_name}
          </Link>
        </Fragment>
      ))}
    </>
  );
}

function TrackMenu({
  track,
  onRemove,
  onAddToPlaylist,
}: {
  track: MusicTrack;
  onRemove?: () => void;
  onAddToPlaylist: () => void;
}) {
  const { t } = useI18n();
  const { playTrack, enqueue } = useMusicPlayer();
  const id = trackId(track);
  const { liked, toggle, disabled } = useTrackLike(id, track);
  return (
    <Menu
      align="end"
      trigger={
        <IconButton
          size="sm"
          label={t("music.actions.more", "More options")}
          icon={<MoreHorizontal />}
        />
      }
    >
      <MenuItem icon={<Play />} onSelect={() => id && void playTrack(track)}>
        {t("music.player.play", "Play")}
      </MenuItem>
      <MenuItem icon={<ListPlus />} onSelect={() => enqueue(track)}>
        {t("music.queue.add", "Add to queue")}
      </MenuItem>
      <MenuItem icon={<Heart />} disabled={disabled} onSelect={() => void toggle()}>
        {liked ? t("music.actions.unlike", "Unlike") : t("music.actions.like", "Like")}
      </MenuItem>
      <MenuItem icon={<ListPlus />} onSelect={onAddToPlaylist}>
        {t("music.playlists.addLabel", "Add to playlist")}
      </MenuItem>
      <MenuItem render={<Link to={`/music/tracks/${id}`} />}>
        {t("music.track.details", "Track details")}
      </MenuItem>
      {onRemove ? (
        <>
          <MenuSeparator />
          <MenuItem danger icon={<Trash2 />} onSelect={onRemove}>
            {t("music.playlist.remove", "Remove entry")}
          </MenuItem>
        </>
      ) : null}
    </Menu>
  );
}

function TrackRow({
  track,
  index,
  source,
  variant,
  entryId,
  indexOffset,
  onRemove,
  handle,
  rowRef,
  rowStyle,
}: RowProps) {
  const { current, playTrack } = useMusicPlayer();
  const id = trackId(track);
  const [playlistOpen, setPlaylistOpen] = useState(false);
  const [playlistMounted, setPlaylistMounted] = useState(false);
  const isCurrent = Boolean(
    current?.track && trackId(current.track) === id && (!entryId || current.entryId === entryId),
  );
  const play = () => {
    if (id) void playTrack(track, source, entryId);
  };
  const onRowClick = (event: MouseEvent<HTMLTableRowElement>) => {
    const target = event.target as HTMLElement;
    // Portalled menus and dialogs bubble through React but are not inside the row.
    if (!event.currentTarget.contains(target)) return;
    if (target.closest("a,button,input,[role=menuitem]")) return;
    play();
  };
  const titleBlock = (
    <div className="min-w-0">
      <span
        className={cx("block truncate font-medium", isCurrent && "text-accent-text")}
        data-current={isCurrent || undefined}
      >
        {trackTitle(track)}
      </span>
      <span className="block truncate text-caption text-fg-muted">
        <ArtistLinks track={track} />
      </span>
    </div>
  );
  return (
    <TableRow ref={rowRef} style={rowStyle} selected={isCurrent} onClick={onRowClick}>
      {handle !== undefined ? <TableCell className="w-8 px-1">{handle}</TableCell> : null}
      {variant === "album" ? (
        <>
          <TableCell numeric muted className="w-12">
            {track.track_number ?? indexOffset + index + 1}
          </TableCell>
          <TableCell className="max-w-0">{titleBlock}</TableCell>
        </>
      ) : (
        <>
          <TableCell className="max-w-0">
            <div className="flex items-center gap-3">
              <Link
                to={track.album_id ? `/music/albums/${track.album_id}` : `/music/tracks/${id}`}
                tabIndex={-1}
                aria-hidden
              >
                <MusicArtwork assetId={id} alt="" size="row" />
              </Link>
              {titleBlock}
            </div>
          </TableCell>
          <TableCell muted className="hidden max-w-0 w-56 sm:table-cell">
            <Link
              className="block truncate hover:text-fg hover:underline"
              to={track.album_id ? `/music/albums/${track.album_id}` : "/music?view=albums"}
            >
              {trackAlbum(track)}
            </Link>
          </TableCell>
        </>
      )}
      <TableCell className="w-10 px-1">
        <MusicLikeButton trackId={id} track={track} />
      </TableCell>
      <TableCell numeric muted className="w-16">
        {formatMusicDuration(track.duration)}
      </TableCell>
      <TableCell className="w-10 px-1">
        <TrackMenu
          track={track}
          onRemove={onRemove}
          onAddToPlaylist={() => {
            setPlaylistMounted(true);
            setPlaylistOpen(true);
          }}
        />
        {playlistMounted ? (
          <MusicPlaylistDialog open={playlistOpen} onOpenChange={setPlaylistOpen} trackId={id} />
        ) : null}
      </TableCell>
    </TableRow>
  );
}

function SortableTrackRow({ id, ...props }: RowProps & { id: string }) {
  const { t } = useI18n();
  const { attributes, listeners, setNodeRef, transform, transition } = useSortable({ id });
  return (
    <TrackRow
      {...props}
      rowRef={setNodeRef}
      rowStyle={{ transform: CSS.Transform.toString(transform), transition }}
      handle={
        <IconButton
          size="sm"
          tooltip={false}
          className="cursor-grab"
          label={t("music.playlist.dragReorder", "Drag to reorder")}
          icon={<GripVertical />}
          {...attributes}
          {...listeners}
        />
      }
    />
  );
}

/**
 * Tracks as a table. Used by the Tracks tab, Artists, Playlists, and Music
 * Albums. The playing row takes `accent-soft` and its title `accent-text`.
 */
export default function MusicTrackTable({
  tracks,
  source,
  variant = "library",
  groupByDisc: groupRequested = true,
  getEntryId,
  indexOffset = 0,
  onRemove,
  sortable,
}: MusicTrackTableProps) {
  const { t } = useI18n();
  const sensors = useSensors(
    useSensor(PointerSensor),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );
  if (tracks.length === 0) return null;

  const discs = new Set(tracks.map((track) => track.disc_number ?? 1));
  const groupByDisc = variant === "album" && groupRequested && discs.size > 1;
  const hasHandle = Boolean(sortable);

  const rowFor = (track: MusicTrack, index: number) => {
    const entryId = getEntryId?.(track, index);
    const props: RowProps = {
      track,
      index,
      source,
      variant,
      entryId,
      indexOffset,
      onRemove: onRemove ? () => onRemove(index) : undefined,
    };
    const key = entryId ?? track.track_id ?? index;
    const disc = track.disc_number ?? 1;
    const previousDisc = index > 0 ? (tracks[index - 1].disc_number ?? 1) : null;
    const heading =
      groupByDisc && disc !== previousDisc ? (
        <TableRow key={`disc-${disc}-${index}`} className="bg-bg-sunken">
          <TableCell colSpan={6} className="h-8 text-label font-medium text-fg-subtle">
            {t("music.album.disc", "Disc {{number}}", { number: disc })}
          </TableCell>
        </TableRow>
      ) : null;
    return (
      <Fragment key={key}>
        {heading}
        {sortable ? (
          <SortableTrackRow {...props} id={sortable.getKey(track, index)} />
        ) : (
          <TrackRow {...props} />
        )}
      </Fragment>
    );
  };

  const table = (
    <Table density="comfortable">
      <TableHead>
        <TableRow>
          {hasHandle ? (
            <TableHeaderCell width={32}>
              <span className="sr-only">{t("music.playlist.dragReorder", "Drag to reorder")}</span>
            </TableHeaderCell>
          ) : null}
          {variant === "album" ? (
            <>
              <TableHeaderCell align="right" width={48}>
                {t("music.columns.number", "No.")}
              </TableHeaderCell>
              <TableHeaderCell>{t("music.columns.track", "Track")}</TableHeaderCell>
            </>
          ) : (
            <>
              <TableHeaderCell>{t("music.columns.track", "Track")}</TableHeaderCell>
              <TableHeaderCell className="hidden sm:table-cell" width={224}>
                {t("music.album.label", "Music Album")}
              </TableHeaderCell>
            </>
          )}
          <TableHeaderCell width={40}>
            <span className="sr-only">{t("music.columns.liked", "Liked")}</span>
          </TableHeaderCell>
          <TableHeaderCell align="right" width={64}>
            {t("music.columns.time", "Time")}
          </TableHeaderCell>
          <TableHeaderCell width={40}>
            <span className="sr-only">{t("music.actions.more", "More options")}</span>
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>{tracks.map(rowFor)}</TableBody>
    </Table>
  );

  if (!sortable) return table;

  const keys = tracks.map((track, index) => sortable.getKey(track, index));
  const onDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (over && active.id !== over.id) sortable.onReorder(String(active.id), String(over.id));
  };
  return (
    <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
      <SortableContext items={keys} strategy={verticalListSortingStrategy}>
        {table}
      </SortableContext>
    </DndContext>
  );
}
