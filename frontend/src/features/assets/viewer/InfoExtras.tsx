// The info panel's remaining parts from web/ (PhotoInfoView and
// FullScreenBasicInfo): the place a photo was taken (the location cluster at
// its geohash, as web/'s useAssetLocationCluster), the OCR text the Server
// stored (with its region count and Copy), and View EXIF (the original's raw
// EXIF in a dialog, web/'s ExifDataDisplay), and the BioCLIP field guide with
// its species references. Each is mounted per asset.
import { Clipboard, Scroll, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, IconButton, Spinner } from "lumilio-ui";
import { Dialog, Popover } from "lumilio-ui/overlays";
import { openExternal } from "../../../platform/download";
import { formatSpeciesScore, getSpeciesScorePercent, normalizeSpeciesPredictions, parseSpeciesPrediction, TAXONOMY_RANKS, type ParsedSpeciesPrediction, type TaxonomyRank } from "./fieldGuide";
import { encodeGeohash } from "../../../lib/geohash";
import { tn } from "../../../lib/i18n";
import { effectiveLanguage } from "../../../lib/preferences";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";

/** The place name: the cluster's label, or its city, region and country. */
export function PlaceName(props: { latitude: number; longitude: number }) {
  const name = signal<string | null | undefined>(undefined);
  const geohash = encodeGeohash(props.latitude, props.longitude, 7);
  if (geohash)
    void api.GET("/api/v1/locations/clusters", { params: { query: { geohash, limit: 1 } } } as never).then(
      ({ data }) => {
        const cluster = (data as { clusters?: { label?: string; city?: string; region?: string; country?: string }[] } | undefined)?.clusters?.[0];
        name.set(cluster?.label || [cluster?.city, cluster?.region, cluster?.country].filter(Boolean).join(", ") || null);
      },
      () => name.set(null),
    );
  else name.set(null);
  // Chosen in JSX: a component body runs once.
  return <View>{name() === undefined ? (
    <View class="flex-row items-center gap-2">
      <Spinner size={14} label={t("assets.basicInfo.loadingLocation")} />
      <Text class="text-xs text-on-media-muted">{t("assets.basicInfo.loadingLocation")}</Text>
    </View>
  ) : (
    <Text class="text-sm text-on-media">{name() || "—"}</Text>)}</View>;
}

type OCR = { text_items?: { text_content?: string }[]; total_count?: number };

/** web/'s OCRTextSection: the stored OCR text of a photo, with Copy. */
export function OCRSection(props: { assetId: string }) {
  const result = signal<OCR | null | undefined>(undefined);
  const failed = signal(false);
  const copied = signal(false);
  const load = () => {
    failed.set(false);
    result.set(undefined);
    void api
      .GET("/api/v1/assets/{id}", { params: { path: { id: props.assetId }, query: { include_thumbnails: false, include_tags: false, include_albums: false, include_species: false, include_ocr: true, include_faces: false } } } as never)
      .then(({ data }) => (data ? result.set((data as { ocr_result?: OCR }).ocr_result ?? null) : failed.set(true)), () => failed.set(true));
  };
  load();
  const lines = () => (result()?.text_items ?? []).map((item) => item.text_content ?? "").filter((line) => line.trim().length > 0);
  async function copy() {
    try {
      await Clipboard.writeText(lines().join("\n"));
      copied.set(true);
    } catch {
      toast(t("common.copyFailed"), { tone: "danger" });
    }
  }
  return (
    <View role="group" accessibilityLabel={t("assets.ocr.title")} class="gap-2">
      <View class="flex-row items-center gap-2">
        <Text class="flex-1 text-xs font-medium text-on-media-muted">{t("assets.ocr.title")}</Text>
        {lines().length > 0 ? <Button size="sm" variant="ghost" label={copied() ? t("common.copied") : t("common.copy")} onPress={() => void copy()} /> : null}
      </View>
      {failed() ? (
        <View class="flex-row items-center gap-2">
          <Text class="flex-1 text-sm text-on-media-muted">{t("assets.ocr.loadFailed")}</Text>
          <Button size="sm" label={t("common.retry")} onPress={load} />
        </View>
      ) : result() === undefined ? (
        <Spinner size={14} label={t("assets.ocr.loading")} />
      ) : result() === null ? (
        <Text class="text-sm text-on-media-muted">{t("assets.ocr.unavailable")}</Text>
      ) : lines().length === 0 ? (
        <Text class="text-sm text-on-media-muted">{t("assets.ocr.empty")}</Text>
      ) : (
        <View class="gap-1">
          <Text class="text-xs text-on-media-muted">{tn("assets.ocr.regions", result()!.total_count ?? lines().length)}</Text>
          <View selectable class="gap-0.5">
            {lines().map((line) => (
              <Text class="text-sm text-on-media">{line}</Text>
            ))}
          </View>
        </View>
      )}
    </View>
  );
}

