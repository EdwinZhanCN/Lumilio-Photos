// The upload tray (web/'s UploadTrayView, JobCard and SpeedGraph), fixed at
// the bottom right while a job exists: a card per job, in the order they were
// started. A queued job is one line with Cancel. A job being sent is one line
// (percent, the bar, Pause or Resume, Stop, Show details) or its details:
// what it is doing, the speed graph (the progress bar and the speed record at
// once, an `nsh/base/plot` Area and Line, the speed now on its hairline), the
// file being sent, a rounded time left from the meter, files and size left.
// Finished, it says what happened (uploaded in how long, stopped, nothing
// needed sending) over the record in grey, what was already there, what
// failed (with Retry), and where the history is; blocked, why it could not
// start, with Retry. The numbers follow the job at most twice a second; the
// controls follow it at once.
import { computed, effect, signal, Text, token, untracked, View } from "nsh";
import { Area, Grid, Line, Plot, PlotLabel } from "nsh/base/plot";
import { t } from "nsh/i18n";
import { Alert, Button, Icon, IconButton, TextLink } from "lumilio-ui";
import { Progress } from "lumilio-ui/controls";
import { DefinitionList } from "../../components/ledger";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import type { PickedFile } from "../../platform/files";
import { blockedSentence, durationText, timeLeftText } from "./copy";
import { describeDuration, formatTransferSize } from "./model/format";
import { buildGraph } from "./model/graph";
import { percentComplete } from "./model/job-summary";
import { isActivePhase, type UploadJob } from "./model/jobs";
import { estimateTimeLeft, type TransferMeter } from "./model/transfer-meter";
import { dismissJob, jobs, pauseJob, resumeJob, retryJob, stopJob } from "./state";

/** Text and graph change at most twice a second (web/'s TEXT_INTERVAL_MS). */
const TEXT_INTERVAL_MS = 500;

/**
 * `source`, changing at most once per interval (web/'s useThrottledValue):
 * a change after a quiet interval shows on the next turn, later ones wait for
 * the interval to pass and then show the newest. Written from a timer, never
 * from the effect.
 */
function throttled<T>(source: () => T, intervalMs: number): () => T {
  const shown = signal<T>(untracked(source));
  let shownAt = 0;
  effect(() => {
    const value = source();
    const timer = setTimeout(
      () => {
        shownAt = Date.now();
        shown.set(value);
      },
      Math.max(0, shownAt + intervalMs - Date.now()),
    );
    return () => clearTimeout(timer);
  });
  return shown;
}

/**
 * One graph, 72 points high, that is both the progress bar and the speed
 * record: it fills from the left as the job completes, its height at each
 * point the throughput then. While sending, a hairline and its label give the
 * speed now; finished, the record stays in grey without them.
 */
function SpeedGraph(props: { meter: TransferMeter; percent: number; label: string; speedLabel?: string; finished: boolean }) {
  const graph = computed(() => buildGraph(props.meter));
  const showNow = () => !props.finished && Boolean(props.speedLabel);
  // One element to assistive technologies: the progress bar, the speed now read after it.
  return (
    <View
      role="progressbar"
      accessible
      accessibilityLabel={props.label}
      accessibilityValue={{ min: 0, max: 100, now: props.percent }}
      accessibilityDescription={showNow() ? props.speedLabel : undefined}
      class="h-18 overflow-hidden rounded-sm border border-border bg-bg-sunken"
    >
      <If when={graph().rows.length > 0}>
        <Plot
          testID="upload-speed-graph"
          data={graph().rows}
          x="x"
          y="rate"
          xScale={{ type: "linear", domain: [0, graph().span] }}
          yScale={{ type: "linear", domain: [0, graph().top] }}
          interactive={false}
          motion={{ update: { duration: token("motion-slow"), easing: "easeOut" } }}
          class="flex-1"
        >
          <Area curve="linear" class={props.finished ? "fill-fg-subtle/20" : "fill-accent/20"} />
          <Line curve="linear" class={props.finished ? "stroke-fg-subtle stroke-[1.5]" : "stroke-accent stroke-[1.5]"} />
          <Grid y={[graph().now]} class={showNow() ? "stroke-fg/55" : "stroke-none"} />
          <PlotLabel
            class="text-xs font-medium tabular-nums text-fg"
            texts={showNow() ? [{ text: props.speedLabel!, x: graph().span, y: graph().labelAt, align: "right", class: "-translate-y-1/2 mr-1.5 rounded-sm bg-bg-sunken px-1" }] : []}
          />
        </Plot>
      </If>
    </View>
  );
}

