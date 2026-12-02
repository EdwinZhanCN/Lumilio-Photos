import { useCallback, useEffect, useRef, useState } from "react";
import { RotateCcw, X } from "lucide-react";
import {
  AgentComposer,
  AgentSteps,
  ApprovalCard,
  type AgentComposerState,
  type ApprovalState,
  type IslandMention,
  type IslandTraceBlock,
} from "../agent";
import { IconButton } from "../button";
import { Icon } from "../icon";
import { Appear } from "../spring";
import { SAMPLE_MENTIONS, SAMPLE_MODES, SAMPLE_STEPS } from "./agentSamples";
import { Specimen } from "./GallerySection";

type Turn =
  | { id: string; role: "user"; text: string }
  | {
      id: string;
      role: "assistant";
      steps: IslandTraceBlock[];
      text: string;
      approval: ApprovalState | null;
    };

const STREAM = SAMPLE_STEPS.slice(0, 2).concat(SAMPLE_STEPS[3]);
const ANSWER =
  "Eight frames made it: the strongest of each burst from the Kyoto autumn walk. Tofukuji Maple Canopy and Kamo River Dusk lead the set.";

/**
 * The panel pieces: a live, simulated panel (send a message, watch the steps
 * stream, answer the approval), then each piece in each of its states.
 */
export function AgentPanelGallery() {
  return (
    <div className="flex flex-col gap-8">
      <Specimen label="Interactive panel (send anything; mention “album” to get an approval)">
        <SimulatedPanel />
      </Specimen>

      <Specimen label="Composer">
        <div className="grid w-full grid-cols-1 gap-6 md:grid-cols-2">
          <ComposerSpecimen label="Idle, with mode, mention, and context" state="idle" seeded />
          <ComposerSpecimen label="Running (comet on the rim, Stop)" state="running" />
          <ComposerSpecimen label="Waiting for approval (amber breath)" state="approval" />
          <ComposerSpecimen label="Stopping" state="running" stopping />
        </div>
      </Specimen>

      <Specimen label="Steps">
        <div className="grid w-full grid-cols-1 gap-6 md:grid-cols-2">
          <div className="rounded-lg border border-border bg-bg p-4">
            <AgentSteps
              animate={false}
              steps={[{ ...SAMPLE_STEPS[0] }, { ...SAMPLE_STEPS[1], status: "running" }]}
            />
          </div>
          <div className="rounded-lg border border-border bg-bg p-4">
            <AgentSteps animate={false} steps={SAMPLE_STEPS} />
          </div>
        </div>
      </Specimen>

      <Specimen label="Approval">
        <div className="grid w-full grid-cols-1 gap-x-6 md:grid-cols-2">
          {(
            [
              ["pending", undefined],
              ["submitting_approval", "Applying after server confirmation…"],
              ["committed", "Created “Kyoto Autumn Picks” with 8 assets."],
              ["failed", undefined],
            ] as [ApprovalState, string | undefined][]
          ).map(([state, outcome]) => (
            <ApprovalCard
              key={state}
              heading="Confirm action"
              message="Create the album “Kyoto Autumn Picks” with 8 assets?"
              state={state}
              outcome={outcome}
              error="The action was not confirmed. Retry safely."
              confirmLabel={state === "failed" ? "Retry confirm" : "Confirm"}
              onConfirm={() => {}}
              onCancel={() => {}}
            />
          ))}
        </div>
      </Specimen>
    </div>
  );
}

function ComposerSpecimen({
  label,
  state,
  stopping = false,
  seeded = false,
}: {
  label: string;
  state: AgentComposerState;
  stopping?: boolean;
  seeded?: boolean;
}) {
  const [mode, setMode] = useState<string | null>(seeded ? "curate" : null);
  const [mentions, setMentions] = useState<IslandMention[]>(seeded ? [SAMPLE_MENTIONS[2]] : []);
  const [context, setContext] = useState(seeded ? [{ id: "sel", label: "12 selected" }] : []);
  return (
    <div className="flex flex-col gap-2">
      <span className="text-caption text-fg-subtle">{label}</span>
      <div className="rounded-lg border border-border bg-bg p-3 pt-24">
        <AgentComposer
          modes={SAMPLE_MODES}
          mode={mode}
          onModeChange={setMode}
          mentionOptions={SAMPLE_MENTIONS}
          mentions={mentions}
          onMentionsChange={setMentions}
          context={context}
          onRemoveContext={(id) => setContext((list) => list.filter((c) => c.id !== id))}
          state={state}
          stopping={stopping}
          onSubmit={() => {}}
          onStop={() => {}}
        />
      </div>
    </div>
  );
}

