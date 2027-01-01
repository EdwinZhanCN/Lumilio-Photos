// The upload sentences built from a model value (web/'s blockedCopy and
// trayCopy): each case calls `t` with a literal key, so `nsh check` sees it.
import { t } from "nsh/i18n";
import { tn } from "../../lib/i18n";
import type { BlockedReason } from "./model/blocked";
import { describeDuration, type Duration } from "./model/format";
import type { UploadJob } from "./model/jobs";
import type { TimeLeft } from "./model/transfer-meter";

/** One sentence per reason an upload cannot start. */
export const blockedSentence: Record<BlockedReason, () => string> = {
  offline: () => t("upload.blocked.offline"),
  low_space: () => t("upload.blocked.lowSpace"),
  unavailable: () => t("upload.blocked.unavailable"),
};

/** A rounded time left as words: "About 40 seconds", never a ticking countdown. */
export function timeLeftText(left: TimeLeft): string {
  switch (left.unit) {
    case "moment":
      return t("upload.tray.timeLeft.moment");
    case "seconds":
      return tn("upload.tray.timeLeft.seconds", left.value);
    case "minutes":
      return tn("upload.tray.timeLeft.minutes", left.value);
    case "hours":
      return tn("upload.tray.timeLeft.hours", left.value);
  }
}

/** How long a finished transfer took, as words. */
export function durationText(duration: Duration): string {
  switch (duration.unit) {
    case "seconds":
      return tn("upload.tray.duration.seconds", duration.value);
    case "minutes":
      return tn("upload.tray.duration.minutes", duration.value);
    case "hours":
      return tn("upload.tray.duration.hours", duration.value);
  }
}

/** What became of a job that has ended: how many files were uploaded, in how long. */
export function finishedText({ summary, stopped, elapsedMs }: Pick<UploadJob, "summary" | "stopped" | "elapsedMs">): string {
  const duration = durationText(describeDuration(elapsedMs));
  if (stopped) return tn("upload.tray.stopped", summary.sentFiles, { duration });
  if (summary.sentFiles > 0) return tn("upload.tray.finished", summary.sentFiles, { duration });
  return summary.failedFiles > 0 ? tn("upload.tray.notStarted", summary.failedFiles) : t("upload.tray.nothingSent");
}

/** What a system notification says of a job that has ended; null for one the user stopped. */
export function finishedNotice(job: Pick<UploadJob, "summary" | "stopped" | "elapsedMs">): { title: string; body?: string } | null {
  if (job.stopped) return null;
  const { sentFiles, failedFiles } = job.summary;
  return { title: finishedText(job), body: sentFiles > 0 && failedFiles > 0 ? tn("upload.tray.failed", failedFiles) : undefined };
}
