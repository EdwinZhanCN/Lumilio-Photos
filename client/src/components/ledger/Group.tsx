// A Ledger group and its rows (mirrors web/src/components/ledger/Group.tsx):
// a hairline-bordered list of rows, 10 px radius, no shadow, no zebra striping.
//
// web/'s rows share one CSS grid (`minmax(0, 1fr)`, the columns, then two
// `auto` tracks for the state badge and the action) through `subgrid`, so a
// cell sits at the same x in every row whatever its siblings hold. nsh 0.10
// lays out grids but has neither `subgrid` nor `display: contents`, so the
// group keeps the tracks itself: every row measures what it puts in an `auto`
// track (the state, the action, a column without a width) and the group gives
// each track the widest, to the header and to every row. Measuring happens in
// `onLayout` listeners only; a settled group does no work.
import { cleanup, computed, context, signal, Text, View, type Accessor, type Signal } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Icon, IconButton, LabelText, Link, type IconName } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Menu, type MenuEntry } from "lumilio-ui/overlays";
import { LedgerWidthContext } from "../page/LedgerPage";

export interface GroupColumn {
  /** The column head, in `label` type. */
  label: string;
  /** Numerals are right-aligned. Default `left`. */
  align?: "left" | "right";
  /** Fixed width in px; without it the column fits its widest cell, as web/'s `auto` track. */
  width?: number;
}

/** The trailing `auto` tracks every row shares, after the columns. */
const STATE = "state";
const ACTION = "action";
const columnTrack = (index: number) => `column-${index}`;

/**
 * The widths of a group's `auto` tracks. Rows add what they measure; the
 * group reads the widest of each. Rows join and leave as plain map changes
 * (no signal is written in a component body), and `version` is bumped from
 * listeners so the widest is read again.
 */
class Tracks {
  private readonly owners = new Map<number, Map<string, Accessor<number>>>();
  private readonly version = signal(0);
  private next = 0;

  /**
   * A new owner (a row, the header) and its measuring signals, one per track.
   * While `shown` is false the owner adds nothing to that track (a row whose
   * badge went away gives its width back without measuring anything).
   */
  join(): { id: number; measure: (track: string, shown?: Accessor<boolean>) => Signal<number> } {
    const id = this.next++;
    const tracks = new Map<string, Accessor<number>>();
    this.owners.set(id, tracks);
    const signals = new Map<string, Signal<number>>();
    return {
      id,
      measure: (track, shown) => {
        let width = signals.get(track);
        if (!width) {
          const measured = signal(0);
          width = measured;
          signals.set(track, measured);
          tracks.set(track, shown ? computed(() => (shown() ? measured() : 0)) : measured);
        }
        return width;
      },
    };
  }

  /** What an owner shows in `track` now measures `width` (an `onLayout` listener). */
  report(width: Signal<number>, next: number) {
    const rounded = Math.ceil(next);
    if (width() === rounded) return;
    width.set(rounded);
    this.version.update((v) => v + 1);
  }

  /** The owner left the group: its widths no longer count. */
  leave(id: number) {
    if (!this.owners.delete(id)) return;
    // Outside the unmount's own update: a cleanup must not write a signal.
    void Promise.resolve().then(() => this.version.update((v) => v + 1));
  }

  readonly widths = computed(() => {
    this.version();
    const widest: Record<string, number> = {};
    for (const tracks of this.owners.values()) {
      for (const [track, width] of tracks) widest[track] = Math.max(widest[track] ?? 0, width());
    }
    return widest;
  });

  width(track: string): number {
    return this.widths()[track] ?? 0;
  }
}

interface GroupContextValue {
  columns: GroupColumn[];
  narrow: boolean;
}

const GroupContext = context<Accessor<GroupContextValue>>(() => ({ columns: [], narrow: false }));
const TracksContext = context<Tracks | null>(null);

/** The width a column's cells take: its own, or its `auto` track's. */
function columnWidth(tracks: Tracks | null, column: GroupColumn, index: number): number | undefined {
  if (column.width) return column.width;
  return tracks ? tracks.width(columnTrack(index)) : undefined;
}

/**
 * A view that reports its own width to an `auto` track. It does not shrink,
 * so what it measures is what it holds, not the track it sits in.
 */
function Measured(props: { tracks: Tracks | null; width: Signal<number> | null; class?: string; children?: JSX.Element }) {
  return (
    <View
      class={`shrink-0 flex-row items-center ${props.class ?? ""}`}
      onLayout={(e) => {
        if (props.tracks && props.width) props.tracks.report(props.width, e.bounds.size.width);
      }}
    >
      {props.children}
    </View>
  );
}

