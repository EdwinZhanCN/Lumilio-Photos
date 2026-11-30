import { useState } from "react";
import { ArrowDown, ArrowUp, Play } from "lucide-react";
import { Button, Checkbox, IconButton, Input } from "@lumilio/ui";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { useMusicPlayer } from "../state/MusicPlayerProvider";
import { trackId, trackTitle, trackArtist } from "../model/music";

type Props = {
  refId: string;
  threadId: string;
  title?: string;
  disabled?: boolean;
  onSend?: (prompt: string, assetIds: string[]) => void;
};

/** Ref hydration stays outside model context. Editing affects only the next attached selection. */
export function MusicAgentResult({ refId, threadId, title, disabled, onSend }: Props) {
  const { t } = useI18n();
  const player = useMusicPlayer();
  const result = $api.useQuery("get", "/api/v1/agent/refs/{id}/music", {
    params: { path: { id: refId }, query: { thread_id: threadId } },
  });
  const [order, setOrder] = useState<string[]>();
  const [excluded, setExcluded] = useState<Set<string>>(() => new Set());
  const [playlistTitle, setPlaylistTitle] = useState("");
  const [prompt, setPrompt] = useState("");
  const tracks = result.data?.tracks ?? [];
  const byId = new Map(tracks.map((track) => [trackId(track), track]));
  const ordered = (order ?? tracks.map(trackId)).flatMap((id) => {
    const track = byId.get(id);
    return track ? [track] : [];
  });
  const selected = ordered.filter((track) => !excluded.has(trackId(track)));
  const ids = selected.map(trackId);
  const move = (index: number, delta: number) => {
    const next = ordered.map(trackId);
    const target = index + delta;
    if (target < 0 || target >= next.length) return;
    [next[index], next[target]] = [next[target], next[index]];
    setOrder(next);
  };
  if (result.isPending)
    return (
      <p role="status" className="text-body text-fg-muted">
        {t("music.agent.loading", "Loading music selection…")}
      </p>
    );
  if (result.isError)
    return (
      <p role="alert" className="text-body text-fg-muted">
        {t("music.agent.unavailable", "This music selection is no longer available.")}
      </p>
    );
  return (
    <section
      className="my-3 flex flex-col gap-3 rounded-lg border border-border bg-bg p-3"
      aria-label={t("music.agent.selection", "Music selection")}
    >
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-body font-medium">
          {title || t("music.agent.selection", "Music selection")}
        </h3>
        <Button
          size="sm"
          leadingIcon={<Play />}
          disabled={!ids.length}
          onClick={() => player.playTracks(selected)}
        >
          {t("music.agent.audition", "Audition selection")}
        </Button>
      </div>
      {result.data?.truncated && (
        <p className="text-caption text-fg-muted">
          {t(
            "music.agent.bounded",
            "This is a bounded selection; refine it to explore more tracks.",
          )}
        </p>
      )}
      <ol className="max-h-80 overflow-y-auto rounded-md border border-border">
        {ordered.map((track, index) => (
          <li
            key={trackId(track)}
            className="flex items-center gap-2 border-t border-border px-2 py-1.5 first:border-t-0 hover:bg-hover"
          >
            {onSend && (
              <Checkbox
                checked={!excluded.has(trackId(track))}
                disabled={disabled}
                aria-label={t("music.agent.selectTrack", "Select {{title}}", {
                  title: trackTitle(track),
                })}
                onCheckedChange={() =>
                  setExcluded((previous) => {
                    const next = new Set(previous);
                    const id = trackId(track);
                    if (next.has(id)) next.delete(id);
                    else next.add(id);
                    return next;
                  })
                }
              />
            )}
            <button
              type="button"
              className="min-w-0 flex-1 cursor-pointer text-left"
              onClick={() => player.playTracks(ordered, index)}
            >
              <span className="block truncate text-body font-medium">{trackTitle(track)}</span>
              <span className="block truncate text-caption text-fg-muted">
                {trackArtist(track)}
              </span>
            </button>
            {onSend && (
              <>
                <IconButton
                  size="sm"
                  disabled={disabled || index === 0}
                  label={t("music.agent.moveUp", "Move {{title}} up", {
                    title: trackTitle(track),
                  })}
                  icon={<ArrowUp />}
                  onClick={() => move(index, -1)}
                />
                <IconButton
                  size="sm"
                  disabled={disabled || index === ordered.length - 1}
                  label={t("music.agent.moveDown", "Move {{title}} down", {
                    title: trackTitle(track),
                  })}
                  icon={<ArrowDown />}
                  onClick={() => move(index, 1)}
                />
              </>
            )}
          </li>
        ))}
      </ol>
      {onSend && (
        <div className="flex flex-col gap-2 border-t border-border pt-3">
          <p className="text-caption text-fg-muted">
            {t("music.agent.selected", "{{count}} tracks selected, in the order shown", {
              count: ids.length,
            })}
          </p>
          <form
            className="flex gap-2"
            onSubmit={(event) => {
              event.preventDefault();
              if (ids.length && prompt.trim() && !disabled) onSend(prompt.trim(), ids);
            }}
          >
            <Input
              size="sm"
              className="min-w-0 flex-1"
              aria-label={t("music.agent.refine", "Refine selection")}
              placeholder={t("music.agent.refine", "Refine selection")}
              value={prompt}
              disabled={disabled}
              onChange={(event) => setPrompt(event.target.value)}
            />
            <Button type="submit" size="sm" disabled={disabled || !ids.length || !prompt.trim()}>
              {t("music.agent.refine", "Refine selection")}
            </Button>
          </form>
          <form
            className="flex gap-2"
            onSubmit={(event) => {
              event.preventDefault();
              if (ids.length && playlistTitle.trim() && !disabled)
                onSend(
                  t(
                    "music.agent.savePrompt",
                    "Create a music playlist named “{{title}}” from exactly the attached selection, preserving its order. Ask me to confirm before saving.",
                    { title: playlistTitle.trim() },
                  ),
                  ids,
                );
            }}
          >
            <Input
              size="sm"
              className="min-w-0 flex-1"
              aria-label={t("music.agent.playlistTitle", "Playlist title")}
              placeholder={t("music.agent.playlistTitle", "Playlist title")}
              maxLength={100}
              value={playlistTitle}
              disabled={disabled}
              onChange={(event) => setPlaylistTitle(event.target.value)}
            />
            <Button
              type="submit"
              size="sm"
              variant="ink"
              disabled={disabled || !ids.length || !playlistTitle.trim()}
            >
              {t("music.agent.save", "Save playlist…")}
            </Button>
          </form>
        </div>
      )}
    </section>
  );
}
