import { useState } from "react";
import { Link } from "react-router-dom";
import { ChevronDown, ChevronUp, Pause, Play, RotateCcw, Square, X } from "lucide-react";
import { Alert, Button, IconButton, ProgressBar } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { useI18n } from "@/lib/i18n";
import { describeDuration, formatTransferSize } from "../../model/format.ts";
import { percentComplete } from "../../model/job-summary.ts";
import { estimateTimeLeft } from "../../model/transfer-meter.ts";
import { blockedSentence } from "../../modules/intake/blockedCopy.ts";
import type { UploadJob } from "../../state/jobs.ts";
import SpeedGraph from "./SpeedGraph.tsx";
import { durationText, timeLeftText } from "./trayCopy.ts";
import { useThrottledValue } from "./useThrottledValue.ts";

/** Text and graph change at most twice a second. */
export const TEXT_INTERVAL_MS = 500;

export interface JobActions {
  onPause: (id: string) => void;
  onResume: (id: string) => void;
  onStop: (id: string) => void;
  onRetry: (id: string) => void;
  onDismiss: (id: string) => void;
  /** Where the history of finished uploads lives; `null` hides the link (Processing is admin-only). */
  historyHref?: string | null;
}

interface JobCardProps extends JobActions {
  job: UploadJob;
}

/** One job in the tray: a single line, or the detailed view with the speed graph. */
export default function JobCard({
  job,
  historyHref = "/settings/processing",
  ...actions
}: JobCardProps) {
  const { t, i18n } = useI18n();
  const [expanded, setExpanded] = useState(false);
  // Controls follow the live job; the numbers follow it twice a second.
  const slowJob = useThrottledValue(job, TEXT_INTERVAL_MS);
  const settled = job.phase === "finished" || job.phase === "blocked";
  const data = settled ? job : slowJob;

  const { summary } = data;
  const percent = percentComplete(summary);
  const speed = data.meter.rate;
  const speedLabel =
    speed !== null && speed > 0
      ? t("upload.tray.speed", "{{rate}} a second", { rate: formatTransferSize(speed) })
      : undefined;
  const left = estimateTimeLeft(data.meter, summary.remainingBytes);
  const sendingNow = job.phase === "running" || job.phase === "paused" || job.phase === "stopping";

  const controls = (
    <>
      {job.phase === "paused" ? (
        <IconButton
          size="sm"
          variant="ghost"
          label={t("upload.tray.resume", "Resume upload")}
          icon={<Play />}
          onClick={() => actions.onResume(job.id)}
        />
      ) : (
        <IconButton
          size="sm"
          variant="ghost"
          label={t("upload.tray.pause", "Pause upload")}
          icon={<Pause />}
          disabled={job.phase !== "running"}
          onClick={() => actions.onPause(job.id)}
        />
      )}
      <IconButton
        size="sm"
        variant="ghost"
        label={t("upload.tray.stop", "Stop upload")}
        icon={<Square />}
        pending={job.phase === "stopping"}
        onClick={() => actions.onStop(job.id)}
      />
    </>
  );

  if (job.phase === "queued") {
    return (
      <Card>
        <div className="flex items-center gap-2">
          <p className="min-w-0 flex-1 truncate text-body text-fg-muted">
            {t("upload.tray.queued", "Waiting for the upload before it.")}
          </p>
          <IconButton
            size="sm"
            variant="ghost"
            label={t("upload.tray.cancel", "Cancel upload")}
            icon={<X />}
            onClick={() => actions.onStop(job.id)}
          />
        </div>
      </Card>
    );
  }

  if (sendingNow && !expanded) {
    return (
      <Card>
        <div className="flex items-center gap-2">
          <span className="w-10 shrink-0 text-body font-medium tabular-nums">{percent}%</span>
          <ProgressBar
            className="min-w-0 flex-1"
            tone="accent"
            value={percent}
            aria-label={t("upload.tray.progress", "Upload progress")}
          />
          {controls}
          <IconButton
            size="sm"
            variant="ghost"
            label={t("upload.tray.expand", "Show details")}
            icon={<ChevronUp />}
            onClick={() => setExpanded(true)}
          />
        </div>
      </Card>
    );
  }

  const failedCount = summary.failedFiles;
  const finishedWithRetry = job.phase === "finished" && job.failed.length > 0;

  return (
    <Card>
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <HeaderSentence job={data} phase={job.phase} />
          {sendingNow ? (
            <p className="text-caption text-fg-muted tabular-nums">
              {t("upload.tray.percent", "{{percent}}% complete", { percent })}
            </p>
          ) : null}
        </div>
        {sendingNow ? (
          <>
            {controls}
            <IconButton
              size="sm"
              variant="ghost"
              label={t("upload.tray.collapse", "Hide details")}
              icon={<ChevronDown />}
              onClick={() => setExpanded(false)}
            />
          </>
        ) : (
          <IconButton
            size="sm"
            variant="ghost"
            label={t("upload.tray.close", "Close")}
            icon={<X />}
            onClick={() => actions.onDismiss(job.id)}
          />
        )}
      </div>

      {job.phase !== "blocked" ? (
        <SpeedGraph
          meter={data.meter}
          percent={percent}
          label={t("upload.tray.progress", "Upload progress")}
          speedLabel={speedLabel}
          finished={job.phase === "finished"}
        />
      ) : null}

      {sendingNow ? (
        <DefinitionList
          items={[
            { label: t("upload.tray.sending", "Sending"), value: summary.currentFileName ?? null },
            {
              label: t("upload.tray.timeLeftLabel", "Time left"),
              value: left ? timeLeftText(t, left) : null,
            },
            {
              label: t("upload.tray.filesLeft", "Files left"),
              value: summary.remainingFiles.toLocaleString(i18n.language),
            },
            {
              label: t("upload.tray.sizeLeft", "Size left"),
              value: formatTransferSize(summary.remainingBytes),
            },
          ]}
        />
      ) : null}

      {summary.skippedFiles > 0 ? (
        <p className="text-caption text-fg-muted">
          {t(
            "upload.tray.duplicates",
            "{{count, number}} files were already here and were not sent.",
            { count: summary.skippedFiles },
          )}
        </p>
      ) : null}

      {job.phase === "blocked" && job.blockedReason ? (
        <Alert
          tone="warning"
          action={
            <Button size="sm" leadingIcon={<RotateCcw />} onClick={() => actions.onRetry(job.id)}>
              {t("upload.tray.retry", "Retry")}
            </Button>
          }
        >
          {blockedSentence[job.blockedReason](t)}
        </Alert>
      ) : failedCount > 0 ? (
        <Alert
          tone="warning"
          action={
            finishedWithRetry ? (
              <Button size="sm" leadingIcon={<RotateCcw />} onClick={() => actions.onRetry(job.id)}>
                {t("upload.tray.retry", "Retry")}
              </Button>
            ) : undefined
          }
        >
          {t("upload.tray.failed", "{{count, number}} files failed.", { count: failedCount })}
        </Alert>
      ) : null}

      {settled && historyHref ? (
        <Link
          to={historyHref}
          className="text-caption text-accent-text underline-offset-2 hover:underline"
        >
          {t("upload.tray.history", "History is in Processing")}
        </Link>
      ) : null}
    </Card>
  );
}

