// web/'s MusicTrackDetailsFlow on the Ledger grammar: the track (Like, Add to
// playlist, Play), then Details (album, duration, format, designation, file),
// Artwork (200 px, Regenerate artwork), Correct metadata (overrides at the
// track's revision, never written to the file; Reset after confirming returns
// to the file's metadata), Rating (zero to five stars, shared with the Asset)
// and Lyrics. The result of the last change is a quiet line in its section.
import { signal, Text, untracked, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, TextLink } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { DefinitionList } from "../../components/ledger";
import { LedgerPage, PageHeader, Section } from "../../components/page";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { api } from "../../lib/session";
import { AddToPlaylistDialog } from "./AddToPlaylistDialog";
import { correctTrack, getTrack, resetTrack, type TrackCorrection } from "./api";
import { LyricsEditor } from "./LyricsEditor";
import { formatMusicDuration, trackAlbum, trackArtist, trackTitle, type MusicTrack } from "./model";
import { FeedbackLine, LikeButton, musicFeedback, MusicArtwork, MusicDetailStatus, MusicRating } from "./MusicParts";
import { playTracks } from "./player";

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
  const failed = signal(false);
  const confirmingReset = signal(false);
  const addingToPlaylist = signal(false);
  const feedback = musicFeedback();
  const regenerating = signal(false);
  const regenerated = signal(false);
  // Writes only when the answer arrives: the first load runs in the body.
  const load = () => {
    void getTrack(props.trackId).then(
      (value) => {
        failed.set(false);
        // The draft first: the form renders once the track is set and reads it.
        draft.set(fromTrack(value));
        track.set(value);
      },
      () => failed.set(true),
    );
  };
  untracked(load);
  useBreadcrumbs(() => [{ label: t("music.title"), to: "/music" }, { label: t("music.views.tracks"), to: "/music?view=tracks" }, { label: track()?.title || t("music.views.tracks") }]);
  const set = (key: keyof TrackCorrection) => (value: string) => draft.set({ ...draft()!, [key]: value });
  // web/'s form: two columns from `sm`, the title across both.
  const twoColumns = () => windowSize().width >= 640;
  const save = () =>
    void feedback.run(async () => {
      await correctTrack(track()!, draft()!);
      load();
    });
  const reset = async () => {
    const ok = await feedback.run(async () => {
      await resetTrack(track()!);
      load();
    });
    if (!ok) throw new Error("reset failed");
  };
  async function regenerate() {
    regenerating.set(true);
    regenerated.set(false);
    await feedback.run(async () => {
      const { response, error } = await api.POST("/api/v1/assets/{id}/reprocess", { params: { path: { id: props.trackId } }, body: { tasks: ["derivatives"] } } as never);
      if (!response.ok) throw error;
      regenerated.set(true);
    });
    regenerating.set(false);
  }
  const field = (key: keyof TrackCorrection, label: string, placeholder?: string) => (
    <View class={twoColumns() ? "min-w-0 flex-1" : ""}>
      <Field label={label} placeholder={placeholder} value={draft()![key]} onChange={set(key)} />
    </View>
  );
  return (
    <If
      when={track() && draft()}
      else={
        <MusicDetailStatus
          grammar="ledger"
          title={t("music.track.label")}
          status={failed() ? "error" : "loading"}
          onRetry={() => {
            failed.set(false);
            load();
          }}
        />
      }
    >
      <LedgerPage
        header={
          <PageHeader
            eyebrow={t("music.track.label")}
            named
            title={trackTitle(track()!)}
            facts={trackArtist(track()!)}
            actions={
              <>
                <LikeButton track={track()!} />
                <Button size="sm" variant="ghost" leadingIcon="lucide/list-music" label={t("music.playlists.addLabel")} onPress={() => addingToPlaylist.set(true)} />
                <Button variant="primary" leadingIcon="lucide/play" label={t("music.actions.play")} onPress={() => playTracks([track()!])} />
              </>
            }
          />
        }
      >
        <Section label={t("music.track.facts")} description={t("music.track.factsHint")}>
          <DefinitionList
            labelWidth={120}
            items={[
              {
                label: t("music.album.label"),
                value: track()!.album_id ? <TextLink label={trackAlbum(track()!)} class="self-start" onPress={() => props.navigate(`/music/albums/${track()!.album_id}`)} /> : trackAlbum(track()!),
              },
              { label: t("music.track.duration"), value: formatMusicDuration(track()!.duration) },
              { label: t("music.track.format"), value: track()!.mime_type || null },
              { label: t("music.track.designation"), value: track()!.designation || null },
              { label: t("music.track.file"), value: track()!.original_filename ? <Text class="font-mono text-xs text-fg">{track()!.original_filename!}</Text> : null },
            ]}
          />
        </Section>
        <Section label={t("music.track.artwork")} description={t("music.track.artworkHint")}>
          <MusicArtwork assetId={props.trackId} alt={trackTitle(track()!)} size="album" />
          <View class="flex-row flex-wrap items-center gap-3">
            <Button size="sm" label={t("music.track.regenerateArtwork")} pending={regenerating()} onPress={() => void regenerate()} />
            <If when={regenerated()}>
              <Text accessibilityLiveRegion="polite" class="text-xs text-fg-muted">
                {t("music.track.artworkQueued")}
              </Text>
            </If>
          </View>
        </Section>
        <Section label={t("music.track.editTitle")} description={t("music.track.editHint")}>
          <View class="gap-4">
            <View class="gap-4">
              {field("title", t("music.fields.title"))}
              <View class={twoColumns() ? "flex-row gap-4" : "gap-4"}>
                {field("artist", t("music.fields.artist"))}
                {field("albumArtist", t("music.fields.albumArtist"))}
              </View>
              <View class={twoColumns() ? "flex-row gap-4" : "gap-4"}>
                {field("album", t("music.fields.album"))}
                {field("genre", t("music.fields.genre"))}
              </View>
              <View class={twoColumns() ? "flex-row items-start gap-4" : "gap-4"}>
                {field("releaseDate", t("music.fields.releaseDate"), "YYYY-MM-DD")}
                <View class={`gap-1.5 ${twoColumns() ? "min-w-0 flex-1" : ""}`}>
                  <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">
                    {t("music.fields.designation")}
                  </Text>
                  <SegmentedControl
                    label={t("music.fields.designation")}
                    value={draft()!.designation}
                    onChange={(value) => set("designation")(value === "other" ? "other" : "music")}
                    options={[
                      { value: "music", title: t("music.designation.music") },
                      { value: "other", title: t("music.designation.other") },
                    ]}
                  />
                </View>
              </View>
            </View>
            <If when={feedback.status() === "error" && !confirmingReset()} else={<FeedbackLine feedback={feedback} />}>
              <Alert tone="danger">{feedback.message()}</Alert>
            </If>
            <View class="flex-row items-center justify-between gap-3">
              <Button
                variant="ghost"
                leadingIcon="lucide/rotate-ccw"
                label={t("music.actions.reset")}
                disabled={feedback.pending() || !(track()!.overrides ?? []).length}
                onPress={() => {
                  feedback.reset();
                  confirmingReset.set(true);
                }}
              />
              <Button variant="primary" label={t("music.actions.save")} pending={feedback.pending() && !regenerating()} onPress={save} />
            </View>
          </View>
        </Section>
        <Section label={t("music.rating.title")} description={t("music.rating.hint")}>
          <MusicRating track={track()!} />
        </Section>
        <Section label={t("music.lyrics.title")} description={t("music.lyrics.sectionHint")}>
          <LyricsEditor trackId={props.trackId} />
        </Section>
        <If when={addingToPlaylist()}>
          <AddToPlaylistDialog open trackId={props.trackId} onClose={() => addingToPlaylist.set(false)} />
        </If>
        <ConfirmDialog
          open={confirmingReset()}
          title={t("music.track.confirmResetTitle")}
          description={t("music.track.confirmReset")}
          confirmLabel={t("music.actions.reset")}
          cancelLabel={t("common.cancel")}
          destructive
          pending={feedback.pending()}
          error={feedback.status() === "error" ? feedback.message() : undefined}
          onConfirm={reset}
          onClose={() => confirmingReset.set(false)}
        />
      </LedgerPage>
    </If>
  );
}
