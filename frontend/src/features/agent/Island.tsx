// web/'s Search / Agent Island, in the top bar: Ask Lumilio turns the search
// field into the Agent's prompt. A turn runs (Stop), waits for approval
// (Confirm / Cancel), or settles folded: Show the steps expands its trace,
// which a follow-up continues and Open in the Agent panel moves to the panel.
// The prompt is a textbox: nsh's Input takes no combobox role.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Icon, IconButton } from "lumilio-ui";
import { TurnView } from "./TurnView";
import { createMentionSources, type MentionSource } from "./mentionSources";
import { api } from "../../lib/session";
import { generating, islandActive, islandExpanded, lastTurn, panelOpen, send, stop, type Mention, type Mode } from "./store";

export function IslandToggle() {
  return (
    <IconButton
      label={islandActive() ? t("lumilio.island.deactivate") : t("lumilio.island.activate")}
      icon={<Icon name={islandActive() ? "lucide/search" : "lucide/sparkles"} />}
      onPress={() => islandActive.set(!islandActive())}
    />
  );
}

type PickedMode = Exclude<Mode, "free">;
const MODES: PickedMode[] = ["review", "organize", "analyze", "curate"];

/** The island's field: a follow-up once there is a turn. */
export function Island() {
  return <PromptField label={() => (lastTurn() ? t("lumilio.island.followUp") : t("lumilio.input.prompt"))} autoFocus />;
}

/**
 * The Agent's composer, in the island and the panel: `/` picks the turn's
 * mode, `@` mentions a person, album, pin, camera or lens (web/'s pickers and
 * mentionSources), shown as removable chips; Enter or Send asks, Stop stops.
 */
