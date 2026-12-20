// web/'s Lumilio Agent widgets (modules/widgets): a result over an asset set,
// from a chat ref or a durable pin, drawn as one of four views — Cover (the
// first asset with dates, place, liked), Mosaic (nine tiles and "N more"),
// Stat (assets, images, videos, liked) and Timeline (the facet histogram).
// The card shows its title, count and mode, and a View switcher. In a chat
// turn it offers Pin (POST /agent/pins, then a link to the Pinboard); on the
// Pinboard the owner renames, changes the view or removes it.
import { Image, signal, Text, untracked, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Button, TextLink } from "lumilio-ui";
import { Select } from "lumilio-ui/controls";
import { assetUrls } from "../../../lib/assets";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { effectiveLanguage } from "../../../lib/preferences";
import { api } from "../../../lib/session";
import { agentNavigate } from "../store";
import { dateRangeLabel, fmt, typeCount, widgetDelta } from "./format";

type Facets = components["schemas"]["AgentRefFacetsDTO"];
export type WidgetSource = { kind: "ref"; refId: string; threadId: string } | { kind: "pin"; pinId: string };
type Meta = { count: number; mode: "live" | "frozen"; facets?: Facets; title?: string };
type AssetLite = { asset_id: string; original_filename?: string };

export const VIEWS = ["cover_card", "mosaic_card", "number_card", "spark_card"] as const;
const viewLabel = (type: string) =>
  type === "cover_card"
    ? t("lumilio.widgets.view.cover")
    : type === "mosaic_card"
      ? t("lumilio.widgets.view.mosaic")
      : type === "number_card"
        ? t("lumilio.widgets.view.number")
        : t("lumilio.widgets.view.spark");

function load(source: WidgetSource, limit: number) {
  const meta =
    source.kind === "ref"
      ? api.GET("/api/v1/agent/refs/{id}", { params: { path: { id: source.refId }, query: { thread_id: source.threadId } } } as never)
      : api.GET("/api/v1/agent/pins/{id}", { params: { path: { id: source.pinId } } } as never);
  const assets =
    source.kind === "ref"
      ? api.GET("/api/v1/agent/refs/{id}/assets", { params: { path: { id: source.refId }, query: { thread_id: source.threadId, limit } } } as never)
      : api.GET("/api/v1/agent/pins/{id}/assets", { params: { path: { id: source.pinId }, query: { limit } } } as never);
  return { meta, assets };
}

function Facts(props: { items: [string, string][] }) {
  return (
    <View class="flex-row flex-wrap gap-x-4 gap-y-1">
      {props.items
        .filter(([, value]) => value !== "")
        .map(([label, value]) => (
          <View class="gap-0">
            <Text class="text-xs text-fg-subtle">{label}</Text>
            <Text class="text-sm text-fg">{value}</Text>
          </View>
        ))}
    </View>
  );
}