function SimulatedPanel() {
  const [turns, setTurns] = useState<Turn[]>([]);
  const [state, setState] = useState<AgentComposerState>("idle");
  const [mode, setMode] = useState<string | null>(null);
  const [mentions, setMentions] = useState<IslandMention[]>([]);
  const timers = useRef<number[]>([]);
  const scrollRef = useRef<HTMLDivElement>(null);

  const clear = useCallback(() => {
    for (const id of timers.current) window.clearTimeout(id);
    timers.current = [];
  }, []);
  useEffect(() => clear, [clear]);
  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: "smooth" });
  }, [turns]);

  const later = (ms: number, fn: () => void) => timers.current.push(window.setTimeout(fn, ms));
  const patchAssistant = (
    id: string,
    patch: (turn: Extract<Turn, { role: "assistant" }>) => Turn,
  ) =>
    setTurns((list) =>
      list.map((turn) => (turn.id === id && turn.role === "assistant" ? patch(turn) : turn)),
    );

  const send = (text: string) => {
    clear();
    const wantsApproval =
      /album|tag|playlist/i.test(text) || mentions.some((m) => m.kind === "album");
    const id = `a-${Date.now()}`;
    setTurns((list) => [
      ...list,
      { id: `u-${Date.now()}`, role: "user", text },
      { id, role: "assistant", steps: [], text: "", approval: null },
    ]);
    setMode(null);
    setMentions([]);
    setState("running");
    STREAM.forEach((step, index) => {
      later(500 + index * 800, () =>
        patchAssistant(id, (turn) => ({
          ...turn,
          steps: [...turn.steps, { ...step, status: "running" }],
        })),
      );
      later(500 + index * 800 + 600, () =>
        patchAssistant(id, (turn) => ({
          ...turn,
          steps: turn.steps.map((s) => (s.id === step.id ? step : s)),
        })),
      );
    });
    const end = 500 + STREAM.length * 800;
    later(end, () => {
      if (wantsApproval) {
        patchAssistant(id, (turn) => ({ ...turn, approval: "pending" }));
        setState("approval");
      } else {
        patchAssistant(id, (turn) => ({ ...turn, text: ANSWER }));
        setState("idle");
      }
    });
  };

  const decide = (id: string, approved: boolean) => {
    patchAssistant(id, (turn) => ({
      ...turn,
      approval: approved ? "submitting_approval" : "submitting_rejection",
    }));
    setState("running");
    later(900, () => {
      patchAssistant(id, (turn) => ({ ...turn, approval: approved ? "committed" : "rejected" }));
      setState("idle");
    });
  };

  const stop = () => {
    clear();
    setTurns((list) =>
      list.map((turn) =>
        turn.role === "assistant"
          ? {
              ...turn,
              steps: turn.steps.map((s) =>
                s.status === "running" ? { ...s, status: "stopped" as const } : s,
              ),
              approval: turn.approval === "pending" ? "cancelled" : turn.approval,
            }
          : turn,
      ),
    );
    setState("idle");
  };

  return (
    <div className="flex h-140 w-full max-w-md flex-col overflow-hidden rounded-lg border border-border bg-bg">
      <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border pr-2 pl-4">
        <span
          aria-hidden
          className={state === "running" ? "inline-flex motion-safe:animate-spin" : "inline-flex"}
          style={
            state === "running"
              ? { animationDuration: "2.4s", transformOrigin: "50% 62.5%" }
              : undefined
          }
        >
          <Icon name="assistant" size={16} className="text-fg-muted" />
        </span>
        <span className="flex-1 text-body font-medium">Assistant</span>
        <IconButton
          label="New conversation"
          icon={<RotateCcw />}
          onClick={() => {
            clear();
            setTurns([]);
            setState("idle");
          }}
        />
        <IconButton label="Close" icon={<X />} />
      </header>
      <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto">
        <div className="flex flex-col gap-6 px-4 py-4">
          {turns.length === 0 ? (
            <p className="text-body text-fg-muted">Ask about your assets, or choose a mode.</p>
          ) : null}
          {turns.map((turn) =>
            turn.role === "user" ? (
              <Appear key={turn.id} className="flex justify-end">
                <div className="max-w-[80%] rounded-lg bg-bg-sunken px-3 py-2 text-body text-fg">
                  {turn.text}
                </div>
              </Appear>
            ) : (
              <div key={turn.id}>
                {turn.steps.length > 0 ? <AgentSteps steps={turn.steps} /> : null}
                {turn.approval ? (
                  <ApprovalCard
                    heading="Confirm action"
                    message="Create the album “Kyoto Autumn Picks” with 8 assets?"
                    state={turn.approval}
                    outcome={
                      turn.approval === "committed"
                        ? "Created “Kyoto Autumn Picks” with 8 assets."
                        : turn.approval === "rejected"
                          ? "Cancelled"
                          : turn.approval === "cancelled"
                            ? "Stopped"
                            : "Applying after server confirmation…"
                    }
                    confirmLabel="Confirm"
                    onConfirm={() => decide(turn.id, true)}
                    onCancel={() => decide(turn.id, false)}
                  />
                ) : null}
                {turn.text ? (
                  <Appear>
                    <p className="text-body text-fg">{turn.text}</p>
                  </Appear>
                ) : null}
              </div>
            ),
          )}
        </div>
      </div>
      <div className="shrink-0 border-t border-border p-3">
        <AgentComposer
          modes={SAMPLE_MODES}
          mode={mode}
          onModeChange={setMode}
          mentionOptions={SAMPLE_MENTIONS}
          mentions={mentions}
          onMentionsChange={setMentions}
          state={state}
          onSubmit={send}
          onStop={stop}
        />
      </div>
    </div>
  );
}
