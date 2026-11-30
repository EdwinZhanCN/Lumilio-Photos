import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Spinner, Textarea, cx } from "@lumilio/ui";
import { parseTimedLyrics, activeLyricIndex } from "../model/lyrics";
import { useQueryClient } from "@tanstack/react-query";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { useMusicFeedback } from "../state/useMusicFeedback";

export default function MusicLyrics({
  trackId,
  editable = false,
  currentTime = 0,
  onSeek,
  showTitle = true,
}: {
  trackId?: string;
  editable?: boolean;
  currentTime?: number;
  onSeek?: (time: number) => void;
  /** Hide the heading where a section label already names the lyrics. */
  showTitle?: boolean;
}) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const lyrics = $api.useQuery(
    "get",
    "/api/v1/music/tracks/{id}/lyrics",
    { params: { path: { id: trackId ?? "" } } },
    { enabled: Boolean(trackId) },
  );
  const save = $api.useMutation("put", "/api/v1/music/tracks/{id}/lyrics");
  const [draft, setDraft] = useState<{ id?: string; content: string; revision: number }>();
  const content = draft && draft.id === trackId ? draft.content : (lyrics.data?.content ?? "");
  const timed = useMemo(() => parseTimedLyrics(lyrics.data?.content ?? ""), [lyrics.data?.content]);
  const active = activeLyricIndex(timed, currentTime);
  const activeLine = useRef<HTMLButtonElement>(null);
  const { run, feedback, pending } = useMusicFeedback();
  useEffect(() => {
    activeLine.current?.scrollIntoView({ block: "nearest", behavior: "smooth" });
  }, [active]);
  return (
    <section className="flex flex-col gap-3">
      {showTitle ? <h2 className="text-title">{t("music.lyrics.title", "Lyrics")}</h2> : null}
      {lyrics.isPending ? (
        <Spinner />
      ) : lyrics.isError ? (
        <div className="flex items-center gap-3">
          <p role="alert" className="text-body text-danger">
            {t("music.lyrics.loadError", "Lyrics could not be loaded.")}
          </p>
          <Button size="sm" onClick={() => void lyrics.refetch()}>
            {t("common.retry", "Retry")}
          </Button>
        </div>
      ) : editable ? (
        <form
          className="flex flex-col gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            void run(async () => {
              await save.mutateAsync({
                params: { path: { id: trackId ?? "" } },
                body: {
                  content,
                  revision:
                    draft && draft.id === trackId ? draft.revision : (lyrics.data?.revision ?? 0),
                },
              });
              setDraft(undefined);
              await queryClient.invalidateQueries({
                queryKey: ["get", "/api/v1/music/tracks/{id}/lyrics"],
              });
            });
          }}
        >
          <p className="text-caption text-fg-muted">
            {t(
              "music.lyrics.hint",
              "Paste plain text or LRC lyrics. Timed lyrics follow playback.",
            )}
          </p>
          <Textarea
            rows={8}
            aria-label={t("music.lyrics.title", "Lyrics")}
            value={content}
            onChange={(event) =>
              setDraft((previous) => ({
                id: trackId,
                content: event.target.value,
                revision:
                  previous && previous.id === trackId
                    ? previous.revision
                    : (lyrics.data?.revision ?? 0),
              }))
            }
            maxLength={65536}
            disabled={pending}
          />
          <div>
            <Button type="submit" size="sm" pending={pending}>
              {t("music.actions.save", "Save changes")}
            </Button>
          </div>
        </form>
      ) : timed.length > 0 ? (
        <div className="flex flex-col gap-2">
          {timed.map((line, index) => (
            <button
              type="button"
              key={`${line.time}-${index}`}
              ref={index === active ? activeLine : undefined}
              aria-current={index === active ? "true" : undefined}
              disabled={!onSeek}
              onClick={() => onSeek?.(line.time)}
              className={cx(
                "block w-full cursor-pointer rounded-sm text-left text-title",
                index === active ? "text-accent-text" : "font-normal text-fg-subtle",
              )}
            >
              {line.text || "♪"}
            </button>
          ))}
        </div>
      ) : (
        <p className="whitespace-pre-wrap text-body">
          {lyrics.data?.content ||
            t("music.lyrics.empty", "No local lyrics. Add them in track details.")}
        </p>
      )}
      {feedback}
    </section>
  );
}
