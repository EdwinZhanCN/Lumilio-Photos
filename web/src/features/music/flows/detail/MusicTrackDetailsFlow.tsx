import { useEffect, useState, type FormEvent } from "react";
import { Play, RotateCcw } from "lucide-react";
import { useParams } from "react-router-dom";
import { Alert, Button, ConfirmDialog, Field, Input, SegmentedControl } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { useMusicMutations, useMusicTrack } from "../../api/useMusic";
import Link from "../../components/MusicLink";
import MusicArtwork from "../../components/MusicArtwork";
import MusicDetailStatus from "../../components/MusicDetailStatus";
import MusicLikeButton from "../../components/MusicLikeButton";
import MusicLyrics from "../../components/MusicLyrics";
import MusicPlaylistAction from "../../components/MusicPlaylistAction";
import MusicRating from "../../components/MusicRating";
import { formatMusicDuration, trackAlbum, trackArtist, trackTitle } from "../../model/music";
import { useMusicFeedback } from "../../state/useMusicFeedback";
import { useMusicPlayer } from "../../state/MusicPlayerProvider";

/** A Track: facts as a definition list, corrections as a form, lyrics as plain text. */
export default function MusicTrackDetailsFlow() {
  const { t } = useI18n();
  const { run, reset: resetFeedback, status, message, pending, feedback } = useMusicFeedback();
  const { trackId } = useParams<{ trackId: string }>();
  const trackQuery = useMusicTrack(trackId);
  const regenerate = $api.useMutation("post", "/api/v1/assets/{id}/reprocess");
  const { playTrack } = useMusicPlayer();
  const { updateTrack, resetTrack, invalidateMusic } = useMusicMutations();
  const [confirmingReset, setConfirmingReset] = useState(false);
  const [draft, setDraft] = useState({
    title: "",
    artist: "",
    album: "",
    albumArtist: "",
    genre: "",
    releaseDate: "",
    designation: "music",
  });

  const track = trackQuery.data;
  useBreadcrumbs([
    { label: t("sidebar.home", "Home"), to: "/" },
    { label: t("music.title"), to: "/music" },
    { label: t("music.views.tracks", "Tracks"), to: "/music?view=tracks" },
    { label: track?.title || t("music.views.tracks", "Tracks") },
  ]);
  useEffect(() => {
    if (!track) return;
    setDraft({
      title: track.title ?? "",
      artist: track.artist_name ?? "",
      album: track.album_title ?? "",
      albumArtist: track.album_artist_name ?? "",
      genre: track.genre ?? "",
      releaseDate: track.release_date ?? "",
      designation: track.designation ?? "music",
    });
  }, [track]);

  if (trackQuery.isPending || trackQuery.isError || !track)
    return (
      <MusicDetailStatus
        grammar="ledger"
        title={t("music.track.label", "Track")}
        status={trackQuery.isPending ? "loading" : "error"}
        onRetry={() => void trackQuery.refetch()}
      />
    );

  const save = (event: FormEvent) => {
    event.preventDefault();
    void run(async () => {
      await updateTrack.mutateAsync({
        params: { path: { id: track.track_id ?? "" } },
        body: {
          title: draft.title,
          artist_name: draft.artist,
          album_title: draft.album,
          album_artist_name: draft.albumArtist,
          genre: draft.genre,
          release_date: draft.releaseDate,
          designation: draft.designation,
          revision: track.revision,
        },
      });
      await invalidateMusic();
    });
  };

  const reset = () =>
    void run(async () => {
      await resetTrack.mutateAsync({ params: { path: { id: track.track_id ?? "" } } });
      await invalidateMusic();
      setConfirmingReset(false);
    });

  const set = (key: keyof typeof draft) => ({
    value: draft[key],
    onChange: (event: { target: { value: string } }) =>
      setDraft({ ...draft, [key]: event.target.value }),
  });

  return (
    <LedgerPage
      header={
        <PageHeader
          eyebrow={t("music.track.label", "Track")}
          title={trackTitle(track)}
          facts={trackArtist(track)}
          actions={
            <>
              <MusicLikeButton trackId={track.track_id} track={track} />
              <MusicPlaylistAction trackId={track.track_id} />
              <Button
                variant="ink"
                leadingIcon={<Play fill="currentColor" />}
                onClick={() => void playTrack(track)}
              >
                {t("music.actions.play", "Play")}
              </Button>
            </>
          }
        />
      }
    >
      <Section
        label={t("music.track.facts", "Details")}
        description={t("music.track.factsHint", "What the audio file says about itself.")}
      >
        <DefinitionList
          labelWidth={120}
          items={[
            {
              label: t("music.album.label", "Music Album"),
              value: track.album_id ? (
                <Link
                  className="text-accent-text hover:underline"
                  to={`/music/albums/${track.album_id}`}
                >
                  {trackAlbum(track)}
                </Link>
              ) : (
                trackAlbum(track)
              ),
            },
            {
              label: t("music.track.duration", "Duration"),
              value: formatMusicDuration(track.duration),
            },
            { label: t("music.track.format", "Format"), value: track.mime_type },
            { label: t("music.track.designation", "Designation"), value: track.designation },
            {
              label: t("music.track.file", "File"),
              value: track.original_filename ? (
                <span className="font-mono text-mono break-all">{track.original_filename}</span>
              ) : null,
            },
          ]}
        />
      </Section>

      <Section
        label={t("music.track.artwork", "Artwork")}
        description={t(
          "music.track.artworkHint",
          "Embedded artwork is read from the file when the Track is processed.",
        )}
      >
        <MusicArtwork assetId={track.track_id} alt={trackTitle(track)} size="album" />
        <div className="flex flex-wrap items-center gap-3">
          <Button
            size="sm"
            pending={regenerate.isPending}
            onClick={() =>
              void run(async () => {
                await regenerate.mutateAsync({
                  params: { path: { id: track.track_id ?? "" } },
                  body: { tasks: ["derivatives"] },
                });
              })
            }
          >
            {t("music.track.regenerateArtwork", "Regenerate artwork")}
          </Button>
          {regenerate.isSuccess ? (
            <p role="status" className="text-caption text-fg-muted">
              {t(
                "music.track.artworkQueued",
                "Artwork regeneration queued. Refresh after processing finishes.",
              )}
            </p>
          ) : null}
        </div>
      </Section>

      <Section
        label={t("music.track.editTitle", "Correct metadata")}
        description={t(
          "music.track.editHint",
          "Changes are stored as overrides and never write to the original file.",
        )}
      >
        <form onSubmit={save} className="flex flex-col gap-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="sm:col-span-2">
              <Field label={t("music.fields.title", "Title")}>
                <Input {...set("title")} />
              </Field>
            </div>
            <Field label={t("music.fields.artist", "Track artist")}>
              <Input {...set("artist")} />
            </Field>
            <Field label={t("music.fields.albumArtist", "Album artist")}>
              <Input {...set("albumArtist")} />
            </Field>
            <Field label={t("music.fields.album", "Album")}>
              <Input {...set("album")} />
            </Field>
            <Field label={t("music.fields.genre", "Genre")}>
              <Input {...set("genre")} />
            </Field>
            <Field label={t("music.fields.releaseDate", "Release date")}>
              <Input {...set("releaseDate")} placeholder="YYYY-MM-DD" />
            </Field>
            <Field label={t("music.fields.designation", "Show in")}>
              <SegmentedControl
                aria-label={t("music.fields.designation", "Show in")}
                value={draft.designation}
                onValueChange={(designation) => setDraft({ ...draft, designation })}
                options={[
                  { value: "music", label: t("music.designation.music", "Music") },
                  { value: "other", label: t("music.designation.other", "Other audio") },
                ]}
              />
            </Field>
          </div>
          {status === "error" ? <Alert tone="danger">{message}</Alert> : feedback}
          <div className="flex items-center justify-between gap-3">
            <Button
              variant="ghost"
              leadingIcon={<RotateCcw />}
              disabled={resetTrack.isPending || !track.overrides?.length}
              onClick={() => {
                resetFeedback();
                setConfirmingReset(true);
              }}
            >
              {t("music.actions.reset", "Reset")}
            </Button>
            <Button type="submit" variant="ink" pending={updateTrack.isPending}>
              {t("music.actions.save", "Save changes")}
            </Button>
          </div>
        </form>
      </Section>

      <Section
        label={t("music.rating.title", "Rating")}
        description={t("music.rating.hint", "Zero to five stars, shared with the Asset.")}
      >
        <MusicRating track={track} />
      </Section>

      <Section
        label={t("music.lyrics.title", "Lyrics")}
        description={t(
          "music.lyrics.sectionHint",
          "Plain text or timed lines, kept with the Track.",
        )}
      >
        <MusicLyrics key={track.track_id} trackId={track.track_id} editable showTitle={false} />
      </Section>

      <ConfirmDialog
        open={confirmingReset}
        onOpenChange={setConfirmingReset}
        title={t("music.track.confirmResetTitle", "Reset this Track?")}
        description={t(
          "music.track.confirmReset",
          "All corrections return to the original file metadata.",
        )}
        confirmLabel={t("music.actions.reset", "Reset")}
        tone="danger"
        pending={pending}
        error={status === "error" ? <Alert tone="danger">{message}</Alert> : undefined}
        onConfirm={reset}
      />
    </LedgerPage>
  );
}