/** One job in the tray: a single line, or the details with the speed graph. */
function JobCard(props: { job: () => UploadJob<PickedFile>; navigate?: (path: string) => void }) {
  const expanded = signal(false);
  const live = () => props.job();
  const slow = throttled(live, TEXT_INTERVAL_MS);
  const id = computed(() => live().id);
  const phase = computed(() => live().phase);
  const settled = computed(() => phase() === "finished" || phase() === "blocked");
  const sendingNow = computed(() => isActivePhase(phase()));
  const canRetry = computed(() => phase() === "finished" && live().failed.length > 0);
  // Controls follow the live job; the numbers follow it twice a second.
  const data = () => (settled() ? live() : slow());
  const summary = () => data().summary;
  const percent = () => percentComplete(summary());
  const speedLabel = () => {
    const rate = data().meter.rate;
    return rate !== null && rate > 0 ? t("upload.tray.speed", { rate: formatTransferSize(rate) }) : undefined;
  };
  const left = () => estimateTimeLeft(data().meter, summary().remainingBytes);

  const header = () => {
    switch (phase()) {
      case "blocked":
        return tn("upload.tray.notStarted", live().files.length);
      case "finished": {
        const took = durationText(describeDuration(live().elapsedMs));
        if (live().stopped) return tn("upload.tray.stopped", summary().sentFiles, { duration: took });
        return summary().sentFiles > 0 ? tn("upload.tray.finished", summary().sentFiles, { duration: took }) : t("upload.tray.nothingSent");
      }
      case "paused":
        return t("upload.tray.paused");
      case "stopping":
        return t("upload.tray.stopping");
      default:
        return data().repositoryName ? tn("upload.tray.uploadingTo", summary().totalFiles, { repository: data().repositoryName! }) : tn("upload.tray.uploading", summary().totalFiles);
    }
  };

  const controls = () => (
    <>
      <If
        when={phase() === "paused"}
        else={<IconButton size="sm" label={t("upload.tray.pause")} icon={<Icon name="lucide/pause" />} disabled={phase() !== "running"} onPress={() => pauseJob(id())} />}
      >
        <IconButton size="sm" label={t("upload.tray.resume")} icon={<Icon name="lucide/play" />} onPress={() => resumeJob(id())} />
      </If>
      <IconButton size="sm" label={t("upload.tray.stop")} icon={<Icon name="lucide/square" />} pending={phase() === "stopping"} onPress={() => stopJob(id())} />
    </>
  );
  const retry = () => <Button size="sm" label={t("upload.tray.retry")} leadingIcon="lucide/rotate-ccw" onPress={() => retryJob(id())} />;

  // The choice is made in JSX: a component body runs once (ARCHITECTURE).
  return (
    <View class="gap-3 rounded-lg border border-border bg-bg-raised p-3">
      <If
        when={phase() !== "queued"}
        else={
          <View class="flex-row items-center gap-2">
            <Text class="min-w-0 flex-1 truncate text-sm text-fg-muted">{t("upload.tray.queued")}</Text>
            <IconButton size="sm" label={t("upload.tray.cancel")} icon={<Icon name="lucide/x" />} onPress={() => stopJob(id())} />
          </View>
        }
      >
        <If
          when={!(sendingNow() && !expanded())}
          else={
            <View class="flex-row items-center gap-2">
              <Text class="w-10 shrink-0 tabular-nums text-sm font-medium text-fg">{`${percent()}%`}</Text>
              <View class="min-w-0 flex-1">
                <Progress tone="accent" label={t("upload.tray.progress")} value={percent()} max={100} />
              </View>
              {controls()}
              <IconButton size="sm" label={t("upload.tray.expand")} icon={<Icon name="lucide/chevron-up" />} onPress={() => expanded.set(true)} />
            </View>
          }
        >
          <View class="flex-row items-start gap-2">
            <View class="min-w-0 flex-1">
              <Text role={settled() ? "status" : undefined} class="text-sm font-medium text-fg">
                {header()}
              </Text>
              <If when={sendingNow()}>
                <Text class="tabular-nums text-xs text-fg-muted">{t("upload.tray.percent", { percent: percent() })}</Text>
              </If>
            </View>
            <If when={sendingNow()} else={<IconButton size="sm" label={t("upload.tray.close")} icon={<Icon name="lucide/x" />} onPress={() => dismissJob(id())} />}>
              {controls()}
              <IconButton size="sm" label={t("upload.tray.collapse")} icon={<Icon name="lucide/chevron-down" />} onPress={() => expanded.set(false)} />
            </If>
          </View>
          <If when={phase() !== "blocked"}>
            <SpeedGraph meter={data().meter} percent={percent()} label={t("upload.tray.progress")} speedLabel={speedLabel()} finished={phase() === "finished"} />
          </If>
          <If when={sendingNow()}>
            <DefinitionList
              items={[
                { label: t("upload.tray.sending"), value: summary().currentFileName ?? null },
                { label: t("upload.tray.timeLeftLabel"), value: left() ? timeLeftText(left()!) : null },
                { label: t("upload.tray.filesLeft"), value: new Intl.NumberFormat(effectiveLanguage()).format(summary().remainingFiles) },
                { label: t("upload.tray.sizeLeft"), value: formatTransferSize(summary().remainingBytes) },
              ]}
            />
          </If>
          <If when={summary().skippedFiles > 0}>
            <Text class="text-xs text-fg-muted">{tn("upload.tray.duplicates", summary().skippedFiles)}</Text>
          </If>
          <If
            when={phase() === "blocked" && live().blockedReason}
            else={
              <If when={summary().failedFiles > 0}>
                <Alert tone="warning" action={canRetry() ? retry() : undefined}>
                  {tn("upload.tray.failed", summary().failedFiles)}
                </Alert>
              </If>
            }
          >
            <Alert tone="warning" action={retry()}>
              {blockedSentence[live().blockedReason!]()}
            </Alert>
          </If>
          <If when={settled() && props.navigate}>
            <TextLink size="xs" label={t("upload.tray.history")} class="self-start" onPress={() => props.navigate?.("/settings/processing")} />
          </If>
        </If>
      </If>
    </View>
  );
}

/** `navigate` shows the link to the upload history (Processing); without it the link is hidden (web/'s historyHref null). */
export function UploadTray(props: { navigate?: (path: string) => void }) {
  return (
    <If when={jobs().length > 0}>
      <View role="region" accessibilityLabel={t("upload.tray.label")} class="absolute bottom-4 right-4 gap-2" style={{ width: 360, maxWidth: "92%" }}>
        <Each of={jobs()} key={(job) => job.id}>
          {(job) => <JobCard job={job} navigate={props.navigate} />}
        </Each>
      </View>
    </If>
  );
}
