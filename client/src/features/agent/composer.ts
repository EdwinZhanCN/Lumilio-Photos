// What both agent composers offer (the island's prompt and the panel's
// AgentComposer): the `/` modes, the `@` candidates, and whether the Agent
// is available at all. web/'s useSlashMacros, useMentionCandidates and
// useCapabilities.
import { computed, signal, untracked } from "nsh";
import { t } from "nsh/i18n";
import type { AgentModeOption, IslandMention } from "lumilio-ui/agent";
import { api } from "../../lib/session";
import { createMentionSources, type MentionType } from "./mentionSources";
import type { Mention, Mode } from "./store";

export type PickedMode = Exclude<Mode, "free">;
const MODES: PickedMode[] = ["review", "organize", "analyze", "curate"];

/** The `/` menu: a mode constrains the next turn, it is never a template. */
export function modeOptions(): AgentModeOption[] {
  return MODES.map((id) => ({ id, label: t(`lumilio.quickActions.${id}.label`), description: t(`lumilio.quickActions.${id}.description`) }));
}

export const isPickedMode = (value: string | null): value is PickedMode => MODES.includes(value as PickedMode);

/** The `@` menu's candidates, loaded once, the first time `@` opens. */
export const mentionCandidates = signal<IslandMention[]>([]);
/** A source of `@` candidates could not be read (web/'s `failed`): the panel says so under its composer. */
export const mentionsFailed = signal(false);
let session = 0;
let candidatesRequested = false;

type Read = Promise<{ data?: unknown; error?: unknown; response?: { status: number } }>;

/** web/'s useMentionCandidates. Pins answer 404 while the Agent is off, which leaves that kind empty and is no failure. */
export function loadMentionCandidates() {
  if (candidatesRequested) return;
  candidatesRequested = true;
  const mine = session;
  let failed = false;
  const read = (promise: Read, missingIsEmpty = false) =>
    promise.then(
      ({ data, error, response }) => {
        if (error !== undefined && !(missingIsEmpty && response?.status === 404)) failed = true;
        return data;
      },
      () => {
        failed = true;
        return undefined;
      },
    );
  const list = <T>(promise: Read, pick: (data: unknown) => T[], missingIsEmpty = false) => read(promise, missingIsEmpty).then((data) => (data ? pick(data) : []));
  void Promise.all([
    list(api.GET("/api/v1/people", { params: { query: { limit: 200, offset: 0 } } } as never), (data) => (data as { people?: { person_id?: number; name?: string | null }[] }).people ?? []),
    list(api.GET("/api/v1/albums", { params: { query: { limit: 100 } } } as never), (data) => (data as { albums?: { album_id?: number; album_name?: string }[] }).albums ?? []),
    list(api.GET("/api/v1/agent/pins", {}), (data) => (data as { pin_id?: string; title?: string | null; summary?: string | null }[]) ?? [], true),
    read(api.GET("/api/v1/assets/filter-options")),
  ]).then(([people, albums, pins, options]) => {
    if (mine !== session) return;
    mentionsFailed.set(failed);
    const sources = createMentionSources({
      people,
      albums,
      pins,
      cameras: (options as { camera_models?: string[] } | undefined)?.camera_models ?? [],
      lenses: (options as { lenses?: string[] } | undefined)?.lenses ?? [],
    });
    mentionCandidates.set(
      sources
        .flatMap((source) => source.search("", 200))
        .map((entity) => ({ id: `${entity.type}:${entity.id}`, kind: entity.type, kindLabel: t(`lumilio.mention.${entity.type}`), label: entity.label })),
    );
  });
}

/** An `@` pick as the turn sends it. */
export function toMention(item: IslandMention): Mention {
  const at = item.id.indexOf(":");
  return { type: item.kind as MentionType, id: at < 0 ? item.id : item.id.slice(at + 1), label: item.label };
}

/**
 * What the Server says of the Agent (web/'s resolveAgentAvailability before
 * a run): `checking` until it answers, `unreachable` when it cannot.
 */
export type AgentAvailability = "checking" | "disabled" | "not_configured" | "ready" | "unreachable";
export const availability = signal<AgentAvailability>("checking");
/** web/'s capability gate: the island is a search field and the panel says why until the Agent is ready. */
export const agentAvailable = computed(() => availability() === "ready");
let availabilityRequested = false;
let availabilityRead = 0;

/** Reads the capability again (the panel polls it while open, as web/ does every 5 s). */
export function refreshAgentAvailability(): Promise<void> {
  const mine = ++availabilityRead;
  const owner = session;
  return api
    .GET("/api/v1/capabilities")
    .then(
      ({ data, error }): AgentAvailability => (error === undefined && data?.llm?.availability) || "unreachable",
      (): AgentAvailability => "unreachable",
    )
    .then((next) => {
      if (mine === availabilityRead && owner === session) availability.set(next);
    });
}

/** The first read, from the island's body: untracked, so nothing it reads re-runs the body. */
export function loadAgentAvailability() {
  if (availabilityRequested) return;
  availabilityRequested = true;
  void untracked(refreshAgentAvailability);
}

export function resetComposer() {
  session++;
  candidatesRequested = false;
  availabilityRequested = false;
  mentionCandidates.set([]);
  mentionsFailed.set(false);
  availability.set("checking");
}
