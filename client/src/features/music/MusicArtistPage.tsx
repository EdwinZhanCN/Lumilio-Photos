// web/'s MusicArtistDetailsFlow: a typographic header (the "Artist" eyebrow,
// the name; Sort, Shuffle, the favourite, More with Edit artist, and Play),
// the credit's album and track counts, then every Track credited to them,
// fifty at a time, each playing the artist from it. The trail is Music /
// Artists / name.
import { signal, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Icon, IconButton } from "lumilio-ui";
import { Dialog, Menu } from "lumilio-ui/overlays";
import { CollectionState, EmptyState, type CollectionStatus } from "../../components/collection";
import { SpecStrip } from "../../components/ledger";
import { PageHeader, TablePage } from "../../components/page";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { getArtist, listArtistTracks, PAGE_SIZE, renameArtist } from "./api";
import type { MusicArtist, MusicPlaybackSource, MusicTrack } from "./model";
import { FavoriteButton, musicFeedback, MusicDetailStatus, MusicPagination } from "./MusicParts";
import { playSource, shuffle } from "./player";
import { SortMenu, type MusicSortValue } from "./SortMenu";
import { TrackTable } from "./TrackTable";

export function MusicArtistPage(props: { artistId: string; navigate: (path: string) => void }) {
  const artist = signal<MusicArtist | null>(null);
  const artistFailed = signal(false);
  const tracks = signal<MusicTrack[] | null>(null);
  const total = signal(0);
  const tracksFailed = signal(false);
  const sort = signal<MusicSortValue>("");
  const offset = signal(0);
  const editing = signal(false);
  const name = signal("");
  const feedback = musicFeedback();
  // Writes only when the answer arrives (the first loads run in the body);
  // a retry or a new page clears the last one first.
  const loadArtist = () =>
    void getArtist(props.artistId).then(
      (value) => {
        artistFailed.set(false);
        artist.set(value);
      },
      () => artistFailed.set(true),
    );
  let request = 0;
  const loadTracks = (from = untracked(offset), order = untracked(sort)) => {
    const mine = ++request;
    void listArtistTracks(props.artistId, from, order).then(
      (page) => {
        if (mine !== request) return;
        tracksFailed.set(false);
        tracks.set(page.items);
        total.set(page.total);
      },
      () => mine === request && tracksFailed.set(true),
    );
  };
  const reloadTracks = () => {
    tracksFailed.set(false);
    tracks.set(null);
    loadTracks();
  };
  untracked(() => {
    loadArtist();
    loadTracks();
  });
  useBreadcrumbs(() => [{ label: t("music.title"), to: "/music" }, { label: t("music.views.artists"), to: "/music?view=artists" }, { label: artist()?.display_name || t("music.views.artists") }]);
  const source = (): MusicPlaybackSource => ({ kind: "query", artist_id: props.artistId, query: "", sort: sort() || undefined }) as MusicPlaybackSource;
  const changeSort = (value: MusicSortValue) => {
    sort.set(value);
    offset.set(0);
    reloadTracks();
  };
  const page = (next: number) => {
    offset.set(next);
    reloadTracks();
  };
  const save = () => {
    if (!name().trim() || !artist()) return;
    void feedback
      .run(() => renameArtist(artist()!, name()))
      .then((ok) => {
        if (!ok) return;
        editing.set(false);
        loadArtist();
      });
  };
  const status = (): CollectionStatus => (tracksFailed() ? "error" : tracks() === null ? "loading" : tracks()!.length === 0 ? "empty" : "ready");
  return (
    <If
      when={artist()}
      else={
        <MusicDetailStatus
          title={t("music.artist.label")}
          status={artistFailed() ? "error" : "loading"}
          onRetry={() => {
            artistFailed.set(false);
            loadArtist();
          }}
        />
      }
    >
      <TablePage
        header={
          <View class="gap-4">
            <PageHeader
              eyebrow={t("music.artist.label")}
              named
              title={artist()?.display_name ?? ""}
              actions={
                <>
                  <SortMenu sort={sort()} onSortChange={changeSort} />
                  <IconButton
                    label={t("music.player.shuffle")}
                    pressed={shuffle()}
                    icon={<Icon name="lucide/shuffle" />}
                    onPress={() => {
                      shuffle.set(true);
                      void playSource(source());
                    }}
                  />
                  <FavoriteButton kind="artist" id={artist()?.artist_id} favorite={artist()?.favorite} revision={artist()?.revision} onChanged={loadArtist} />
                  <Menu
                    items={[{ id: "edit", label: t("music.actions.editArtist"), icon: "lucide/pencil" }]}
                    onSelect={() => {
                      feedback.reset();
                      name.set(artist()?.display_name ?? "");
                      editing.set(true);
                    }}
                    trigger={<IconButton hasPopup label={t("music.actions.more")} icon={<Icon name="lucide/ellipsis" />} onPress={() => {}} />}
                  />
                  <Button variant="primary" leadingIcon="lucide/play" label={t("music.player.play")} onPress={() => void playSource(source())} />
                </>
              }
            />
            <SpecStrip
              items={[
                { label: t("music.columns.albums"), value: artist()?.album_count ?? 0 },
                { label: t("music.columns.tracks"), value: artist()?.track_count ?? 0 },
              ]}
            />
          </View>
        }
      >
        <CollectionState status={status()} empty={<EmptyState icon="music" title={t("music.artist.emptyTracks")} />} error={{ message: t("music.loadError"), onRetry: reloadTracks }}>
          <TrackTable tracks={tracks() ?? []} source={source()} indexOffset={offset()} navigate={props.navigate} onChanged={() => loadTracks()} />
        </CollectionState>
        <If when={total() > PAGE_SIZE}>
          <MusicPagination
            offset={offset()}
            pageSize={PAGE_SIZE}
            total={total()}
            busy={tracks() === null}
            onPrevious={() => page(Math.max(0, offset() - PAGE_SIZE))}
            onNext={() => page(offset() + PAGE_SIZE)}
          />
        </If>
        {/* Always mounted, opened by state: a removed open Dialog stayed on screen (Chromium). */}
        <Dialog
          open={editing()}
          size="sm"
          title={t("music.actions.editArtist")}
          dismissible={!feedback.pending()}
          onClose={() => editing.set(false)}
          error={feedback.status() === "error" ? feedback.message() : undefined}
          footer={
            <>
              <Button variant="ghost" label={t("common.cancel")} disabled={feedback.pending()} onPress={() => editing.set(false)} />
              <Button variant="primary" label={t("music.actions.save")} pending={feedback.pending()} disabled={!name().trim()} onPress={save} />
            </>
          }
        >
          <Field label={t("music.columns.artist")} required value={name()} autoFocus onChange={(value) => name.set(value)} onSubmit={save} />
        </Dialog>
      </TablePage>
    </If>
  );
}
