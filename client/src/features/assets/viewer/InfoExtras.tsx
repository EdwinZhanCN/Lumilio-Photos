// The info panel's parts from web/ (InfoParts, PhotoInfoView,
// OCRTextSection, ExifDataDisplay, AssetFieldGuide and
// SpeciesReferenceTrigger): a section with its archive label, the place a
// photo was taken (the location cluster at its geohash, as web/'s
// useAssetLocationCluster), the OCR text the Server stored (its region count
// and Copy beside the label), View EXIF (the original's raw EXIF in a dialog,
// with its JSON download), and the BioCLIP field guide with its species
// references. Each is mounted per asset. The viewer is always dark, so the
// parts take the media roles where web/ scopes its dark theme.
import { Clipboard, Image, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Icon, IconButton, LabelText, Skeleton, Spinner, TextLink } from "lumilio-ui";
import { Dialog, Popover } from "lumilio-ui/overlays";
import { DefinitionList } from "../../../components/ledger";
import { downloadText, openExternal } from "../../../platform/download";
import { formatSpeciesScore, getSpeciesScorePercent, normalizeSpeciesPredictions, parseSpeciesPrediction, TAXONOMY_RANKS, type ParsedSpeciesPrediction, type TaxonomyRank } from "./fieldGuide";
import { encodeGeohash } from "../../../lib/geohash";
import { tn } from "../../../lib/i18n";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";

/** web/'s InfoSection: a block of the info panel under an archive label, with a quiet fact or control at the label's end. */
export function InfoSection(props: { label: string; trailing?: JSX.Element | null; children?: JSX.Element }) {
  return (
    <View role="group" accessibilityLabel={props.label} class="gap-2">
      <View class="min-h-6 flex-row items-center justify-between gap-2">
        <LabelText role="header" accessibilityLevel={3} tone="onMedia" class="min-w-0 shrink truncate">
          {props.label}
        </LabelText>
        {props.trailing ?? null}
      </View>
      {props.children}
    </View>
  );
}

/** The place name: the cluster's label, or its city, region and country; a dash when there is none. */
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
  return (
    <View>
      {name() === undefined ? (
        <View class="flex-row items-center gap-2">
          <Spinner size={12} label={t("assets.basicInfo.loadingLocation")} />
          <Text class="text-sm text-on-media-muted">{t("assets.basicInfo.loadingLocation")}</Text>
        </View>
      ) : (
        <Text class={`text-sm ${name() ? "text-on-media" : "text-on-media-muted"}`}>{name() || "—"}</Text>
      )}
    </View>
  );
}

type OCR = { text_items?: { text_content?: string }[]; total_count?: number };

/**
 * web/'s OCRTextSection: the stored OCR text of a photo, its region count and
 * Copy beside the label. With no stored result it points to Processing when
 * the caller can go there.
 */
