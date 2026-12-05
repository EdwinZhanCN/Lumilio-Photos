import { X } from "lucide-react";
import {
  IconButton,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  cx,
} from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { formatMusicDuration, trackArtist, trackTitle } from "../model/music";
import { useMusicPlayer } from "../state/MusicPlayerProvider";

/** The play queue as a table. Choosing a row plays it; the playing row takes `accent-soft`. */
export default function MusicQueue() {
  const { t } = useI18n();
  const { queue, currentIndex, playQueueIndex, removeQueueIndex } = useMusicPlayer();
  if (queue.length === 0) {
    return (
      <p className="text-body text-fg-muted">{t("music.queue.empty", "The queue is empty.")}</p>
    );
  }
  return (
    <Table density="compact" aria-label={t("music.queue.title", "Play queue")}>
      <TableHead>
        <TableRow>
          <TableHeaderCell align="right" width={48}>
            {t("music.columns.number", "No.")}
          </TableHeaderCell>
          <TableHeaderCell>{t("music.columns.track", "Track")}</TableHeaderCell>
          <TableHeaderCell align="right" width={64}>
            {t("music.columns.time", "Time")}
          </TableHeaderCell>
          <TableHeaderCell width={40}>
            <span className="sr-only">{t("music.queue.remove", "Remove from queue")}</span>
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {queue.map((item, index) => {
          const isCurrent = index === currentIndex;
          return (
            <TableRow
              key={`${item.entryId ?? item.track.track_id}-${index}`}
              selected={isCurrent}
              onClick={
                item.available
                  ? (event) => {
                      if ((event.target as HTMLElement).closest("button")) return;
                      playQueueIndex(index);
                    }
                  : undefined
              }
            >
              <TableCell numeric muted className="w-12">
                {index + 1}
              </TableCell>
              <TableCell className="max-w-0">
                <span className={cx("block truncate font-medium", isCurrent && "text-accent-text")}>
                  {trackTitle(item.track)}
                </span>
                <span className="block truncate text-caption text-fg-muted">
                  {item.available
                    ? trackArtist(item.track)
                    : t("music.queue.unavailable", "Unavailable")}
                </span>
              </TableCell>
              <TableCell numeric muted className="w-16">
                {formatMusicDuration(item.track.duration)}
              </TableCell>
              <TableCell className="w-10 px-1">
                <IconButton
                  size="sm"
                  label={t("music.queue.remove", "Remove from queue")}
                  icon={<X />}
                  onClick={() => removeQueueIndex(index)}
                />
              </TableCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}
