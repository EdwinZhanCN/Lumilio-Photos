import { Heart } from "lucide-react";
import { IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { useMusicMutations } from "../api/useMusic";
import { useMusicFeedback } from "../state/useMusicFeedback";

/** Favourite toggle of a Music Album or an Artist. */
export default function MusicFavoriteButton({
  kind,
  id,
  favorite,
  revision,
}: {
  kind: "album" | "artist";
  id?: string;
  favorite?: boolean;
  revision?: number;
}) {
  const { t } = useI18n();
  const { updateAlbum, updateArtist, invalidateMusic } = useMusicMutations();
  const { run, feedback, pending } = useMusicFeedback();
  return (
    <>
      <IconButton
        label={
          favorite
            ? t("music.actions.unfavorite", "Remove from favorites")
            : t("music.actions.favorite", "Add to favorites")
        }
        pressed={Boolean(favorite)}
        pending={pending}
        disabled={!id}
        icon={<Heart fill={favorite ? "currentColor" : "none"} />}
        onClick={() =>
          void run(async () => {
            const params = {
              params: { path: { id: id ?? "" } },
              body: { favorite: !favorite, revision },
            };
            if (kind === "album") await updateAlbum.mutateAsync(params);
            else await updateArtist.mutateAsync(params);
            await invalidateMusic();
          })
        }
      />
      {feedback}
    </>
  );
}