export function WidgetCard(props: {
  source: WidgetSource;
  view: string;
  title?: string;
  /** Pins carry their own snapshot count and mode. */
  pinned?: { count: number; mode: "live" | "frozen" };
  onViewChange?: (view: string) => void;
  actions?: JSX.Element;
}) {
  const meta = signal<Meta | null>(null);
  const assets = signal<AssetLite[]>([]);
  const failed = signal(false);
  // Seeded once: a body read would track the parent's view and refetch.
  const view = signal(untracked(() => props.view));
  const fetch = () => {
    failed.set(false);
    const { meta: m, assets: a } = load(props.source, 9);
    void m.then(
      ({ data }) => (data ? meta.set(data as Meta) : failed.set(true)),
      () => failed.set(true),
    );
    void a.then(
      ({ data }) => assets.set(((data as { assets?: AssetLite[] } | undefined)?.assets ?? []) as AssetLite[]),
      () => null,
    );
  };
  fetch();
  const locale = () => effectiveLanguage();
  const data = () => {
    const m = meta();
    const mode = props.pinned?.mode ?? m?.mode ?? "live";
    const count = props.pinned?.count ?? m?.count ?? m?.facets?.count ?? 0;
    return { mode, count, liveCount: mode === "live" ? m?.facets?.count : undefined, facets: m?.facets };
  };
  const body = () => {
    const d = data();
    const f = d.facets;
    switch (view()) {
      case "cover_card":
        return (
          <View class="gap-2">
            <View class="h-40 overflow-hidden rounded-sm bg-bg-sunken">
              {assets()[0] ? (
                <Image src={assetUrls.thumbnail(assets()[0]!.asset_id, "medium")} accessibilityLabel={assets()[0]!.original_filename ?? ""} class="h-40 w-full" style={{ objectFit: "cover" }} />
              ) : null}
            </View>
            <Facts
              items={[
                [t("lumilio.widgets.fact.dates"), dateRangeLabel(f?.date_range)],
                [t("lumilio.widgets.fact.place"), f?.top_places?.[0]?.name ?? ""],
                [t("lumilio.widgets.fact.liked"), fmt(f?.liked_count ?? 0, locale())],
              ]}
            />
          </View>
        );
      case "mosaic_card":
        return (
          <View class="gap-1">
            <View class="flex-row flex-wrap gap-0.5">
              {assets()
                .slice(0, 9)
                .map((asset) => (
                  <View class="size-20 overflow-hidden bg-bg-sunken">
                    <Image src={assetUrls.thumbnail(asset.asset_id, "small")} accessibilityLabel={asset.original_filename ?? ""} class="size-20" style={{ objectFit: "cover" }} />
                  </View>
                ))}
            </View>
            {d.count > 9 ? <Text class="text-xs text-fg-subtle">{t("lumilio.widgets.mosaic.more", { value: fmt(d.count - 9, locale()) })}</Text> : null}
          </View>
        );
      case "number_card":
        return (
          <Facts
            items={[
              [t("lumilio.widgets.fact.assets"), `${fmt(d.count, locale())}${widgetDelta(d) > 0 ? ` ${tn("lumilio.widgets.stat.newDelta", widgetDelta(d))}` : ""}`],
              [t("lumilio.widgets.fact.images"), fmt(typeCount(f?.types, "image"), locale())],
              [t("lumilio.widgets.fact.videos"), fmt(typeCount(f?.types, "video"), locale())],
              [t("lumilio.widgets.fact.liked"), fmt(f?.liked_count ?? 0, locale())],
            ]}
          />
        );
      default: {
        const buckets = ((f as { histogram?: { bucket: string; count?: number }[] } | undefined)?.histogram ?? []) as { bucket: string; count?: number }[];
        if (buckets.length === 0) return <Text class="py-2 text-sm text-fg-muted">{t("lumilio.widgets.timeline.noData")}</Text>;
        const max = Math.max(1, ...buckets.map((b) => b.count ?? 0));
        return (
          <View class="gap-1">
            <View class="h-24 flex-row items-end gap-0.5 border-b border-border">
              {buckets.map((b) => (
                <View class="min-w-0 flex-1 bg-fg-subtle" style={{ height: `${Math.max(4, Math.round(((b.count ?? 0) / max) * 100))}%` }} />
              ))}
            </View>
            <View class="flex-row justify-between">
              <Text class="text-xs text-fg-subtle">{buckets[0]!.bucket}</Text>
              <Text class="text-xs text-fg-subtle">{buckets[buckets.length - 1]!.bucket}</Text>
            </View>
          </View>
        );
      }
    }
  };
  return (
    <View role="group" accessibilityLabel={props.title || t("lumilio.widgets.untitled")} class="w-80 gap-2 rounded-lg border border-border bg-bg-raised p-3">
      <View class="flex-row items-center gap-2">
        <View class="min-w-0 flex-1">
          <Text class="text-sm font-medium text-fg">{props.title || t("lumilio.widgets.untitled")}</Text>
          <View class="flex-row items-baseline gap-2">
            <Text class="tabular-nums text-xs text-fg-subtle">{fmt(data().count, locale())}</Text>
            <Text class="text-xs text-fg-subtle">{data().mode === "live" ? t("lumilio.widgets.live") : t("lumilio.widgets.frozen")}</Text>
          </View>
        </View>
        <View class="w-28">
          <Select
            label={t("lumilio.widgets.view.switcher")}
            value={view()}
            onChange={(next) => {
              if (!next || next === view()) return;
              view.set(next);
              props.onViewChange?.(next);
            }}
            options={VIEWS.map((type) => ({ value: type, title: viewLabel(type) }))}
          />
        </View>
      </View>
      {failed() ? (
        <View class="flex-row items-center gap-2">
          <Text class="flex-1 text-sm text-fg-muted">{t("lumilio.widgets.state.error")}</Text>
          <Button size="sm" label={t("lumilio.widgets.state.retry")} onPress={fetch} />
        </View>
      ) : meta() === null ? (
        <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
      ) : data().count === 0 ? (
        <Text class="text-sm text-fg-muted">{t("lumilio.widgets.state.empty")}</Text>
      ) : (
        body()
      )}
      {props.actions}
    </View>
  );
}

/** Pins a chat result (POST /agent/pins); once pinned, a link to the Pinboard. */
export function PinButton(props: { refId: string; threadId: string; title?: string; widget: () => string; navigate: (path: string) => void }) {
  const pinned = signal(false);
  const busy = signal(false);
  const failure = signal("");
  async function pin() {
    busy.set(true);
    failure.set("");
    try {
      const { error, response } = await api.POST("/api/v1/agent/pins", { body: { ref_id: props.refId, thread_id: props.threadId, title: props.title ?? "", widget: props.widget() } } as never);
      if (!response.ok) throw error;
      pinned.set(true);
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("lumilio.widgets.pinFailed")));
    } finally {
      busy.set(false);
    }
  }
  // Chosen in JSX: the component body runs once (ARCHITECTURE).
  return (
    <View>
      {pinned() ? (
        <View class="flex-row items-center gap-2">
          <Text class="text-xs text-fg-muted">{t("lumilio.widgets.pinned")}</Text>
          <TextLink label={t("shell.nav.pinboard")} size="xs" onPress={() => props.navigate("/collections/pinboard")} />
        </View>
      ) : (
        <View class="flex-row items-center gap-2">
          {failure() ? (
            <Text role="alert" class="text-xs text-danger">
              {failure()}
            </Text>
          ) : null}
          <Button size="sm" variant="ghost" leadingIcon="lucide/pin" label={t("lumilio.widgets.pin")} disabled={busy()} onPress={() => void pin()} />
        </View>
      )}
    </View>
  );
}

/** A result in a chat turn: the card in the widget's view, with Pin. */
export function ChatWidget(props: { refId: string; threadId: string; widget: string; title?: string }) {
  const view = signal(untracked(() => ((VIEWS as readonly string[]).includes(props.widget) ? props.widget : "mosaic_card")));
  return (
    <WidgetCard
      source={{ kind: "ref", refId: props.refId, threadId: props.threadId }}
      view={view()}
      title={props.title}
      onViewChange={view.set}
      actions={<PinButton refId={props.refId} threadId={props.threadId} title={props.title} widget={view} navigate={agentNavigate} />}
    />
  );
}