export interface GroupProps {
  /**
   * The facts every row has, one column each. Cells sit at the same position in
   * every row, and the group gains a header row as soon as it has two.
   */
  columns?: GroupColumn[];
  /** Head of the name column; shown with the header row. */
  nameLabel?: string;
  /** Content above the rows inside the outline (a Storage Location's path and capacity). */
  lead?: JSX.Element;
  children?: JSX.Element;
  label?: string;
  /**
   * The least width the name column takes beside the cells. A group too
   * narrow to give it that and its cells their widths stacks its rows, as on
   * a narrow page, so a name is never cut to a letter or two.
   */
  nameMinWidth?: number;
  testID?: string;
}

/** What a wide row takes besides its tracks: its padding (`px-3.5`) and the outline. */
const ROW_INSET = 2 * 14 + 2;
/** The gap between a wide row's tracks (`gap-4`). */
const TRACK_GAP = 16;

export function Group(props: GroupProps) {
  const pageWidth = LedgerWidthContext();
  const columns = computed(() => props.columns ?? []);
  const tabular = computed(() => columns().length > 0);
  const tracks = new Tracks();
  // The header's labels belong to their columns' tracks too (web/'s header row
  // is part of the grid), so a long head widens its column.
  const header = tracks.join();
  cleanup(() => tracks.leave(header.id));
  // The group's own width, from its `onLayout` listener.
  const ownWidth = signal(0);
  // Whether a wide row gives the name column its least width: the name, every
  // cell, the state and action tracks and the gaps between them.
  const fits = computed(() => {
    const least = props.nameMinWidth;
    if (least === undefined || ownWidth() === 0 || !tabular()) return true;
    const cells = columns().reduce((sum, column, index) => sum + (columnWidth(tracks, column, index) ?? 0), 0);
    const trailing = tracks.width(STATE) + tracks.width(ACTION);
    return ownWidth() >= least + cells + trailing + TRACK_GAP * (columns().length + 2) + ROW_INSET;
  });
  const narrow = computed(() => pageWidth() < 600 || !fits());
  const ctx = computed<GroupContextValue>(() => ({ columns: columns(), narrow: narrow() }));

  return (
    <GroupContext.Provider value={ctx}>
      <TracksContext.Provider value={tracks}>
        <View testID={props.testID ?? "ledger-group"} class="overflow-hidden rounded-lg border border-border bg-bg" onLayout={(e) => ownWidth.set(e.bounds.size.width)}>
          <If when={Boolean(props.lead)}>
            <View class="border-b border-border bg-bg-sunken px-3.5 py-3">{props.lead}</View>
          </If>
          <View role={tabular() ? "table" : "list"} accessibilityLabel={props.label}>
            <If when={columns().length >= 2 && !narrow()}>
              <View role="row" testID="ledger-group-header" class="flex-row items-center gap-4 border-b border-border bg-bg-sunken px-3.5 py-2">
                <View role="columnheader" class="min-w-0 flex-1">
                  <LabelText class="truncate">{props.nameLabel ?? ""}</LabelText>
                </View>
                <Each of={columns()} key={(col) => col.label}>
                  {(col, index) => (
                    <View
                      role="columnheader"
                      testID={`ledger-group-head-${index()}`}
                      class={`shrink-0 flex-row ${col().align === "right" ? "justify-end" : ""}`}
                      style={{ width: columnWidth(tracks, col(), index()) }}
                    >
                      <If
                        when={col().width}
                        else={
                          <Measured tracks={tracks} width={header.measure(columnTrack(index()))}>
                            <LabelText>{col().label}</LabelText>
                          </Measured>
                        }
                      >
                        <LabelText class={`truncate ${col().align === "right" ? "text-right" : ""}`}>{col().label}</LabelText>
                      </If>
                    </View>
                  )}
                </Each>
                {/* web/'s two empty heads over the state and action tracks. */}
                <View role="columnheader" testID="ledger-group-head-state" class="shrink-0" style={{ width: tracks.width(STATE) }} />
                <View role="columnheader" testID="ledger-group-head-action" class="shrink-0" style={{ width: tracks.width(ACTION) }} />
              </View>
            </If>
            {/* Every row draws its bottom hairline; the outline hides the last one. */}
            <View style={{ marginBottom: -1 }}>{props.children}</View>
          </View>
        </View>
      </TracksContext.Provider>
    </GroupContext.Provider>
  );
}