export function PromptField(props: { label: () => string; autoFocus?: boolean }) {
  const draft = signal("");
  const mode = signal<PickedMode | null>(null);
  const mentions = signal<Mention[]>([]);
  const sources = signal<MentionSource[] | null>(null);
  const picker = () => (draft().startsWith("/") ? "modes" : draft().startsWith("@") ? "mentions" : null);
  const needle = () => draft().slice(1).trim().toLowerCase();
  // web/'s useMentionCandidates: loaded once, the first time `@` opens. Pins
  // answer 404 while the Agent is off, which leaves that kind empty.
  const loadCandidates = () => {
    if (sources() !== null) return;
    sources.set([]);
    const list = <T,>(promise: Promise<{ data?: unknown }>, pick: (data: unknown) => T[]) => promise.then(({ data }) => (data ? pick(data) : []), () => [] as T[]);
    void Promise.all([
      list(api.GET("/api/v1/people", { params: { query: { limit: 200, offset: 0 } } } as never), (data) => (data as { people?: { person_id?: number; name?: string | null }[] }).people ?? []),
      list(api.GET("/api/v1/albums", { params: { query: { limit: 100 } } } as never), (data) => (data as { albums?: { album_id?: number; album_name?: string }[] }).albums ?? []),
      list(api.GET("/api/v1/agent/pins", {}), (data) => (data as { pin_id?: string; title?: string | null; summary?: string | null }[]) ?? []),
      api.GET("/api/v1/assets/filter-options").then(({ data }) => data, () => undefined),
    ]).then(([people, albums, pins, options]) =>
      sources.set(createMentionSources({ people, albums, pins, cameras: (options as { camera_models?: string[] } | undefined)?.camera_models ?? [], lenses: (options as { lenses?: string[] } | undefined)?.lenses ?? [] })),
    );
  };
  const candidates = () => (sources() ?? []).flatMap((source) => source.search(needle(), 20));
  const submit = () => {
    if (picker()) return;
    const text = draft();
    draft.set("");
    const scope = { mode: mode() ?? undefined, mentions: mentions() };
    mode.set(null);
    mentions.set([]);
    void send(text, scope);
  };
  const label = (value: PickedMode) => t(`lumilio.quickActions.${value}.label`);
  return (
    <View class="flex-1 gap-1">
      <View class="flex-row items-center gap-2">
        {mode() ? (
          <View class="flex-row items-center rounded-sm bg-accent-soft pl-1.5">
            <Text class="text-xs text-fg">{label(mode()!)}</Text>
            <IconButton size="sm" label={t("lumilio.mention.remove", { label: label(mode()!) })} icon={<Icon name="lucide/x" />} onPress={() => mode.set(null)} />
          </View>
        ) : null}
        {mentions().map((mention) => (
          <View class="flex-row items-center rounded-sm bg-bg-sunken pl-1.5">
            <Text class="text-xs text-fg">{mention.label}</Text>
            <IconButton size="sm" label={t("lumilio.mention.remove", { label: mention.label })} icon={<Icon name="lucide/x" />} onPress={() => mentions.set(mentions().filter((other) => other !== mention))} />
          </View>
        ))}
        <View class="flex-1">
          <Field
            label={props.label()}
            value={draft()}
            onChange={(value) => {
              draft.set(value);
              if (value.startsWith("@")) loadCandidates();
            }}
            onSubmit={submit}
            autoFocus={props.autoFocus}
          />
        </View>
        {generating() ? (
          <IconButton label={t("lumilio.input.stop")} icon={<Icon name="lucide/square" />} onPress={() => void stop()} />
        ) : (
          <IconButton label={t("lumilio.input.send")} icon={<Icon name="lucide/arrow-up" />} disabled={!draft().trim() || picker() !== null} onPress={submit} />
        )}
      </View>
      {picker() === "modes" ? (
        <View role="listbox" accessibilityLabel={t("lumilio.mention.quickActions")} class="rounded-md border border-border bg-bg-raised p-1">
          {MODES.filter((value) => !needle() || label(value).toLowerCase().includes(needle())).map((value) => (
            <View
              role="option"
              accessibilityLabel={`/${label(value)}`}
              onPress={() => {
                mode.set(value);
                draft.set("");
              }}
              class="rounded-sm px-2 py-1"
            >
              <Text class="text-sm text-fg">{`/${label(value)}`}</Text>
            </View>
          ))}
        </View>
      ) : picker() === "mentions" ? (
        <View role="listbox" accessibilityLabel={t("lumilio.mention.mention")} class="rounded-md border border-border bg-bg-raised p-1">
          {candidates().map((entity) => (
            <View
              role="option"
              accessibilityLabel={entity.label}
              onPress={() => {
                if (!mentions().some((mention) => mention.type === entity.type && mention.id === entity.id)) mentions.set([...mentions(), { type: entity.type, id: entity.id, label: entity.label }]);
                draft.set("");
              }}
              class="flex-row items-center gap-2 rounded-sm px-2 py-1"
            >
              <Text class="text-xs text-fg-subtle">{t(`lumilio.mention.${entity.type}`)}</Text>
              <Text class="text-sm text-fg">{entity.label}</Text>
            </View>
          ))}
          {sources() !== null && candidates().length === 0 ? <Text class="px-2 py-1 text-sm text-fg-muted">{t("lumilio.mention.noResults")}</Text> : null}
        </View>
      ) : null}
    </View>
  );
}

/**
 * The island's trace, under the top bar's row and inside its <header>: in
 * flow, so the bar grows to hold it (an overlay would sit under the page that
 * follows the bar).
 */
export function IslandTrace() {
  const settled = () => {
    const turn = lastTurn();
    return Boolean(turn) && !generating() && turn!.status !== "awaiting";
  };
  return (
    <>
      {islandActive() && lastTurn() ? (
        <View class="gap-2 border-t border-border px-6 py-3">
          {lastTurn()!.status === "awaiting" || generating() ? (
            <TurnView turn={lastTurn()!} />
          ) : islandExpanded() ? (
            <View class="gap-2">
              <TurnView turn={lastTurn()!} />
              <View class="flex-row gap-2">
                <Button size="sm" variant="ghost" label={t("lumilio.island.collapse")} onPress={() => islandExpanded.set(false)} />
                <Button
                  size="sm"
                  variant="ghost"
                  leadingIcon="lucide/panel-right"
                  label={t("lumilio.island.openInPanel")}
                  onPress={() => {
                    panelOpen.set(true);
                    islandActive.set(false);
                  }}
                />
              </View>
            </View>
          ) : settled() ? (
            <View class="flex-row items-center gap-2">
              <Text class="flex-1 text-sm text-fg-muted">{lastTurn()!.query}</Text>
              <Button size="sm" variant="ghost" label={t("lumilio.island.expand")} onPress={() => islandExpanded.set(true)} />
            </View>
          ) : null}
        </View>
      ) : null}
    </>
  );
}
