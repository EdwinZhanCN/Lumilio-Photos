import { useQueryClient } from "@tanstack/react-query";
import { Star } from "lucide-react";
import { Button, IconButton } from "@lumilio/ui";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { useMusicMutations, useMusicTrack } from "../api/useMusic";
import type { MusicTrack } from "../model/music";
import { useMusicFeedback } from "../state/useMusicFeedback";

export default function MusicRating({
  track,
  onMedia = false,
}: {
  track: MusicTrack;
  /** Drawn over the expanded player's artwork colour. */
  onMedia?: boolean;
}) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const query = useMusicTrack(track.track_id, track);
  const mutation = $api.useMutation("put", "/api/v1/assets/{id}/rating");
  const { invalidateMusic } = useMusicMutations();
  const { run, feedback, pending } = useMusicFeedback();
  const rating = query.data?.rating ?? 0;
  const save = (value: number) =>
    void run(async () => {
      if (!track.track_id) return;
      await mutation.mutateAsync({
        params: { path: { id: track.track_id } },
        body: { rating: value },
      });
      await Promise.all([
        invalidateMusic(),
        ...["/api/v1/assets/list", "/api/v1/assets/search", "/api/v1/assets/{id}"].map((path) =>
          queryClient.invalidateQueries({ queryKey: ["get", path] }),
        ),
      ]);
    });
  return (
    <div className="flex flex-col gap-1">
      <div
        role="group"
        aria-label={t("music.rating.title", "Rating")}
        className="flex flex-wrap items-center gap-1"
      >
        {[1, 2, 3, 4, 5].map((value) => (
          <IconButton
            key={value}
            size="sm"
            onMedia={onMedia}
            disabled={pending || !track.track_id}
            label={t("music.rating.stars", "Rate {{count}} stars", { count: value })}
            pressed={rating === value}
            icon={<Star fill={value <= rating ? "currentColor" : "none"} />}
            onClick={() => save(value)}
          />
        ))}
        <Button
          size="sm"
          variant="ghost"
          className={onMedia ? "text-on-media hover:bg-on-media-hover" : undefined}
          disabled={pending || rating === 0}
          onClick={() => save(0)}
        >
          {t("music.rating.clear", "Clear rating")}
        </Button>
      </div>
      {feedback}
    </div>
  );
}
