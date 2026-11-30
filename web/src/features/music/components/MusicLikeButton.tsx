import { Heart } from "lucide-react";
import { IconButton } from "@lumilio/ui";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { useMusicMutations, useMusicTrack } from "../api/useMusic";
import type { MusicTrack } from "../model/music";

/** Like state of one track and the action that flips it. */
export function useTrackLike(trackId?: string, initialTrack?: MusicTrack) {
  const track = useMusicTrack(trackId, initialTrack);
  const { invalidateMusic } = useMusicMutations();
  const mutation = $api.useMutation("put", "/api/v1/assets/{id}/like");
  const liked = track.data?.liked ?? false;
  const toggle = async () => {
    if (!trackId || !track.data || mutation.isPending) return;
    try {
      await mutation.mutateAsync({ params: { path: { id: trackId } }, body: { liked: !liked } });
      await invalidateMusic();
    } catch {
      // The mutation error stays visible and the last confirmed state is retained.
    }
  };
  return {
    liked,
    toggle,
    disabled: !track.data || mutation.isPending,
    failed: mutation.isError,
  };
}

export default function MusicLikeButton({
  trackId,
  track: initialTrack,
  onMedia = false,
}: {
  trackId?: string;
  track?: MusicTrack;
  onMedia?: boolean;
}) {
  const { t } = useI18n();
  const { liked, toggle, disabled, failed } = useTrackLike(trackId, initialTrack);
  return (
    <span className="inline-flex shrink-0 items-center gap-1">
      <IconButton
        size="sm"
        label={liked ? t("music.actions.unlike", "Unlike") : t("music.actions.like", "Like")}
        pressed={liked}
        disabled={disabled}
        onMedia={onMedia}
        icon={<Heart fill={liked ? "currentColor" : "none"} />}
        onClick={() => void toggle()}
      />
      {failed ? (
        <span role="alert" className="text-caption text-danger">
          {t("music.likeError", "Could not save. Try again.")}
        </span>
      ) : null}
    </span>
  );
}
