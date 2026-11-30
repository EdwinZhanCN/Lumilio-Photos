import { useUploadContext } from "../../state/useUploadContext.ts";
import UploadTrayView from "./UploadTrayView.tsx";

export interface UploadTrayProps {
  /** Pixels to keep clear at the bottom: the height of the music player bar when it is docked. */
  bottomOffset?: number;
}

/**
 * Every upload job, fixed at the bottom right. It survives navigation because
 * the jobs live in `UploadProvider`, and sits above the music player bar when
 * given its height.
 */
export default function UploadTray({ bottomOffset }: UploadTrayProps) {
  const { jobs, pauseJob, resumeJob, stopJob, retryJob, dismissJob } = useUploadContext();
  return (
    <UploadTrayView
      jobs={jobs}
      bottomOffset={bottomOffset}
      onPause={pauseJob}
      onResume={resumeJob}
      onStop={stopJob}
      onRetry={retryJob}
      onDismiss={dismissJob}
    />
  );
}
