// The upload tray (web/'s tray, compact): while a job runs, its progress and
// Cancel; when it ends, what happened (uploaded in how long, already there,
// failed, not sent) and Close.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, IconButton, Icon } from "lumilio-ui";
import { Progress } from "lumilio-ui/controls";
import { tn } from "../../lib/i18n";
import { describeDuration } from "./model/format";
import { emptySummary, percentComplete, summarizeProgress } from "./model/job-summary";
import { dismissJob, job, stopUpload } from "./state";

function duration(milliseconds: number): string {
  const { unit, value } = describeDuration(milliseconds);
  return unit === "hours" ? tn("upload.tray.duration.hours", value) : unit === "minutes" ? tn("upload.tray.duration.minutes", value) : tn("upload.tray.duration.seconds", value);
}

export function UploadTray() {
  const summary = () => summarizeProgress(job()?.progress ?? [], emptySummary([]));
  // The choice is made in JSX: a component body runs once (ARCHITECTURE).
  return (
    <>
      {job() ? (
    <View role="region" accessibilityLabel={t("upload.tray.label")} class="absolute bottom-4 right-4 w-80 gap-2 rounded-lg border border-border bg-bg-raised p-3">
      <View class="flex-row items-center justify-between">
        <Text class="text-sm font-medium text-fg">{t("upload.tray.label")}</Text>
        {job()!.running ? (
          <Button size="sm" variant="ghost" label={t("upload.tray.cancel")} onPress={stopUpload} />
        ) : (
          <IconButton size="sm" label={t("upload.tray.close")} icon={<Icon name="lucide/x" />} onPress={dismissJob} />
        )}
      </View>
      {job()!.running ? (
        <View class="gap-1">
          <Progress label={t("upload.tray.progress")} value={percentComplete(summary()) / 100} />
          <Text class="text-xs text-fg-muted">{t("upload.tray.percent", { percent: percentComplete(summary()) })}</Text>
        </View>
      ) : (
        <View class="gap-0.5">
          {summary().sentFiles > 0 ? (
            <Text class="text-sm text-fg">{tn("upload.tray.finished", summary().sentFiles, { duration: duration((job()!.finishedAt ?? Date.now()) - job()!.startedAt) })}</Text>
          ) : null}
          {summary().skippedFiles > 0 ? <Text class="text-xs text-fg-muted">{tn("upload.tray.duplicates", summary().skippedFiles)}</Text> : null}
          {summary().failedFiles > 0 ? <Text class="text-xs text-danger">{tn("upload.tray.failed", summary().failedFiles)}</Text> : null}
          {summary().stoppedFiles > 0 ? <Text class="text-xs text-fg-muted">{tn("upload.tray.notStarted", summary().stoppedFiles)}</Text> : null}
          {summary().totalFiles > 0 && summary().sentFiles + summary().skippedFiles + summary().failedFiles + summary().stoppedFiles === 0 ? (
            <Text class="text-xs text-fg-muted">{t("upload.tray.nothingSent")}</Text>
          ) : null}
        </View>
      )}
    </View>
      ) : null}
    </>
  );
}