export function OCRSection(props: { assetId: string; navigate?: (path: string) => void }) {
  const result = signal<OCR | null | undefined>(undefined);
  const failure = signal<unknown>(null);
  const copied = signal(false);
  const load = () => {
    failure.set(null);
    result.set(undefined);
    void api
      .GET("/api/v1/assets/{id}", {
        params: { path: { id: props.assetId }, query: { include_thumbnails: false, include_tags: false, include_albums: false, include_species: false, include_ocr: true, include_faces: false } },
      } as never)
      .then(
        ({ data, error }) => (data ? result.set((data as { ocr_result?: OCR }).ocr_result ?? null) : failure.set(error ?? true)),
        (error) => failure.set(error ?? true),
      );
  };
  load();
  const lines = () => (result()?.text_items ?? []).map((item) => item.text_content ?? "").filter((line) => line.trim().length > 0);
  async function copy() {
    try {
      await Clipboard.writeText(lines().join("\n"));
      copied.set(true);
    } catch {
      copied.set(false);
      toast(t("common.copyFailed"), { tone: "danger" });
    }
  }
  return (
    <InfoSection
      label={t("assets.ocr.title")}
      trailing={
        <View class="shrink-0 flex-row items-center gap-2">
          <If when={result()}>
            <Text class="text-xs text-on-media-muted">{tn("assets.ocr.regions", result()?.total_count ?? result()?.text_items?.length ?? 0)}</Text>
          </If>
          <If when={lines().length > 0}>
            <Button size="sm" variant="ghost" leadingIcon={copied() ? "lucide/check" : "lucide/copy"} label={copied() ? t("common.copied") : t("common.copy")} onPress={() => void copy()} />
          </If>
        </View>
      }
    >
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" leadingIcon="lucide/refresh-cw" label={t("common.retry")} onPress={load} />}>
          {localizeAPIProblem(failure() === true ? null : failure(), t("assets.ocr.loadFailed"))}
        </Alert>
      ) : result() === undefined ? (
        <View role="status" accessibilityLabel={t("assets.ocr.loading")} class="gap-2 py-1">
          <Skeleton width={296} height={12} />
          <Skeleton width={236} height={12} />
        </View>
      ) : result() === null ? (
        <View class="flex-row flex-wrap items-baseline gap-x-1">
          <Text class="min-w-0 shrink text-sm text-on-media-muted">{t("assets.ocr.unavailable")}</Text>
          <If when={props.navigate}>
            <TextLink label={t("assets.info.openProcessing")} onPress={() => props.navigate?.("/settings/processing")} />
          </If>
        </View>
      ) : lines().length === 0 ? (
        <Text class="text-sm text-on-media-muted">{t("assets.ocr.empty")}</Text>
      ) : (
        <View selectable web={{ element: "ol" }} class="gap-1.5">
          {lines().map((line) => (
            <View web={{ element: "li" }}>
              <Text class="text-sm text-on-media">{line}</Text>
            </View>
          ))}
        </View>
      )}
    </InfoSection>
  );
}

// web/'s ExifDataDisplay helpers: which fields show, and how a value reads.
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
  if (value === null || value === undefined || (typeof value === "string" && value.trim() === "")) return t("common.na");
  if (key.toLowerCase().includes("date") && typeof value !== "object" && !Number.isNaN(new Date(value as string).getTime()))
    return new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium", timeStyle: "medium" }).format(new Date(value as string));
  if (key.toLowerCase().includes("exposuretime") && typeof value === "number" && value > 0 && value < 1) return `1/${Math.round(1 / value)}`;
  if (typeof value === "number") return Number.isInteger(value) ? String(value) : value.toFixed(2);
  if (typeof value === "object") return JSON.stringify(value, null, 2);
  return String(value);
}

/**
 * View EXIF (web/'s FullScreenBasicInfo): the dialog opens at once and reads
 * the original's EXIF; Download JSON saves it. A failure or an empty result
 * is also said in a message.
 */