export interface RowProps {
  /** The thing's name, in `body-strong`. */
  name: string;
  /** The name is a sentence (an Activity entry): it wraps instead of truncating, in body weight. */
  sentence?: boolean;
  /** A note in the name's place (a branch that is loading, empty or failed): `muted` or `danger`, in body weight. */
  nameTone?: "muted" | "danger";
  /** One static sentence that says what the thing is. */
  description?: string;
  /** A technical string (path, host) under the name, in monospace. */
  mono?: string;
  /** A tier-one icon, when the row is one of the product's nouns. */
  icon?: IconName;
  /** Anything else in the leading slot (a status icon, an avatar, a disclosure). */
  leading?: JSX.Element;
  /** One cell per `Group` column, in order. `null`/`undefined` draws a dash. */
  cells?: Array<JSX.Element | string | number | null | undefined>;
  /** A `Badge`, only when the state is not normal. */
  state?: JSX.Element | null;
  /** At most one visible action. */
  action?: JSX.Element | null;
  /** Overflow menu entries; destructive last, with separatorBefore. */
  menu?: MenuEntry[];
  onMenuSelect?: (id: string) => void;
  /** Accessible name of the overflow menu; defaults to "More actions". */
  menuLabel?: string;
  /**
   * Makes the row a link to its thing (web/'s `to`): the name names a link
   * that covers the row, under its leading slot and action, which stay
   * pressable (a folder's disclosure, a row's menu).
   */
  onPress?: () => void;
  testID?: string;
}

