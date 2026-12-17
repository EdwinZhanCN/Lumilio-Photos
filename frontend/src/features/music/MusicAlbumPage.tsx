// web/'s MusicAlbumDetailsFlow: the artwork at 200 px beside a typographic
// header (the "Music Album" eyebrow, the title and its track count, the
// artists as links, the year), then the tracks numbered and grouped by disc,
// fifty at a time. Sort, Shuffle, the favourite, More (Edit album) and Play
// album head it. The trail is Music / Albums / title.
import { computed, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Icon, IconButton } from "lumilio-ui";
import { Dialog, Menu } from "lumilio-ui/overlays";
import { CollectionState, EmptyState } from "../../components/collection";
import { PageHeader, TablePage } from "../../components/page";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { getAlbum, updateAlbum } from "./api";
import { sortMusicTracks, type MusicAlbum } from "./model";
import { Credits, FavoriteButton, musicFeedback, MusicArtwork, MusicDetailStatus, MusicPagination } from "./MusicParts";
import { playSource, shuffle } from "./player";
import { SortMenu, type MusicSortValue } from "./SortMenu";
import { TrackTable } from "./TrackTable";

const PAGE_SIZE = 50;

export function MusicAlbumPage(props: { albumId: string; navigate: (path: string) => void }) {
  const album = signal<MusicAlbum | null>(null);
  const failed = signal(false);
  const sort = signal<MusicSortValue>("");
  const offset = signal(0);
  const editing = signal(false);
  const title = signal("");
  const feedback = musicFeedback();
  // Writes only when the answer arrives: the first load runs in the body.
  const load = () =>
    void getAlbum(props.albumId).then(
      (value) => {
        failed.set(false);
        album.set(value);
      },
      () => failed.set(true),
    );
  untracked(load);
  const albumTitle = () => album()?.title || t("music.album.untitled");
  useBreadcrumbs(() => [
    { label: t("music.title"), to: "/music" },
    { label: t("music.views.albums"), to: "/music?view=albums" },
    { label: album()?.title || t("music.views.albums") },
  ]);
  const sorted = computed(() => sortMusicTracks(album()?.tracks ?? [], sort()));
  const pageTracks = () => sorted().slice(offset(), offset() + PAGE_SIZE);
  const year = () => {
    const value = album();
    return value && value.release_precision !== "unknown" ? value.release_date?.slice(0, 4) : undefined;
  };
  const source = () => ({ kind: "album" as const, id: props.albumId });
  const changeSort = (value: MusicSortValue) => {
    sort.set(value);
    offset.set(0);
  };
  const save = () => {
    if (!title().trim()) return;
    void feedback.run(() => updateAlbum(props.albumId, { title: title(), revision: album()?.revision })).then((ok) => {
      if (!ok) return;
      editing.set(false);
      load();
    });
  };
  return (
    <If
      when={album()}
      else={<MusicDetailStatus title={t("music.album.label")} status={failed() ? "error" : "loading"} onRetry={() => { failed.set(false); load(); }} />}
    >
      <TablePage
        header={
          <PageHeader
            leading={<MusicArtwork assetId={album()?.cover_asset_id} alt={albumTitle()} size="album" />}
            eyebrow={t("music.album.label")}
            title={albumTitle()}
            count={sorted().length}
            facts={
              <View class="gap-0.5">
                <Credits
                  names={(album()?.artists ?? []).map((credit) => ({ id: credit.artist_id, name: credit.display_name }))}
                  fallback={t("music.unknownArtist")}
                  onOpen={(id) => props.navigate(`/music/artists/${id}`)}
                  size="sm"
                />
                <Text class="text-xs text-fg-subtle">{year() ?? t("music.album.noDate")}</Text>
              </View>
            }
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
                <FavoriteButton kind="album" id={album()?.album_id} favorite={album()?.favorite} revision={album()?.revision} onChanged={load} />
                <Menu
                  items={[{ id: "edit", label: t("music.actions.editAlbum"), icon: "lucide/pencil" }]}
                  onSelect={() => {
                    feedback.reset();
                    title.set(album()?.title ?? "");
                    editing.set(true);
                  }}
                  trigger={<IconButton hasPopup label={t("music.actions.more")} icon={<Icon name="lucide/ellipsis" />} onPress={() => {}} />}
                />
                <Button variant="primary" leadingIcon="lucide/play" label={t("music.actions.playAlbum")} disabled={sorted().length === 0} onPress={() => void playSource(source())} />
              </>
            }
          />
        }
      >
        <CollectionState
          status={sorted().length === 0 ? "empty" : "ready"}
          empty={<EmptyState icon="music" title={t("music.album.emptyTracks")} />}
          error={{}}
        >
          <TrackTable
            tracks={pageTracks()}
            variant="album"
            groupByDisc={sort() === "" || sort() === "track"}
            indexOffset={offset()}
            source={source()}
            navigate={props.navigate}
            onChanged={load}
          />
          <If when={sorted().length > PAGE_SIZE}>
            <MusicPagination
              offset={offset()}
              pageSize={PAGE_SIZE}
              total={sorted().length}
              onPrevious={() => offset.set(Math.max(0, offset() - PAGE_SIZE))}
              onNext={() => offset.set(offset() + PAGE_SIZE)}
            />
          </If>
        </CollectionState>
        {/* Always mounted, opened by state: a removed open Dialog stayed on screen (Chromium). */}
        <Dialog
          open={editing()}
          size="sm"
          title={t("music.actions.editAlbum")}
          dismissible={!feedback.pending()}
          onClose={() => editing.set(false)}
          error={feedback.status() === "error" ? feedback.message() : undefined}
          footer={
            <>
              <Button variant="ghost" label={t("common.cancel")} disabled={feedback.pending()} onPress={() => editing.set(false)} />
              <Button variant="primary" label={t("music.actions.save")} pending={feedback.pending()} disabled={!title().trim()} onPress={save} />
            </>
          }
        >
          <Field label={t("music.fields.album")} required value={title()} autoFocus onChange={(value) => title.set(value)} onSubmit={save} />
        </Dialog>
      </TablePage>
    </If>
  );
}
