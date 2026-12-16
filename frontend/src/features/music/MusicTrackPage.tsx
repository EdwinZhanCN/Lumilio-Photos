// web/'s music track page (first slice): the track, Play, its details (album,
// duration, format, designation, file), the artwork with Regenerate artwork,
// and Correct metadata: corrections saved as overrides at the track's
// revision, never written to the file; Reset (after confirming) returns to the
// file's metadata; Like and the rating (zero to five stars, shared with the
// Asset); Add to playlist (AddToPlaylistDialog); lyrics (LyricsEditor).
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading, Icon, IconButton, Spinner } from "lumilio-ui";
import { tn } from "../../lib/i18n";
import { SegmentedControl } from "lumilio-ui/controls";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { assetUrls } from "../../lib/assets";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import { correctTrack, getTrack, resetTrack, type TrackCorrection } from "./api";
import { formatMusicDuration, trackArtist, trackTitle, type MusicTrack } from "./model";
import { playTracks } from "./player";
import { AddToPlaylistDialog } from "./AddToPlaylistDialog";
import { LyricsEditor } from "./LyricsEditor";

const fromTrack = (track: MusicTrack): TrackCorrection => ({
  title: track.title ?? "",
  artist: track.artist_name ?? "",
  album: track.album_title ?? "",
  albumArtist: track.album_artist_name ?? "",
  genre: track.genre ?? "",
  releaseDate: track.release_date ?? "",
  designation: track.designation ?? "music",
});