export function Row(props: RowProps) {
  const ctx = GroupContext();
  const tracks = TracksContext();
  const columns = computed(() => ctx().columns);
  const narrow = computed(() => ctx().narrow);
  const tabular = computed(() => columns().length > 0);
  const hasState = computed(() => Boolean(props.state));
  const hasAction = computed(() => Boolean(props.action || (props.menu && props.menu.length > 0)));
  const linked = computed(() => Boolean(props.onPress));

  const own = tracks?.join() ?? null;
  if (tracks && own) cleanup(() => tracks.leave(own.id));
  const measure = (track: string, shown?: Accessor<boolean>) => (own ? own.measure(track, shown) : null);
  const stateWidth = measure(STATE, hasState);
  const actionWidth = measure(ACTION, hasAction);
  const width = (track: string) => (tracks ? tracks.width(track) : undefined);

  // Over a row link, only the leading slot and the action take presses; the
  // rest lets them through to the link beneath.
  const passThrough = () => (linked() ? { pointerEvents: "none" as const } : undefined);
  const interactive = () => (linked() ? { pointerEvents: "auto" as const } : undefined);
  const container = () => (linked() ? { pointerEvents: "box-none" as const } : undefined);

  const nameBlock = () => (
    <View class="min-w-0 flex-1 flex-row items-center gap-3">
      <If when={Boolean(props.icon)} else={<View style={interactive()}>{props.leading ?? null}</View>}>
        <View class="shrink-0 text-fg-muted">
          <Icon name={props.icon!} size={16} />
        </View>
      </If>
      <View class="min-w-0 flex-1 gap-0.5">
        <Text
          class={`text-sm ${props.nameTone === "danger" ? "text-danger" : props.nameTone === "muted" ? "text-fg-muted" : "text-fg"} ${props.sentence || props.nameTone ? "" : "truncate font-medium"}`}
        >
          {props.name}
        </Text>
        <If when={Boolean(props.mono)}>
          <Text class="truncate font-mono text-xs text-fg-muted">{props.mono!}</Text>
        </If>
        <If when={Boolean(props.description)}>
          <Text class="text-xs text-fg-muted">{props.description!}</Text>
        </If>
      </View>
    </View>
  );

  const renderCell = (cell: JSX.Element | string | number | null | undefined) => {
    if (cell === null || cell === undefined) return <Text class="text-sm text-fg-faint">—</Text>;
    if (typeof cell === "string" || typeof cell === "number") {
      return <Text class="tabular-nums text-sm text-fg-muted">{String(cell)}</Text>;
    }
    return cell;
  };

  const trailing = () => (
    <>
      {props.action ?? null}
      <If when={Boolean(props.menu && props.menu.length > 0)}>
        <Menu
          items={props.menu ?? []}
          onSelect={(id) => props.onMenuSelect?.(id)}
          trigger={<IconButton label={props.menuLabel ?? t("common.moreActions")} icon={<Icon name="lucide/ellipsis" size={16} />} size="sm" onPress={() => {}} />}
        />
      </If>
    </>
  );

  // The tracks of a wide group: cells at their columns' x, then the state and
  // action tracks, present in every row so every row keeps the group's grid.
  const wide = () => (
    <View class="min-w-0 flex-1 flex-row items-center gap-4" style={container()}>
      <View role={tabular() ? "cell" : undefined} class="min-w-0 flex-1" style={passThrough()}>
        {nameBlock()}
      </View>
      <Each of={columns()} key={(col) => col.label}>
        {(col, index) => (
          <View
            role="cell"
            testID={props.testID ? `${props.testID}-cell-${index()}` : undefined}
            class={`shrink-0 flex-row items-center ${col().align === "right" ? "justify-end" : ""}`}
            style={{ width: col().width ?? width(columnTrack(index())), ...passThrough() }}
          >
            <If
              when={col().width}
              else={
                <Measured tracks={tracks} width={measure(columnTrack(index()))}>
                  {renderCell((props.cells ?? [])[index()])}
                </Measured>
              }
            >
              {renderCell((props.cells ?? [])[index()])}
            </If>
          </View>
        )}
      </Each>
      <View role={tabular() ? "cell" : undefined} testID={props.testID ? `${props.testID}-state` : undefined} class="shrink-0 flex-row items-center" style={{ width: width(STATE), ...passThrough() }}>
        <If when={hasState()}>
          <Measured tracks={tracks} width={stateWidth}>
            {props.state}
          </Measured>
        </If>
      </View>
      <View role={tabular() ? "cell" : undefined} class="shrink-0 flex-row items-center justify-end" style={{ width: width(ACTION), ...interactive() }}>
        <If when={hasAction()}>
          <Measured tracks={tracks} width={actionWidth} class="gap-1.5">
            {trailing()}
          </Measured>
        </If>
      </View>
    </View>
  );

  // A narrow Ledger stacks a row (web/'s Row below `sm`): the name and its
  // sentence take the width, the cells, state and action go under them.
  const stacked = () => (
    <View class="min-w-0 flex-1 gap-2" style={container()}>
      <View role={tabular() ? "cell" : undefined} style={passThrough()}>
        {nameBlock()}
      </View>
      <If when={tabular()}>
        <View class="gap-1" style={passThrough()}>
          <Each of={columns()} key={(col) => col.label}>
            {(col, index) => (
              <View role="cell" class="flex-row items-baseline gap-2">
                <Text class="w-24 shrink-0 text-xs text-fg-subtle">{col().label}</Text>
                {renderCell((props.cells ?? [])[index()])}
              </View>
            )}
          </Each>
        </View>
      </If>
      <If when={hasState()}>
        <View class="flex-row items-center justify-end" style={passThrough()}>
          {props.state}
        </View>
      </If>
      <If when={hasAction()}>
        <View class="flex-row flex-wrap items-center justify-end gap-1.5" style={interactive()}>
          {trailing()}
        </View>
      </If>
    </View>
  );

  return (
    <View testID={props.testID} role={tabular() ? "row" : undefined} web={tabular() ? undefined : { element: "li" }} class="relative min-h-11 flex-row items-center border-b border-border px-3.5 py-2">
      <If when={linked()}>
        {/* web/'s row link: the name's link stretched over the row. */}
        <Link label={props.name} onPress={() => props.onPress?.()} feedback="none" class={`absolute inset-0 ${motion.colors} hover:bg-hover active:bg-active`} />
      </If>
      <If when={narrow()} else={wide()}>
        {stacked()}
      </If>
    </View>
  );
}

/**
 * A hairline-bordered list of free-form items (a queue's error samples): the
 * Group's outline and dividers for content that is not a row of facts.
 */
export function HairlineList(props: { label?: string; children?: JSX.Element }) {
  return (
    <View web={{ element: "ul" }} accessibilityLabel={props.label} class="overflow-hidden rounded-lg border border-border">
      {/* Every item draws its bottom hairline; the outline hides the last one. */}
      <View style={{ marginBottom: -1 }}>{props.children}</View>
    </View>
  );
}

export function HairlineItem(props: { children?: JSX.Element }) {
  return (
    <View web={{ element: "li" }} class="gap-1.5 border-b border-border px-3.5 py-3">
      {props.children}
    </View>
  );
}
