import { useI18n } from "@/lib/i18n";
import type { UploadJob } from "../../state/jobs.ts";
import JobCard, { type JobActions } from "./JobCard.tsx";

export interface UploadTrayViewProps extends JobActions {
  jobs: UploadJob[];
  /** Pixels to keep clear at the bottom, for a docked player bar. */
  bottomOffset?: number;
}

/**
 * The tray, drawn from plain props. It renders nothing when no job exists, so
 * an idle app carries no trace of it.
 */
export default function UploadTrayView({
  jobs,
  bottomOffset = 0,
  ...actions
}: UploadTrayViewProps) {
  const { t } = useI18n();
  if (jobs.length === 0) return null;

  return (
    <section
      aria-label={t("upload.tray.label", "Uploads")}
      className="fixed right-4 left-4 z-overlay flex flex-col gap-2 sm:left-auto sm:w-90"
      style={{ bottom: `calc(1rem + ${bottomOffset}px)` }}
    >
      {jobs.map((job) => (
        <JobCard key={job.id} job={job} {...actions} />
      ))}
    </section>
  );
}