export function ExifButton(props: { assetId: string; disabled?: boolean }) {
  const open = signal(false);
  const busy = signal(false);
  const raw = signal<Record<string, unknown> | null>(null);
  const entries = () => exifEntries(raw());
  async function view() {
    open.set(true);
    busy.set(true);
    try {
      const { data, error } = await api.GET("/api/v1/assets/{id}/exif", { params: { path: { id: props.assetId } } } as never);
      if (!data) throw error;
      const exif = (data as { exif_raw?: Record<string, unknown> }).exif_raw;
      raw.set(exif && Object.keys(exif).length > 0 ? exif : null);
      if (!exif || Object.keys(exif).length === 0) toast(t("assets.basicInfo.exifNotAvailable"), { tone: "neutral" });
    } catch (error) {
      toast(localizeAPIProblem(error, t("assets.basicInfo.errors.extractFailed", { message: t("home.errors.unknown") })), { tone: "danger" });
    } finally {
      busy.set(false);
    }
  }
  const loading = () => busy() && !raw();
  const save = () => downloadText(JSON.stringify(raw() ?? {}, null, 2), "exif.json").catch(() => toast(t("assets.export.downloadFailed"), { tone: "danger" }));
  return (
    <View>
      <Button fullWidth pending={loading()} disabled={props.disabled} label={loading() ? t("assets.basicInfo.extracting") : t("assets.basicInfo.viewExif")} onPress={() => void view()} />
      <Dialog
        open={open()}
        size="lg"
        title={t("studio.exif.title")}
        description={raw() ? tn("studio.exif.fieldsCount", entries().length) : undefined}
        onClose={() => open.set(false)}
        secondaryAction={<Button label={t("studio.exif.download")} disabled={loading() || !raw()} onPress={() => void save()} />}
        footer={<Button label={t("common.close")} onPress={() => open.set(false)} />}
      >
        {loading() ? (
          <View class="flex-row items-center gap-2">
            <Spinner size={16} label={t("studio.exif.extracting")} />
            <Text class="text-sm text-fg-muted">{t("studio.exif.extracting")}</Text>
          </View>
        ) : entries().length === 0 ? (
          <Text class="text-sm text-fg-muted">{t("studio.exif.empty")}</Text>
        ) : (
          <DefinitionList
            label={t("studio.exif.title")}
            labelWidth={160}
            items={entries().map(([key, value]) => ({
              label: key,
              value: (
                <View selectable>
                  <Text class="font-mono text-xs text-fg">{exifValue(key, value)}</Text>
                </View>
              ),
            }))}
          />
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
    .GET("/api/v1/assets/{id}", {
      params: { path: { id: props.assetId }, query: { include_thumbnails: false, include_tags: false, include_albums: false, include_species: true, include_ocr: false, include_faces: false } },
    } as never)
    .then(
      ({ data }) => {
        if (!data) return failed.set(true);
        const raw = normalizeSpeciesPredictions((data as { species_predictions?: unknown }).species_predictions);
        predictions.set(
          raw
            .map(parseSpeciesPrediction)
            .filter((item): item is ParsedSpeciesPrediction => Boolean(item))
            .slice(0, 3),
        );
      },
      () => failed.set(true),
    );
  const rank = (name: TaxonomyRank) => (t as unknown as (key: string) => string)(`assets.photos.fullscreen.fieldGuide.ranks.${name}`);
  const loading = () => predictions() === null && !failed();
  // Chosen in JSX: a component body runs once.
  return (
    <View>
      {!loading() && !failed() && predictions()!.length === 0 ? null : (
        <InfoSection
          label={t("assets.photos.fullscreen.fieldGuide.topLabels")}
          trailing={
            <Text class="shrink-0 text-xs text-on-media-muted">
              {loading()
                ? t("assets.photos.fullscreen.fieldGuide.loading")
                : failed()
                  ? t("assets.photos.fullscreen.fieldGuide.loadError")
                  : tn("assets.photos.fullscreen.fieldGuide.predictionsCount", predictions()!.length)}
            </Text>
          }
        >
          {loading() ? (
            <View class="gap-3">
              <Skeleton width={296} height={32} />
              <Skeleton width={296} height={32} />
              <Skeleton width={296} height={32} />
            </View>
          ) : predictions() && predictions()!.length > 0 ? (
            <View class="gap-2">
              <View web={{ element: "ol" }} class="gap-3">
                {predictions()!.map((prediction) => (
                  <View web={{ element: "li" }} class="gap-1.5">
                    <View class="flex-row items-start justify-between gap-3">
                      <View class="min-w-0 shrink">
                        <View class="min-w-0 flex-row items-center gap-1">
                          <Text class="min-w-0 shrink truncate text-sm font-medium text-on-media">{prediction.displayName}</Text>
                          <SpeciesReference prediction={prediction} />
                        </View>
                        {prediction.scientificName !== prediction.displayName ? <Text class="truncate text-xs italic text-on-media-muted">{prediction.scientificName}</Text> : null}
                      </View>
                      <Text class="shrink-0 text-sm font-medium text-on-media">{formatSpeciesScore(prediction.score)}</Text>
                    </View>
                    <View class="h-1 rounded-full bg-on-media-hover">
                      <View class="h-full rounded-full bg-on-media-muted" style={{ width: `${getSpeciesScorePercent(prediction.score)}%` }} />
                    </View>
                  </View>
                ))}
              </View>
              <DefinitionList onMedia items={TAXONOMY_RANKS.map((name) => ({ label: rank(name), value: predictions()![0]!.taxonomy[name] }))} />
            </View>
          ) : null}
        </InfoSection>
      )}
    </View>
  );
}

type SpeciesReferenceDTO = {
  common_name?: string;
  scientific_name?: string;
  wikipedia_summary?: string;
  wikipedia_url?: string;
  reference_url?: string;
  image_url?: string;
  image_license?: string;
  image_attribution?: string;
};

/** web/'s SpeciesReferenceTrigger: the reference from iNaturalist and Wikipedia, fetched when opened. */
function SpeciesReference(props: { prediction: ParsedSpeciesPrediction }) {
  const open = signal(false);
  const reference = signal<SpeciesReferenceDTO | null | undefined>(undefined);
  const load = () => {
    if (reference() !== undefined) return;
    void api
      .GET("/api/v1/species/reference", {
        params: { query: { scientific_name: props.prediction.scientificName, common_name: props.prediction.commonName ?? props.prediction.displayName, locale: effectiveLanguage() } },
      } as never)
      .then(
        ({ data }) => reference.set((data as SpeciesReferenceDTO | undefined) ?? null),
        () => reference.set(null),
      );
  };
  return (
    <Popover
      open={open()}
      align="start"
      placement="bottom"
      onOpenChange={(next) => {
        open.set(next);
        if (next) load();
      }}
      trigger={<IconButton size="sm" onMedia label={t("assets.photos.fullscreen.fieldGuide.reference")} icon={<Icon name="lucide/telescope" />} onPress={() => undefined} />}
    >
      <View class="w-80 max-w-full gap-3">
        <View class="flex-row items-start justify-between gap-3">
          <View class="min-w-0 shrink">
            <Text class="text-sm font-medium text-fg">{t("assets.photos.fullscreen.fieldGuide.reference")}</Text>
            <Text class="text-xs text-fg-subtle">{t("assets.photos.fullscreen.fieldGuide.fromINaturalist")}</Text>
          </View>
          <If when={reference()?.reference_url}>
            <IconButton
              size="sm"
              label={t("assets.photos.fullscreen.fieldGuide.openINaturalist")}
              icon={<Icon name="lucide/external-link" />}
              onPress={() => void openExternal(reference()!.reference_url!)}
            />
          </If>
        </View>
        {reference() === undefined ? (
          <View accessibilityState={{ busy: true }} class="flex-row gap-3">
            <Skeleton width={72} height={80} />
            <View class="flex-1 gap-2">
              <Skeleton width={128} height={16} />
              <Skeleton width={224} height={12} />
              <Skeleton width={186} height={12} />
            </View>
          </View>
        ) : reference() === null ? (
          <Text class="text-xs text-fg-muted">{t("assets.photos.fullscreen.fieldGuide.referenceError")}</Text>
        ) : (
          <View class="gap-3">
            <View class="flex-row gap-3">
              {reference()!.image_url ? (
                <Image
                  src={reference()!.image_url!}
                  accessibilityLabel={reference()!.common_name ?? reference()!.scientific_name ?? props.prediction.displayName}
                  class="shrink-0 rounded-md"
                  style={{ width: 72, height: 80, objectFit: "cover" }}
                />
              ) : (
                <View class="shrink-0 items-center justify-center rounded-md bg-bg-sunken text-fg-faint" style={{ width: 72, height: 80 }}>
                  <Icon name="lucide/image-off" size={20} />
                </View>
              )}
              <View class="min-w-0 shrink">
                <Text role="header" accessibilityLevel={4} class="truncate text-sm font-medium text-fg">
                  {reference()!.common_name ?? props.prediction.displayName}
                </Text>
                {reference()!.scientific_name ? <Text class="truncate text-xs italic text-fg-subtle">{reference()!.scientific_name}</Text> : null}
                {reference()!.wikipedia_summary ? <Text class="mt-1.5 line-clamp-3 text-xs text-fg-muted">{reference()!.wikipedia_summary}</Text> : null}
              </View>
            </View>
            <View class="flex-row flex-wrap items-center gap-2">
              {reference()!.image_license ? <Badge>{reference()!.image_license!}</Badge> : null}
              {reference()!.wikipedia_url ? <TextLink size="xs" label={t("assets.photos.fullscreen.fieldGuide.openWikipedia")} onPress={() => void openExternal(reference()!.wikipedia_url!)} /> : null}
              {reference()!.image_attribution ? <Text class="min-w-0 shrink truncate text-xs text-fg-subtle">{reference()!.image_attribution}</Text> : null}
            </View>
          </View>
        )}
      </View>
    </Popover>
  );
}