function Card({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-3 rounded-lg border border-border bg-bg-raised p-3 shadow-overlay">
      {children}
    </div>
  );
}

function HeaderSentence({ job, phase }: { job: UploadJob; phase: UploadJob["phase"] }) {
  const { t } = useI18n();
  const { summary } = job;

  if (phase === "blocked") {
    return (
      <p role="status" className="text-body font-medium">
        {t("upload.tray.notStarted", "{{count, number}} files were not sent.", {
          count: job.files.length,
        })}
      </p>
    );
  }
  if (phase === "finished") {
    const duration = durationText(t, describeDuration(job.elapsedMs));
    if (job.stopped) {
      return (
        <p role="status" className="text-body font-medium">
          {t(
            "upload.tray.stopped",
            "Stopped. {{count, number}} files were uploaded in {{duration}}.",
            {
              count: summary.sentFiles,
              duration,
            },
          )}
        </p>
      );
    }
    return (
      <p role="status" className="text-body font-medium">
        {summary.sentFiles > 0
          ? t("upload.tray.finished", "{{count, number}} files uploaded in {{duration}}.", {
              count: summary.sentFiles,
              duration,
            })
          : t("upload.tray.nothingSent", "No files needed uploading.")}
      </p>
    );
  }
  if (phase === "paused") {
    return (
      <p className="text-body font-medium">
        {t("upload.tray.paused", "Paused. Files already being sent will finish.")}
      </p>
    );
  }
  if (phase === "stopping") {
    return (
      <p className="text-body font-medium">
        {t("upload.tray.stopping", "Stopping. Files already being sent will finish.")}
      </p>
    );
  }
  return (
    <p className="text-body font-medium break-words">
      {job.repositoryName
        ? t("upload.tray.uploadingTo", "Uploading {{count, number}} files to {{repository}}.", {
            count: summary.totalFiles,
            repository: job.repositoryName,
          })
        : t("upload.tray.uploading", "Uploading {{count, number}} files.", {
            count: summary.totalFiles,
          })}
    </p>
  );
}
