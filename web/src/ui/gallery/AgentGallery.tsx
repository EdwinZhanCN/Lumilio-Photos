import { useCallback, useEffect, useRef, useState } from "react";
import { RotateCcw } from "lucide-react";
import { Button, IconButton } from "../button";
import { cx } from "../cx";
import { SegmentedControl } from "../form";
import {
  AgentIsland,
  type AgentIslandSubmit,
  type IslandPhase,
  type IslandTraceBlock,
} from "../agent";
import { AgentPanelGallery } from "./AgentPanelGallery";
import { SAMPLE_APPROVAL, SAMPLE_MENTIONS, SAMPLE_MODES, SAMPLE_TRACE } from "./agentSamples";
import { GallerySection, Specimen } from "./GallerySection";

/** The agent surfaces: the island, then the panel pieces built from the same parts. */
export function AgentGallery() {
  return (
    <>
      <GallerySection title="Agent Island">
        <AgentIslandGallery />
      </GallerySection>
      <GallerySection title="Agent Panel">
        <AgentPanelGallery />
      </GallerySection>
    </>
  );
}

/**
 * The two-form (`pill` <-> `expand`) island: one live interactive instance
 * followed by every discrete state laid out side by side.
 */
function AgentIslandGallery() {
  const [widthMode, setWidthMode] = useState<"desktop" | "mobile">("desktop");
  const [phase, setPhase] = useState<IslandPhase>("search");
  const [expanded, setExpanded] = useState(false);
  const [blocks, setBlocks] = useState<IslandTraceBlock[]>([]);
  const [selectedTraceId, setSelectedTraceId] = useState<string | null>(null);
  const [stepProgress, setStepProgress] = useState<{ current: number; total: number } | null>(null);

  const timersRef = useRef<number[]>([]);
  const pendingApprovalAfterRef = useRef<IslandTraceBlock | null>(null);

  const clearTimers = useCallback(() => {
    for (const id of timersRef.current) window.clearTimeout(id);
    timersRef.current = [];
  }, []);

  useEffect(() => clearTimers, [clearTimers]);

  const simulateRun = useCallback(
    (withApproval: boolean, customLabel?: string) => {
      clearTimers();
      pendingApprovalAfterRef.current = null;
      const steps: IslandTraceBlock[] = withApproval
        ? [SAMPLE_TRACE[0], SAMPLE_TRACE[1], SAMPLE_APPROVAL, SAMPLE_TRACE[3]]
        : SAMPLE_TRACE.map((item, idx) =>
            idx === SAMPLE_TRACE.length - 1 && customLabel
              ? {
                  ...item,
                  body: `Completed "${customLabel}". Projected matching frames onto the wall. Scroll up inside this box to inspect all steps, or type a follow-up above.`,
                }
              : item,
          );

      setPhase("running");
      setExpanded(false);
      setBlocks([]);
      setSelectedTraceId(null);

      let elapsed = 0;
      for (let i = 0; i < steps.length; i += 1) {
        const step = steps[i];
        const stepNo = i + 1;

        const tStart = window.setTimeout(() => {
          setStepProgress({ current: stepNo, total: steps.length });
          const live: IslandTraceBlock = {
            ...step,
            status: step.kind === "approval" ? "pending" : "running",
          };
          setBlocks((prev) => [...prev.filter((b) => b.id !== live.id), live]);
          setSelectedTraceId(live.id);

          if (step.kind === "approval") {
            setPhase("approval");
            setExpanded(true);
            pendingApprovalAfterRef.current = steps[i + 1] ?? null;
          }
        }, elapsed);
        timersRef.current.push(tStart);

        if (step.kind === "approval") return;

        elapsed += 750;
        const isLast = i === steps.length - 1;
        const tDone = window.setTimeout(() => {
          setBlocks((prev) =>
            prev.map((b) => (b.id === step.id ? { ...step, status: "done" } : b)),
          );
          if (isLast) {
            setPhase("done");
            setStepProgress(null);
          }
        }, elapsed);
        timersRef.current.push(tDone);
      }
    },
    [clearTimers],
  );

  const handlePromptSubmit = useCallback(
    ({ prompt }: AgentIslandSubmit) => {
      const wantsApproval = /album|tag|like|playlist/i.test(prompt);
      simulateRun(wantsApproval, prompt);
    },
    [simulateRun],
  );

  const handleStop = useCallback(() => {
    clearTimers();
    pendingApprovalAfterRef.current = null;
    setBlocks((prev) =>
      prev.map((b) =>
        b.status === "running" || b.status === "pending" ? { ...b, status: "stopped" } : b,
      ),
    );
    setStepProgress(null);
    setPhase("done");
    setExpanded(true);
  }, [clearTimers]);

  const handleApprove = useCallback((blockId: string, approved: boolean) => {
    setBlocks((prev) =>
      prev.map((b) =>
        b.id === blockId ? { ...b, status: approved ? "committed" : "rejected" } : b,
      ),
    );
    const next = pendingApprovalAfterRef.current;
    pendingApprovalAfterRef.current = null;

    if (!approved || !next) {
      setPhase("done");
      setStepProgress(null);
      setExpanded(false);
      return;
    }

    setPhase("running");
    setExpanded(false);
    const timer = window.setTimeout(() => {
      setBlocks((prev) => [...prev, { ...next, status: "done" }]);
      setSelectedTraceId(next.id);
      setPhase("done");
      setStepProgress(null);
    }, 650);
    timersRef.current.push(timer);
  }, []);

  const handleReset = useCallback(() => {
    clearTimers();
    pendingApprovalAfterRef.current = null;
    setPhase("search");
    setExpanded(false);
    setBlocks([]);
    setSelectedTraceId(null);
    setStepProgress(null);
  }, [clearTimers]);

  const runningStep = blocks.length > 0 ? blocks[blocks.length - 1] : null;

  return (
    <div className="flex flex-col gap-8">
      {/* 1. Interactive Playground */}
      <Specimen label="Interactive (toggle Agent, type / or @, send, scroll inside Done)">
        <div className="flex w-full flex-col gap-4 rounded-lg border border-border bg-bg-sunken p-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <SegmentedControl
              size="sm"
              aria-label="Preview width"
              value={widthMode}
              onValueChange={(v) => setWidthMode(v as "desktop" | "mobile")}
              options={[
                { value: "desktop", label: "Desktop" },
                { value: "mobile", label: "Mobile 390px" },
              ]}
            />
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" variant="outline" onClick={() => simulateRun(false)}>
                Simulate run
              </Button>
              <Button size="sm" variant="outline" onClick={() => simulateRun(true)}>
                Simulate approval
              </Button>
              <IconButton size="sm" label="Reset" icon={<RotateCcw />} onClick={handleReset} />
            </div>
          </div>

          <div
            className={cx(
              "mx-auto flex h-72 w-full justify-center rounded-md border border-border bg-bg p-4 transition-[max-width] duration-base ease-enter",
              widthMode === "mobile" ? "max-w-sm" : "max-w-full",
            )}
          >
            <AgentIsland
              modes={SAMPLE_MODES}
              mentionOptions={SAMPLE_MENTIONS}
              className="max-w-md"
              phase={phase}
              expanded={expanded}
              blocks={blocks}
              runningStep={runningStep}
              stepProgress={stepProgress}
              selectedTraceId={selectedTraceId}
              onPhaseChange={setPhase}
              onExpandedChange={setExpanded}
              onSubmitPrompt={handlePromptSubmit}
              onStop={handleStop}
              onSelectTrace={setSelectedTraceId}
              onApprove={handleApprove}
            />
          </div>
        </div>
      </Specimen>

      {/* 2. Pill states */}
      <Specimen label="Pill form (single-line)">
        <div className="grid w-full grid-cols-1 gap-4 md:grid-cols-2 [&>div]:min-w-0">
          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">
              Search (default, no magnifying glass)
            </span>
            <AgentIsland inline dismissOnOutside={false} phase="search" />
          </div>

          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">Search only (assistant unavailable)</span>
            <AgentIsland inline dismissOnOutside={false} phase="search" agentAvailable={false} />
          </div>

          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">
              Agent active (with inline chips + Send)
            </span>
            <AgentIsland
              modes={SAMPLE_MODES}
              mentionOptions={SAMPLE_MENTIONS}
              inline
              dismissOnOutside={false}
              phase="agent"
              initialMode="curate"
              initialMentions={[SAMPLE_MENTIONS[0]]}
              initialPrompt="best autumn frames"
            />
          </div>

          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">Running (disabled input + Stop)</span>
            <AgentIsland
              modes={SAMPLE_MODES}
              mentionOptions={SAMPLE_MENTIONS}
              inline
              dismissOnOutside={false}
              phase="running"
              runningStep={{ ...SAMPLE_TRACE[1], meta: undefined, status: "running" }}
              stepProgress={{ current: 2, total: 4 }}
              blocks={SAMPLE_TRACE.slice(0, 2)}
            />
          </div>

          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">Done (click to expand)</span>
            <AgentIsland
              modes={SAMPLE_MODES}
              mentionOptions={SAMPLE_MENTIONS}
              inline
              dismissOnOutside={false}
              phase="done"
              expanded={false}
              blocks={SAMPLE_TRACE}
            />
          </div>
        </div>
      </Specimen>

      {/* 3. Expand states (fixed height) */}
      <Specimen label="Expand form (fixed height)">
        <div className="grid w-full grid-cols-1 gap-4 md:grid-cols-2 [&>div]:min-w-0">
          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">Trigger / (mode picker)</span>
            <AgentIsland
              inline
              dismissOnOutside={false}
              phase="agent"
              initialPrompt="/"
              modes={SAMPLE_MODES}
            />
          </div>

          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">Trigger @ (mention picker)</span>
            <AgentIsland
              inline
              dismissOnOutside={false}
              phase="agent"
              initialPrompt="@"
              mentionOptions={SAMPLE_MENTIONS}
            />
          </div>

          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">Approval (approve? + two actions)</span>
            <AgentIsland
              modes={SAMPLE_MODES}
              mentionOptions={SAMPLE_MENTIONS}
              inline
              dismissOnOutside={false}
              phase="approval"
              expanded
              blocks={[SAMPLE_TRACE[0], SAMPLE_TRACE[1], SAMPLE_APPROVAL]}
            />
          </div>

          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">
              Done expanded (follow-up input + last trace, scroll to collapse)
            </span>
            <AgentIsland
              modes={SAMPLE_MODES}
              mentionOptions={SAMPLE_MENTIONS}
              inline
              dismissOnOutside={false}
              phase="done"
              expanded
              initialTraceView="detail"
              blocks={SAMPLE_TRACE}
            />
          </div>

          <div className="flex flex-col gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <span className="text-caption text-fg-subtle">
              Trace collapsed list (scrollable pills, click any pill to expand)
            </span>
            <AgentIsland
              modes={SAMPLE_MODES}
              mentionOptions={SAMPLE_MENTIONS}
              inline
              dismissOnOutside={false}
              phase="done"
              expanded
              initialTraceView="list"
              blocks={SAMPLE_TRACE}
            />
          </div>
        </div>
      </Specimen>
    </div>
  );
}
