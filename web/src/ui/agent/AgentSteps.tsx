import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from "react";
import { ChevronRight } from "lucide-react";
import { cx } from "../cx";
import { Appear, Swap, bake, springs, useSpring } from "../spring";
import { traceIcon, traceIconKey, type IslandTraceBlock } from "./model";
import { useAgentStrings } from "./strings";

/** A run's steps fold into one line from this many up, once they have all settled. */
const FOLD_FROM = 3;

/**
 * The steps of one assistant turn in the panel, as a thread of icons joined
 * by a hairline: the same objects the island lists as pills. A step arrives
 * out of a blur, its icon turns from the spinner into its outcome, and its
 * count rolls. A step with more to say (a hint, its parameters) opens in
 * place on a spring. From three settled steps up the run folds into one line
 * that opens the same way.
 */
export function AgentSteps({
  steps,
  animate = true,
  className,
}: {
  steps: IslandTraceBlock[];
  /** False for a transcript restored from an earlier visit: nothing performs. */
  animate?: boolean;
  className?: string;
}) {
  const strings = useAgentStrings();
  const settled = steps.every((s) => s.status !== "running" && s.status !== "pending");
  const foldable = settled && steps.length >= FOLD_FROM;
  const [open, setOpen] = useState(true);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
  }, []);

  const spring = bake(springs.snappy);
  const style = {
    "--island-spring": spring.easing,
    "--island-spring-duration": `${spring.duration}ms`,
  } as CSSProperties;

  const last = steps[steps.length - 1] ?? null;
  const list = (
    <div role="list" className="relative flex flex-col">
      {steps.map((step, index) => (
        <Appear
          key={step.id}
          animate={animate && mounted.current}
          className="relative"
          role="listitem"
        >
          {index < steps.length - 1 ? (
            <span aria-hidden className="absolute top-6 bottom-0 left-[11px] w-px bg-border" />
          ) : null}
          <StepRow step={step} />
        </Appear>
      ))}
    </div>
  );

  if (!foldable) {
    return (
      <div style={style} className={cx("my-2", className)}>
        {list}
      </div>
    );
  }

  return (
    <div style={style} className={cx("my-2", className)}>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={cx(
          "flex h-7 items-center gap-2 rounded-full pr-2.5 pl-1 text-caption text-fg-muted hover:bg-hover hover:text-fg",
          "transition-[background-color,color,scale] duration-(--island-spring-duration) ease-(--island-spring) active:scale-[0.97]",
        )}
      >
        <span className="inline-flex size-5 items-center justify-center rounded-full border border-border bg-bg">
          {traceIcon(last)}
        </span>
        <span className="tabular-nums">{strings.steps(steps.length)}</span>
        <ChevronRight
          aria-hidden
          className={cx(
            "size-3.5 transition-[rotate] duration-(--island-spring-duration) ease-(--island-spring)",
            open && "rotate-90",
          )}
        />
      </button>
      <SpringHeight open={open}>{list}</SpringHeight>
    </div>
  );
}

function StepRow({ step }: { step: IslandTraceBlock }) {
  const hasDetail = Boolean(step.body) || Boolean(step.params?.length);
  const [open, setOpen] = useState(false);
  const tone =
    step.status === "failed"
      ? "text-danger"
      : step.status === "warning"
        ? "text-warning"
        : step.status === "running"
          ? "text-fg"
          : "text-fg-muted";

  const head = (
    <>
      <span className="relative z-10 inline-flex size-6 shrink-0 items-center justify-center rounded-full border border-border bg-bg">
        <Swap
          swapKey={traceIconKey(step)}
          variant="icon"
          className="size-4 place-items-center"
          itemClassName="grid place-items-center"
        >
          {traceIcon(step)}
        </Swap>
      </span>
      <Swap
        swapKey={step.label}
        variant="roll"
        enterDelay={0}
        className="min-w-0 flex-1"
        itemClassName={cx("truncate text-caption", tone)}
      >
        {step.label}
      </Swap>
      {step.meta ? (
        <Swap
          swapKey={step.meta}
          variant="roll"
          enterDelay={0}
          className="shrink-0"
          itemClassName="text-caption text-fg-subtle tabular-nums"
        >
          {step.meta}
        </Swap>
      ) : null}
    </>
  );

  if (!hasDetail) {
    return <div className="flex min-h-7 items-center gap-2 py-0.5">{head}</div>;
  }

  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="group flex min-h-7 w-full items-center gap-2 rounded-md py-0.5 pr-1 text-left hover:bg-hover"
      >
        {head}
        <ChevronRight
          aria-hidden
          className={cx(
            "size-3.5 shrink-0 text-fg-subtle transition-[rotate] duration-(--island-spring-duration) ease-(--island-spring)",
            open && "rotate-90",
          )}
        />
      </button>
      <SpringHeight open={open}>
        <div className="space-y-2 pt-1 pb-2 pl-8 text-caption text-fg-muted">
          {step.body ? <p className="whitespace-pre-line">{step.body}</p> : null}
          {step.params && step.params.length > 0 ? (
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 rounded-md border border-border bg-bg-sunken px-3 py-2">
              {step.params.map((entry) => (
                <div key={entry.key} className="contents">
                  <dt className="font-mono text-mono text-fg-subtle">{entry.key}</dt>
                  <dd className="truncate font-mono text-mono text-fg">{entry.value}</dd>
                </div>
              ))}
            </dl>
          ) : null}
        </div>
      </SpringHeight>
    </div>
  );
}

/**
 * Opens and closes its content on a live spring, so a second click turns it
 * around mid-flight. Closed, the content is inert and leaves no height.
 */
function SpringHeight({ open, children }: { open: boolean; children: ReactNode }) {
  const outer = useRef<HTMLDivElement>(null);
  const inner = useRef<HTMLDivElement>(null);
  const target = useRef(open ? 1 : 0);
  const progress = useSpring(open ? 1 : 0, springs.settle, (p) => {
    const el = outer.current;
    const content = inner.current;
    if (!el || !content) return;
    const full = content.offsetHeight;
    const settledOpen = target.current === 1 && Math.abs(1 - p) < 0.002;
    el.style.height = settledOpen ? "" : `${Math.max(0, p) * full}px`;
    el.style.opacity = String(Math.min(1, Math.max(0, p * 1.4)));
  });
  useLayoutEffect(() => {
    target.current = open ? 1 : 0;
    progress.set(open ? 1 : 0, { config: open ? springs.morph : springs.settle });
  }, [open, progress]);
  return (
    <div ref={outer} className="overflow-hidden" inert={!open || undefined}>
      <div ref={inner}>{children}</div>
    </div>
  );
}