// web/'s ExifDataDisplay helpers (copied): which fields show, and how a value reads.
const EXCLUDED = ["success", "error", "exitcode", "sourcefile", "directory"];
export function exifEntries(raw: unknown): [string, unknown][] {
  if (!raw || (Array.isArray(raw) && raw.length === 0)) return [];
  let data: Record<string, unknown> = {};
  if (Array.isArray(raw)) data = (raw[0] as Record<string, unknown>) ?? {};
  else if (typeof raw === "object") {
    const object = raw as Record<string, unknown>;
    if ("data" in object && object.data) {
      const parsed = typeof object.data === "string" ? JSON.parse(object.data) : object.data;
      data = Array.isArray(parsed) && parsed.length > 0 ? parsed[0] : parsed;
    } else data = object;
  }
  if (typeof data !== "object" || data === null) return [];
  return Object.entries(data)
    .filter(([key]) => !EXCLUDED.some((excluded) => key.toLowerCase().includes(excluded)))
    .sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
}
export function exifValue(key: string, value: unknown): string {
  if (value === null || value === undefined || (typeof value === "string" && value.trim() === "")) return "—";
  if (key.toLowerCase().includes("date") && typeof value !== "object" && !Number.isNaN(new Date(value as string).getTime())) return new Date(value as string).toLocaleString(effectiveLanguage());
  if (key.toLowerCase().includes("exposuretime") && typeof value === "number" && value > 0 && value < 1) return `1/${Math.round(1 / value)}`;
  if (typeof value === "number") return Number.isInteger(value) ? String(value) : value.toFixed(2);
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

/** View EXIF: reads the original's EXIF and shows its fields. */
export function ExifButton(props: { assetId: string }) {
  const open = signal(false);
  const busy = signal(false);
  const entries = signal<[string, unknown][]>([]);
  async function view() {
    busy.set(true);
    try {
      const { data, error } = await api.GET("/api/v1/assets/{id}/exif", { params: { path: { id: props.assetId } } } as never);
      if (!data) throw error;
      entries.set(exifEntries((data as { exif_raw?: unknown }).exif_raw));
      open.set(true);
    } catch {
      toast(t("assets.basicInfo.errors.extractFailed", { message: t("home.errors.unknown") }), { tone: "danger" });
    } finally {
      busy.set(false);
    }
  }
  return (
    <View>
      <Button label={busy() ? t("assets.basicInfo.extracting") : t("assets.basicInfo.viewExif")} disabled={busy()} onPress={() => void view()} />
      <Dialog open={open()} title={t("studio.exif.title")} description={tn("studio.exif.fieldsCount", entries().length)} onClose={() => open.set(false)} footer={<Button variant="ghost" label={t("common.close")} onPress={() => open.set(false)} />}>
        {entries().length === 0 ? (
          <Text class="text-sm text-fg-muted">{t("studio.exif.empty")}</Text>
        ) : (
          <Scroll style={{ maxHeight: 384 }}>
          <View web={{ element: "ul" }} accessibilityLabel={t("studio.exif.title")}>
            {entries().map(([key, value]) => (
              <View web={{ element: "li" }} class="flex-row gap-3 border-t border-border py-1">
                <Text class="w-40 text-xs text-fg-muted">{key}</Text>
                <View selectable class="min-w-0 flex-1">
                  <Text class="text-xs text-fg">{exifValue(key, value)}</Text>
                </View>
              </View>
            ))}
          </View>
          </Scroll>
        )}
      </Dialog>
    </View>
  );
}

/**
 * web/'s AssetFieldGuide: BioCLIP's best three species with their scores and
 * the first one's taxonomy; each opens its reference (iNaturalist and
 * Wikipedia, fetched when opened). Shown only while there is something to say.
 */
export function FieldGuide(props: { assetId: string }) {
  const predictions = signal<ParsedSpeciesPrediction[] | null>(null);
  const failed = signal(false);
  void api
    .GET("/api/v1/assets/{id}", { params: { path: { id: props.assetId }, query: { include_thumbnails: false, include_tags: false, include_albums: false, include_species: true, include_ocr: false, include_faces: false } } } as never)
    .then(
      ({ data }) => {
        if (!data) return failed.set(true);
        const raw = normalizeSpeciesPredictions((data as { species_predictions?: unknown }).species_predictions);
        predictions.set(raw.map(parseSpeciesPrediction).filter((item): item is ParsedSpeciesPrediction => Boolean(item)).slice(0, 3));
      },
      () => failed.set(true),
    );
  const rank = (name: TaxonomyRank) => (t as unknown as (key: string) => string)(`assets.photos.fullscreen.fieldGuide.ranks.${name}`);
  // Chosen in JSX: a component body runs once.
  return <View>{!failed() && predictions() !== null && predictions()!.length === 0 ? null : (
    <View role="group" accessibilityLabel={t("assets.photos.fullscreen.fieldGuide.topLabels")} class="gap-2">
      <View class="flex-row items-center gap-2">
        <Text class="flex-1 text-xs font-medium text-on-media-muted">{t("assets.photos.fullscreen.fieldGuide.topLabels")}</Text>
        <Text class="text-xs text-on-media-muted">
          {predictions() === null && !failed() ? t("assets.photos.fullscreen.fieldGuide.loading") : failed() ? t("assets.photos.fullscreen.fieldGuide.loadError") : tn("assets.photos.fullscreen.fieldGuide.predictionsCount", predictions()!.length)}
        </Text>
      </View>
      {predictions() && predictions()!.length > 0 ? (
        <View class="gap-3">
          <View web={{ element: "ol" }} class="gap-3">
            {predictions()!.map((prediction) => (
              <View web={{ element: "li" }} class="gap-1">
                <View class="flex-row items-start gap-3">
                  <View class="min-w-0 flex-1">
                    <View class="flex-row items-center gap-1">
                      <Text class="text-sm font-medium text-on-media">{prediction.displayName}</Text>
                      <SpeciesReference prediction={prediction} />
                    </View>
                    {prediction.scientificName !== prediction.displayName ? <Text class="text-xs italic text-on-media-muted">{prediction.scientificName}</Text> : null}
                  </View>
                  <Text class="text-sm font-medium text-on-media">{formatSpeciesScore(prediction.score)}</Text>
                </View>
                <View class="h-1 rounded-full bg-on-media-border">
                  <View class="h-full rounded-full bg-on-media-muted" style={{ width: `${getSpeciesScorePercent(prediction.score)}%` }} />
                </View>
              </View>
            ))}
          </View>
          <View class="gap-1">
            {TAXONOMY_RANKS.map((name) => (
              <View class="flex-row gap-3">
                <Text class="w-24 text-xs text-on-media-muted">{rank(name)}</Text>
                <Text class="text-xs text-on-media">{predictions()![0]!.taxonomy[name] ?? "—"}</Text>
              </View>
            ))}
          </View>
        </View>
      ) : null}
    </View>)}</View>;
}

type SpeciesReferenceDTO = { common_name?: string; scientific_name?: string; wikipedia_summary?: string; wikipedia_url?: string; reference_url?: string; image_url?: string; image_license?: string; image_attribution?: string };

/** web/'s SpeciesReferenceTrigger: the reference, fetched when opened. */
function SpeciesReference(props: { prediction: ParsedSpeciesPrediction }) {
  const open = signal(false);
  const reference = signal<SpeciesReferenceDTO | null | undefined>(undefined);
  const load = () => {
    if (reference() !== undefined) return;
    reference.set(undefined);
    void api
      .GET("/api/v1/species/reference", { params: { query: { scientific_name: props.prediction.scientificName, common_name: props.prediction.commonName ?? props.prediction.displayName, locale: effectiveLanguage() } } } as never)
      .then(({ data }) => reference.set((data as SpeciesReferenceDTO | undefined) ?? null), () => reference.set(null));
  };
  return (
    <Popover
      open={open()}
      onOpenChange={(next) => {
        open.set(next);
        if (next) load();
      }}
      trigger={<IconButton size="sm" label={t("assets.photos.fullscreen.fieldGuide.reference")} icon={<Icon name="lucide/info" />} onPress={() => undefined} />}
    >
      <View class="w-72 gap-2">
        <Text class="text-xs font-medium text-fg-muted">{`${t("assets.photos.fullscreen.fieldGuide.reference")} · ${t("assets.photos.fullscreen.fieldGuide.fromINaturalist")}`}</Text>
        {reference() === undefined ? (
          <Spinner size={14} label={t("common.loading")} />
        ) : reference() === null ? (
          <Text class="text-sm text-fg-muted">{t("assets.photos.fullscreen.fieldGuide.referenceError")}</Text>
        ) : (
          <View class="gap-1">
            <Text class="text-sm font-medium text-fg">{reference()!.common_name ?? props.prediction.displayName}</Text>
            {reference()!.scientific_name ? <Text class="text-xs italic text-fg-muted">{reference()!.scientific_name}</Text> : null}
            {reference()!.wikipedia_summary ? <Text class="text-xs text-fg">{reference()!.wikipedia_summary}</Text> : null}
            <View class="flex-row flex-wrap gap-2">
              {reference()!.reference_url ? <Button size="sm" variant="ghost" label={t("assets.photos.fullscreen.fieldGuide.openINaturalist")} onPress={() => void openExternal(reference()!.reference_url!)} /> : null}
              {reference()!.wikipedia_url ? <Button size="sm" variant="ghost" label={t("assets.photos.fullscreen.fieldGuide.openWikipedia")} onPress={() => void openExternal(reference()!.wikipedia_url!)} /> : null}
            </View>
          </View>
        )}
      </View>
    </Popover>
  );
}
