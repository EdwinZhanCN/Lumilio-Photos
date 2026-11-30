import { useEffect, useState, type FormEvent } from "react";
import { MoreHorizontal, Pencil, Play, Shuffle } from "lucide-react";
import { useParams } from "react-router-dom";
import { Alert, Button, Dialog, Field, IconButton, Input, Menu, MenuItem } from "@lumilio/ui";
import { CollectionState, EmptyState } from "@/components/collection";
import { SpecStrip } from "@/components/ledger";
import { PageHeader, TablePage } from "@/components/page";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useI18n } from "@/lib/i18n";
import { useMusicArtist, useMusicMutations, useMusicTracks } from "../../api/useMusic";
import MusicDetailStatus from "../../components/MusicDetailStatus";
import MusicFavoriteButton from "../../components/MusicFavoriteButton";
import MusicPagination from "../../components/MusicPagination";
import MusicSortMenu, { type MusicSortValue } from "../../components/MusicSortMenu";
import MusicTrackTable from "../../components/MusicTrackTable";
import { useMusicFeedback } from "../../state/useMusicFeedback";
import { useMusicPlayer } from "../../state/MusicPlayerProvider";

const PAGE_SIZE = 50;

/** An Artist: a typographic header with the credit's counts, then every Track credited to them. */
export default function MusicArtistDetailsFlow() {
  const { t } = useI18n();
  const { playSource, shuffle, toggleShuffle } = useMusicPlayer();
  const [editing, setEditing] = useState(false);
  const [sort, setSort] = useState<MusicSortValue>("");
  const { run, reset, status, message, pending } = useMusicFeedback();
  const { artistId } = useParams<{ artistId: string }>();
  const artistQuery = useMusicArtist(artistId);
  const artist = artistQuery.data;
  useBreadcrumbs([
    { label: t("sidebar.home", "Home"), to: "/" },
    { label: t("music.title"), to: "/music" },
    { label: t("music.views.artists", "Artists"), to: "/music?view=artists" },
    { label: artist?.display_name || t("music.views.artists", "Artists") },
  ]);
  const [offset, setOffset] = useState(0);
  useEffect(() => setOffset(0), [sort, artistId]);
  const tracksQuery = useMusicTracks({
    artistId,
    sort,
    limit: PAGE_SIZE,
    offset,
    enabled: Boolean(artistId),
  });
  const { updateArtist, invalidateMusic } = useMusicMutations();
  const [name, setName] = useState("");

  useEffect(() => {
    if (artist) setName(artist.display_name ?? "");
  }, [artist]);

  if (artistQuery.isPending || artistQuery.isError || !artist)
    return (
      <MusicDetailStatus
        title={t("music.artist.label", "Artist")}
        status={artistQuery.isPending ? "loading" : "error"}
        onRetry={() => void artistQuery.refetch()}
      />
    );

  const tracks = tracksQuery.data?.items ?? [];
  const source = {
    kind: "query",
    artist_id: artistId,
    query: "",
    sort: sort || undefined,
  } as const;

  const save = (event: FormEvent) => {
    event.preventDefault();
    void run(async () => {
      await updateArtist.mutateAsync({
        params: { path: { id: artist.artist_id ?? "" } },
        body: { display_name: name, revision: artist.revision },
      });
      await invalidateMusic();
      setEditing(false);
    });
  };

  return (
    <TablePage
      header={
        <div className="flex flex-col gap-4">
          <PageHeader
            eyebrow={t("music.artist.label", "Artist")}
            title={artist.display_name}
            actions={
              <>
                <MusicSortMenu sort={sort} onSortChange={setSort} />
                <IconButton
                  label={t("music.player.shuffle", "Shuffle")}
                  pressed={shuffle}
                  icon={<Shuffle />}
                  onClick={() => {
                    if (!shuffle) toggleShuffle();
                    void playSource(source);
                  }}
                />
                <MusicFavoriteButton
                  kind="artist"
                  id={artist.artist_id}
                  favorite={artist.favorite}
                  revision={artist.revision}
                />
                <Menu
                  align="end"
                  trigger={
                    <IconButton
                      label={t("music.actions.more", "More options")}
                      icon={<MoreHorizontal />}
                    />
                  }
                >
                  <MenuItem
                    icon={<Pencil />}
                    onSelect={() => {
                      reset();
                      setEditing(true);
                    }}
                  >
                    {t("music.actions.editArtist", "Edit artist")}
                  </MenuItem>
                </Menu>
                <Button
                  variant="ink"
                  leadingIcon={<Play fill="currentColor" />}
                  onClick={() => void playSource(source)}
                >
                  {t("music.player.play", "Play")}
                </Button>
              </>
            }
          />
          <SpecStrip
            items={[
              { label: t("music.columns.albums", "Albums"), value: artist.album_count ?? 0 },
              { label: t("music.columns.tracks", "Tracks"), value: artist.track_count ?? 0 },
            ]}
          />
        </div>
      }
    >
      <CollectionState
        status={
          tracksQuery.isPending
            ? "loading"
            : tracksQuery.isError
              ? "error"
              : tracks.length === 0
                ? "empty"
                : "ready"
        }
        empty={
          <EmptyState
            icon="music"
            title={t("music.artist.emptyTracks", "No Tracks found for this Artist.")}
          />
        }
        error={{
          message: t("music.loadError", "Music could not be loaded."),
          onRetry: () => void tracksQuery.refetch(),
        }}
      >
        <MusicTrackTable tracks={tracks} source={source} indexOffset={offset} />
      </CollectionState>
      {(tracksQuery.data?.total ?? 0) > PAGE_SIZE ? (
        <MusicPagination
          offset={offset}
          pageSize={PAGE_SIZE}
          total={tracksQuery.data?.total ?? 0}
          isFetching={tracksQuery.isFetching}
          onPrevious={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
          onNext={() => setOffset(offset + PAGE_SIZE)}
        />
      ) : null}
      <Dialog
        open={editing}
        onOpenChange={setEditing}
        title={t("music.actions.editArtist", "Edit artist")}
        size="sm"
        dismissible={!pending}
        error={status === "error" ? <Alert tone="danger">{message}</Alert> : undefined}
        primaryAction={{
          label: t("music.actions.save", "Save changes"),
          type: "submit",
          form: "edit-artist-form",
          pending,
          disabled: !name.trim(),
        }}
      >
        <form id="edit-artist-form" onSubmit={save}>
          <Field label={t("music.columns.artist", "Artist")} required>
            <Input value={name} onChange={(event) => setName(event.target.value)} />
          </Field>
        </form>
      </Dialog>
    </TablePage>
  );
}