export function MusicTrackPage(props: { trackId: string; navigate: (path: string) => void }) {
  const track = signal<MusicTrack | null>(null);
  const draft = signal<TrackCorrection | null>(null);
  const failure = signal("");
  const formError = signal("");
  const busy = signal(false);
  const confirmingReset = signal(false);
  const reactionError = signal("");
  const addingToPlaylist = signal(false);
  // Like and rating are the Asset's (web/'s MusicLikeButton and MusicRating).
  async function react(path: "/api/v1/assets/{id}/like" | "/api/v1/assets/{id}/rating", body: { liked: boolean } | { rating: number }) {
    reactionError.set("");
    const { response } = await api.PUT(path, { params: { path: { id: props.trackId } }, body } as never).catch(() => ({ response: { ok: false } as Response }));
    if (!response.ok) return reactionError.set(t("music.likeError"));
    // Only the track: an unsaved correction in the form is kept.
    void getTrack(props.trackId).then((value) => track.set(value), () => null);
  }
  const load = () =>
    void getTrack(props.trackId).then(
      (value) => {
        // The draft first: the form renders once the track is set and reads it.
        draft.set(fromTrack(value));
        track.set(value);
      },
      (error) => failure.set(localizeAPIProblem(error, t("music.loadError"))),
    );
  load();
  useBreadcrumbs(() => [{ label: t("music.title"), to: "/music" }, { label: t("music.views.tracks"), to: "/music" }, { label: track() ? trackTitle(track()!) : t("music.views.tracks") }]);
  const set = (key: keyof TrackCorrection) => (value: string) => draft.set({ ...draft()!, [key]: value });
  const dirty = () => track() !== null && JSON.stringify(draft()) !== JSON.stringify(fromTrack(track()!));
  async function run(work: () => Promise<void>) {
    busy.set(true);
    formError.set("");
    try {
      await work();
      toast(t("settings.section.saved"), { tone: "success" });
      load();
    } catch (error) {
      formError.set(localizeAPIProblem(error, t("music.loadError")));
    } finally {
      busy.set(false);
    }
  }
  const regenerate = async () => {
    const { response } = await api.POST("/api/v1/assets/{id}/reprocess", { params: { path: { id: props.trackId } }, body: { tasks: ["derivatives"] } } as never);
    toast(response.ok ? t("music.track.artworkQueued") : t("monitor.processing.retryFailed"), { tone: response.ok ? "success" : "danger" });
  };
  const fact = (label: string, value: unknown) => (
    <View web={{ element: "li" }} class="flex-row gap-4 border-t border-border py-2">
      <Text class="w-40 text-sm text-fg-muted">{label}</Text>
      <View class="min-w-0 flex-1">{value as never}</View>
    </View>
  );
  const plain = (value?: string | null) => <Text class="text-sm text-fg">{value || "—"}</Text>;
  return (
    <View class="flex-1 gap-6">
      {failure() ? (
        <Alert tone="danger">{failure()}</Alert>
      ) : !track() || !draft() ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View class="gap-6">
          <View class="flex-row flex-wrap items-end gap-3">
            <View class="min-w-0 flex-1 gap-0.5">
              <Text class="text-xs text-fg-subtle">{t("music.track.label")}</Text>
              <Heading level={1}>{trackTitle(track()!)}</Heading>
              <Text class="text-sm text-fg-muted">{trackArtist(track()!)}</Text>
            </View>
            <IconButton
              label={track()!.liked ? t("music.actions.unlike") : t("music.actions.like")}
              icon={<Icon name="lucide/heart" />}
              pressed={Boolean(track()!.liked)}
              onPress={() => void react("/api/v1/assets/{id}/like", { liked: !track()!.liked })}
            />
            <Button variant="ghost" leadingIcon="lucide/list-plus" label={t("music.playlists.addLabel")} onPress={() => addingToPlaylist.set(true)} />
            <Button variant="primary" leadingIcon="lucide/play" label={t("music.actions.play")} onPress={() => playTracks([track()!])} />
          </View>
          {reactionError() ? <Alert tone="danger">{reactionError()}</Alert> : null}
          <View class="gap-1">
            <Heading level={2}>{t("music.rating.title")}</Heading>
            <Text class="text-xs text-fg-muted">{t("music.rating.hint")}</Text>
            <View role="group" accessibilityLabel={t("music.rating.title")} class="flex-row items-center gap-1">
              {[1, 2, 3, 4, 5].map((value) => (
                <IconButton
                  label={tn("music.rating.stars", value)}
                  icon={<Icon name="lucide/star" />}
                  pressed={(track()!.rating ?? 0) >= value}
                  onPress={() => void react("/api/v1/assets/{id}/rating", { rating: value })}
                />
              ))}
              <Button size="sm" variant="ghost" label={t("music.rating.clear")} disabled={!(track()!.rating ?? 0)} onPress={() => void react("/api/v1/assets/{id}/rating", { rating: 0 })} />
            </View>
          </View>
          <View class="gap-2">
            <Heading level={2}>{t("music.track.facts")}</Heading>
            <Text class="text-xs text-fg-muted">{t("music.track.factsHint")}</Text>
            <View web={{ element: "ul" }} accessibilityLabel={t("music.track.facts")}>
              {fact(
                t("music.album.label"),
                track()!.album_id ? (
                  <View role="link" accessibilityLabel={track()!.album_title || t("music.album.untitled")} onPress={() => props.navigate(`/music/albums/${track()!.album_id}`)}>
                    <Text class="text-sm text-accent-text">{track()!.album_title || t("music.album.untitled")}</Text>
                  </View>
                ) : (
                  plain(track()!.album_title)
                ),
              )}
              {fact(t("music.track.duration"), plain(formatMusicDuration(track()!.duration)))}
              {fact(t("music.track.format"), plain(track()!.mime_type))}
              {fact(t("music.track.designation"), plain(track()!.designation))}
              {fact(t("music.track.file"), <Text class="font-mono text-sm text-fg">{track()!.original_filename || "—"}</Text>)}
            </View>
          </View>
          <View class="gap-2">
            <Heading level={2}>{t("music.track.artwork")}</Heading>
            <Text class="text-xs text-fg-muted">{t("music.track.artworkHint")}</Text>
            <View class="size-40 overflow-hidden rounded-md bg-bg-sunken">
              <Image src={assetUrls.thumbnail(props.trackId, "medium")} accessibilityElementsHidden class="size-40" style={{ objectFit: "cover" }} />
            </View>
            <View class="flex-row">
              <Button size="sm" label={t("music.track.regenerateArtwork")} onPress={() => void regenerate()} />
            </View>
          </View>
          <View role="group" accessibilityLabel={t("music.track.editTitle")} class="w-96 gap-3">
            <Heading level={2}>{t("music.track.editTitle")}</Heading>
            <Text class="text-xs text-fg-muted">{t("music.track.editHint")}</Text>
            {formError() ? <Alert tone="danger">{formError()}</Alert> : null}
            <Field label={t("music.fields.title")} value={draft()!.title} onChange={set("title")} />
            <Field label={t("music.fields.artist")} value={draft()!.artist} onChange={set("artist")} />
            <Field label={t("music.fields.albumArtist")} value={draft()!.albumArtist} onChange={set("albumArtist")} />
            <Field label={t("music.fields.album")} value={draft()!.album} onChange={set("album")} />
            <Field label={t("music.fields.genre")} value={draft()!.genre} onChange={set("genre")} />
            <Field label={t("music.fields.releaseDate")} placeholder="YYYY-MM-DD" value={draft()!.releaseDate} onChange={set("releaseDate")} />
            <SegmentedControl
              label={t("music.fields.designation")}
              value={draft()!.designation}
              onChange={(value) => set("designation")(value === "other" ? "other" : "music")}
              options={[
                { value: "music", title: t("music.designation.music") },
                { value: "other", title: t("music.designation.other") },
              ]}
            />
            <View class="flex-row gap-2">
              <Button variant="ghost" label={t("music.actions.reset")} disabled={busy() || !(track()!.overrides ?? []).length} onPress={() => confirmingReset.set(true)} />
              <Button variant="primary" label={t("music.actions.save")} disabled={busy() || !dirty()} onPress={() => void run(() => correctTrack(track()!, draft()!))} />
            </View>
          </View>
          <LyricsEditor trackId={props.trackId} />
        </View>
      )}
      <AddToPlaylistDialog open={addingToPlaylist()} trackId={props.trackId} onClose={() => addingToPlaylist.set(false)} />
      <ConfirmDialog
        open={confirmingReset()}
        title={t("music.track.confirmResetTitle")}
        description={t("music.track.confirmReset")}
        confirmLabel={t("music.actions.reset")}
        cancelLabel={t("common.cancel")}
        destructive
        onConfirm={() => void run(() => resetTrack(track()!))}
        onClose={() => confirmingReset.set(false)}
      />
    </View>
  );
}
