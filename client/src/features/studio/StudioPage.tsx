// web/'s Studio (StudioWorkspaceFlow + StudioEditor): an asset
// (`/studio?assetId=`) previewed through the frozen develop shader as a
// ShaderEffect (S9) on the theme's achromatic canvas, in web/'s Workbench:
// the one TopBar (back, name and save state, undo, compare, Save, Info and
// panel toggles, Export), the ToolRail (Develop, Crop, Frame, Text, Info),
// the docked 360 px panel showing one tool (a bottom sheet and a bottom tool
// row below 768 px), and the StatusBar (zoom, output size, the working
// sentence, a failure). Develop has rotation and flips and the Light / Color /
// Detail sliders; Crop the aspect presets and the box on the photo; Frame the
// presets and border (with scrim and camera brand logos); Text the layer
// stack. Undo, save to the sidecar, and export through web/'s dialog.
import { findFont, resolveFontFamily, resolveFontWeight } from "./fonts";
import { FONT_FACE_SOURCES } from "./fontFaces";
import { loadStudioFonts } from "./loadFonts";
import { recordRecentEdit } from "./recentEdits";
import { Canvas, cleanup, computed, Image, Scroll, ShaderEffect, Text, View, keymap, signal, untracked, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { Sheet } from "lumilio-ui/overlays";
import { SidePanel, WorkbenchPage } from "../../components/page";
import { EmptyState } from "../../components/collection";
import { createDefaultCropRect, getAspectRatio } from "./cropMath";
import { CropOverlay } from "./CropOverlay";
import { normalizeLayers, type Layer, isTextLayer } from "./layers";
import { backgroundColor, isCanvasActive, normalizeCanvasSpec, type CanvasSpec } from "./canvasSpec";
import { LogoOverlay, TextOverlay, TextPanel } from "./TextLayers";
import { FramePanel } from "./FramePanel";
import { CropPanel, DevelopSections, filterExifRows, formatBytes, InfoPanel, type AssetExifRow } from "./DevelopPanel";
import { EditGesture, TextButton } from "./PanelParts";
import { TopBar } from "./TopBar";
import { ToolRail, viewLabel, type PanelView } from "./ToolRail";
import { MAX_ZOOM, MIN_ZOOM, StatusBar } from "./StatusBar";
import { expandWithInk } from "./expandTemplate";
import { extractFrameExif, hasSufficientExif, type FrameExif } from "./frameExif";
import { findTemplate } from "./frameTemplates";
import { collectExportLogos } from "./logoRegistry";
import { ExportDialog } from "../../components/photoExport";
import { defaultPhotoExportSettings, exportLongEdge, photoExportFilename, PHOTO_EXPORT_MIME, type PhotoExportSettings } from "../../lib/photoExport/model";
import { assetUrls, refreshMediaToken, type Asset } from "../../lib/assets";
import { exportSource } from "./exportSource";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import { saySaved } from "../../lib/download";
import { exportDeveloped, sampleStudioInk } from "../../platform/download";
import { DEFAULT_ADJUSTMENTS, DEVELOP_GROUPS, developUniforms, isModified, pickAdjustments, sidecarRequest, type Adjustments, type AdjustmentKey } from "./developConfig";
import { DEVELOP_WGSL } from "./developWgsl";

/** web/'s Viewport padding around the photo. */
const VIEWPORT_PAD = 48;

export function StudioPage(props: { assetId?: string; navigate: (path: string) => void }) {
  return (
    <>
      {/* A new asset is a new editor, as web/ keys it by the asset. */}
      {props.assetId ? <StudioEditor assetId={props.assetId} navigate={props.navigate} /> : null}
      {/* web/'s empty Studio: the sentence and one ink action on the canvas. */}
      <If when={!props.assetId}>
        <WorkbenchPage surround="canvas">
          <View class="flex-1 items-center justify-center p-6">
            <EmptyState title={t("studio.empty.sentence")} action={<Button variant="primary" label={t("studio.empty.action")} onPress={() => props.navigate("/assets")} />} />
          </View>
        </WorkbenchPage>
      </If>
    </>
  );
}

function StudioEditor(props: { assetId: string; navigate: (path: string) => void }) {
  const assetId = untracked(() => props.assetId);
  const adjustments = signal<Adjustments>({ ...DEFAULT_ADJUSTMENTS });
  // Media URLs carry the media token; Studio may be the first page opened.
  void refreshMediaToken();
  // web/'s bundled faces, registered once when Studio first opens.
  void loadStudioFonts().catch(() => null);
  // web/'s sidecar: the saved develop is loaded, and Save writes it back.
  const asset = signal<Asset | null>(null);
  const loading = signal(true);
  const failure = signal<string | null>(null);
  // Text layers (web/'s composition layers), saved with the develop and in Undo.
  const layers = signal<Layer[]>([]);
  // The frame around the photo (web/'s canvas), saved with the edit and in Undo.
  const frameSpec = signal<CanvasSpec | null>(null);
  const snapshot = () => JSON.stringify({ adjustments: adjustments(), layers: layers(), canvas: frameSpec() });
  const saved = signal(untracked(snapshot));
  const justSaved = signal(false);
  const activeTemplateId = signal<string | null>(null);
  const frameExif = signal<FrameExif>({});
  const exifRows = signal<AssetExifRow[]>([]);
  const saving = signal(false);
  const exportOpen = signal(false);
  const exportSettings = signal<PhotoExportSettings>(defaultPhotoExportSettings());
  let savedTimer: ReturnType<typeof setTimeout> | undefined;
  cleanup(() => clearTimeout(savedTimer));

  void api.GET("/api/v1/assets/{id}", { params: { path: { id: assetId } } }).then(
    ({ data, error }) => {
      const loaded = (data as Asset | undefined) ?? null;
      loading.set(false);
      if (!loaded) {
        const message = localizeAPIProblem(error, t("studio.editor.loadFailed"));
        failure.set(message);
        toast(message, { tone: "danger" });
        return;
      }
      asset.set(loaded);
      exportSettings.set(defaultPhotoExportSettings(loaded.original_filename ?? undefined));
      // web/'s onActivity: opening an asset in Studio lists it under Edited.
      rememberEdit(loaded);
    },
    (error: unknown) => {
      loading.set(false);
      const message = localizeAPIProblem(error, t("studio.editor.loadFailed"));
      failure.set(message);
      toast(message, { tone: "danger" });
    },
  );
  void api.GET("/api/v1/assets/{id}/exif", { params: { path: { id: assetId } } }).then(
    ({ data }) => {
      const raw = (data as { exif_raw?: Record<string, unknown> } | undefined)?.exif_raw;
      if (!raw) return;
      frameExif.set(extractFrameExif(raw));
      exifRows.set(filterExifRows(raw));
    },
    () => null,
  );
  void api.GET("/api/v1/assets/{id}/sidecar", { params: { path: { id: assetId } } }).then(
    ({ data }) => {
      const sidecar = data?.sidecar;
      if (!sidecar) return;
      layers.set(normalizeLayers(sidecar.layers ?? []));
      frameSpec.set(sidecar.canvas ? normalizeCanvasSpec(sidecar.canvas) : null);
      if (sidecar.adjustments) adjustments.set({ ...DEFAULT_ADJUSTMENTS, ...pickAdjustments(sidecar.adjustments) });
      saved.set(snapshot());
    },
    () => null,
  );

  // web/'s docked panel: until the person toggles it, it follows the screen,
  // open beside the canvas and closed on a phone. Choosing the open view again
  // closes it; choosing another opens it.
  const narrow = computed(() => windowSize().width < 768);
  const compact = computed(() => windowSize().width < 640);
  const view = signal<PanelView>("develop");
  const panelChoice = signal<boolean | null>(null);
  const panelOpen = () => panelChoice() ?? !narrow();
  const activeView = () => (panelOpen() ? view() : null);
  function selectView(next: PanelView) {
    if (next === view() && panelOpen()) {
      panelChoice.set(false);
      return;
    }
    view.set(next);
    panelChoice.set(true);
  }
  // In the Crop tool the whole photo shows under the crop box (web/'s cropMode).
  const cropping = () => view() === "crop";
  const selectedLayerId = signal<string | null>(null);

  // The develop's geometry, apart from its sliders: a slider drag changes
  // none of these, so the layout below does no work at 60 Hz (S9).
  const rotation = computed(() => adjustments().rotation);
  const crop = computed(() => adjustments().crop);
  const flipHorizontal = computed(() => adjustments().flipHorizontal);
  const flipVertical = computed(() => adjustments().flipVertical);
  const quarter = computed(() => ((rotation() % 360) + 360) % 180 === 90);
  // The photo's size in source pixels.
  const source = computed(() => ({ width: asset()?.width || 4, height: asset()?.height || 3 }));
  // The edited photo (the crop, turned a quarter when rotated so), and the
  // framed output the export writes (the worker's geometry: each border side
  // rounds from the photo's short edge).
  const turnedPhoto = computed(() => {
    const s = source();
    const c = crop();
    const w = Math.round(c?.width ?? s.width);
    const h = Math.round(c?.height ?? s.height);
    return quarter() ? { width: h, height: w } : { width: w, height: h };
  });
  const edited = computed(() => {
    const photo = turnedPhoto();
    const pad = frameSpec()?.pad;
    if (!pad) return photo;
    const short = Math.min(photo.width, photo.height);
    const px = (f: number) => Math.round(f * short);
    return { width: photo.width + px(pad.left) + px(pad.right), height: photo.height + px(pad.top) + px(pad.bottom) };
  });

  // web/'s Viewport: the photo fitted inside the canvas less 48 px a side,
  // times the zoom; zoomed past the viewport it scrolls.
  const box = signal({ width: 0, height: 0 });
  const fitMode = signal(true);
  const zoomScale = signal(1);
  const zoom = () => (fitMode() ? 1 : zoomScale());
  const zoomTo = (value: number) => {
    fitMode.set(false);
    zoomScale.set(Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, value)));
  };
  const fit = () => {
    fitMode.set(true);
    zoomScale.set(1);
  };
  const avail = computed(() => ({ width: Math.max(0, box().width - VIEWPORT_PAD * 2) * zoom(), height: Math.max(0, box().height - VIEWPORT_PAD * 2) * zoom() }));
  // The whole photo fitted (the "before" view, and the crop box's scale).
  const fitScale = computed(() => Math.min(avail().width / source().width, avail().height / source().height));
  const view2 = computed(() => {
    const s = source();
    const a = avail();
    // While the crop box is being set, the whole photo shows under it.
    const c = (!cropping() && crop()) || { x: 0, y: 0, width: s.width, height: s.height };
    // The framed output: the turned crop plus its border, each side a
    // fraction of the turned crop's short edge (web/'s canvas geometry).
    const turned = quarter() ? { width: c.height, height: c.width } : { width: c.width, height: c.height };
    const pad = !cropping() && frameSpec() ? frameSpec()!.pad : { top: 0, right: 0, bottom: 0, left: 0 };
    const short = Math.min(turned.width, turned.height);
    const padPx = { top: pad.top * short, right: pad.right * short, bottom: pad.bottom * short, left: pad.left * short };
    const outWidth = turned.width + padPx.left + padPx.right;
    const outHeight = turned.height + padPx.top + padPx.bottom;
    const scale = cropping() ? Math.min(a.width / c.width, a.height / c.height) : Math.min(a.width / outWidth, a.height / outHeight);
    return {
      width: c.width * scale,
      height: c.height * scale,
      left: -c.x * scale,
      top: -c.y * scale,
      imageWidth: s.width * scale,
      imageHeight: s.height * scale,
      outWidth: outWidth * scale,
      outHeight: outHeight * scale,
      photoLeft: padPx.left * scale,
      photoTop: padPx.top * scale,
      photoWidth: turned.width * scale,
      photoHeight: turned.height * scale,
      // The photo's offset from the framed output's centre.
      shiftX: (padPx.left - padPx.right) * scale,
      shiftY: (padPx.top - padPx.bottom) * scale,
    };
  });
  // Compare: the original instead of the edit (the stage below reads it).
  const before = signal(false);
  // The size the stage takes: the framed output, the photo while cropping, the original while comparing.
  const stage = computed(() =>
    before()
      ? { width: source().width * fitScale(), height: source().height * fitScale() }
      : cropping()
        ? { width: view2().width, height: view2().height }
        : { width: view2().outWidth, height: view2().outHeight },
  );
  const transform = computed(() => [{ rotate: `${rotation()}deg` }, { scaleX: flipHorizontal() ? -1 : 1 }, { scaleY: flipVertical() ? -1 : 1 }]);

  const aspect = signal("free");
  const aspectRatio = () => getAspectRatio(aspect(), source().width / source().height);
  function setAspect(key: string) {
    aspect.set(key);
    const s = source();
    const ratio = getAspectRatio(key, s.width / s.height);
    edit({ ...adjustments(), crop: ratio === null && key === "free" ? null : createDefaultCropRect(s, ratio) });
  }
  function resetCrop() {
    aspect.set("free");
    if (adjustments().crop) edit({ ...adjustments(), crop: null });
  }

  const developValues = (a: Adjustments) => ({
    exposure: a.exposure,
    contrast: a.contrast,
    highlights: a.highlights,
    shadows: a.shadows,
    whites: a.whites,
    blacks: a.blacks,
    temperature: a.temperature,
    tint: a.tint,
    vibrance: a.vibrance,
    saturation: a.saturation,
    clarity: a.clarity,
    sharpness: a.sharpness,
    noiseReduction: a.noiseReduction,
  });
  async function exportImage() {
    const current = asset();
    if (!current) return true;
    await refreshMediaToken();
    const a = adjustments();
    const settings = exportSettings();
    // The dialog's sizes are the framed output's; the worker scales the photo
    // before framing, so the requested long edge is turned into the photo's.
    const longEdge = Math.max(edited().width, edited().height);
    const photoLong = Math.max(turnedPhoto().width, turnedPhoto().height);
    const resolvedLayers = layers().map((layer) => {
      if (!isTextLayer(layer)) return layer;
      const family = resolveFontFamily(layer.font.family, layer.text);
      return { ...layer, font: { ...layer.font, family, weight: resolveFontWeight(family, layer.font.weight), italic: layer.font.italic && Boolean(findFont(family)?.hasItalic) } };
    });
    const exported = await exportDeveloped({
      url: exportSource(current),
      filename: photoExportFilename(settings),
      adjustments: developValues(a),
      crop: a.crop,
      rotation: a.rotation,
      flipHorizontal: a.flipHorizontal,
      flipVertical: a.flipVertical,
      type: PHOTO_EXPORT_MIME[settings.format] as "image/jpeg" | "image/png" | "image/webp",
      quality: settings.quality,
      maxEdge: settings.sizeMode.kind === "original" ? 0 : Math.round((exportLongEdge(settings.sizeMode, longEdge) * photoLong) / longEdge),
      // The family and weight each layer is drawn in, as the preview resolves
      // them (Han text in the CJK family, a weight snapped to a shipped face).
      layers: resolvedLayers,
      logos: collectExportLogos(resolvedLayers),
      fonts: FONT_FACE_SOURCES.map((face) => ({ ...face })),
      canvas: isCanvasActive(frameSpec()) ? frameSpec() : null,
    });
    // web/'s onNotice ("info").
    if (exported?.path) saySaved([exported.path]);
    else if (exported) toast(t("photoExport.completed"));
    return exported !== null;
  }
  // Computed once per change: the bar reads it twice on every slider frame.
  const unsaved = computed(() => snapshot() !== saved());
  const saveState = () => (justSaved() ? t("studio.editor.saved") : unsaved() ? t("studio.editor.unsaved") : t("studio.editor.upToDate"));
  function rememberEdit(item: Asset) {
    void recordRecentEdit({ assetId: item.asset_id, name: item.original_filename ?? item.asset_id, width: item.width ?? null, height: item.height ?? null });
  }
  async function save() {
    const current = asset();
    if (!current || saving()) return;
    // Editing stays enabled during the PUT. A later edit still needs saving.
    const submitted = snapshot();
    saving.set(true);
    try {
      const { error, response } = await api.PUT("/api/v1/assets/{id}/sidecar", {
        params: { path: { id: current.asset_id } },
        body: sidecarRequest(current, adjustments(), layers(), frameSpec()),
      });
      if (!response.ok) throw error;
      saved.set(submitted);
      // web/ says "Saved" even when an edit came in during the PUT.
      justSaved.set(snapshot() === submitted);
      clearTimeout(savedTimer);
      savedTimer = setTimeout(() => justSaved.set(false), 2200);
      toast(t("studio.editor.savedToast"), { tone: "success" });
      rememberEdit(current);
    } catch (error) {
      toast(localizeAPIProblem(error, t("studio.editor.saveFailed")), { tone: "danger" });
    } finally {
      saving.set(false);
    }
  }
  // web/'s history: every edit keeps the state before it (at most 50); Undo
  // returns to it. Each entry is the develop, the layers and the frame.
  const history = signal<{ adjustments: Adjustments; layers: Layer[]; frame: CanvasSpec | null; templateId: string | null }[]>([]);
  // A slider's drag is one step (PanelParts' EditGesture): its first change
  // remembers, the rest of the gesture does not, and its end reopens.
  let gesture: "idle" | "open" | "remembered" = "idle";
  const editGesture = {
    hold: () => {
      if (gesture === "idle") gesture = "open";
    },
    release: () => {
      gesture = "idle";
    },
  };
  const remember = () => {
    if (gesture === "remembered") return;
    if (gesture === "open") gesture = "remembered";
    justSaved.set(false);
    history.set([...history().slice(-49), { adjustments: adjustments(), layers: layers(), frame: frameSpec(), templateId: activeTemplateId() }]);
  };
  function editFrame(next: CanvasSpec | null) {
    remember();
    frameSpec.set(next);
    if (next === null) activeTemplateId.set(null);
  }
  let templateRequest = 0;
  async function applyTemplateById(templateId: string) {
    const template = findTemplate(templateId);
    if (!template) return;
    const photo = turnedPhoto();
    const request = ++templateRequest;
    const previous = snapshot();
    const a = adjustments();
    const size = source();
    const expanded = await expandWithInk(template, { photoWidth: photo.width, photoHeight: photo.height, exif: frameExif() }, (canvas, regions) => {
      // Normalized crop maps the original to the preview thumbnail.
      const c = a.crop;
      return sampleStudioInk({
        url: assetUrls.thumbnail(assetId, "large"),
        adjustments: developValues(a),
        crop: c && { x: c.x / size.width, y: c.y / size.height, width: c.width / size.width, height: c.height / size.height },
        rotation: a.rotation,
        flipHorizontal: a.flipHorizontal,
        flipVertical: a.flipVertical,
        canvas,
        regions,
      });
    });
    // A slow preview must never replace a more recent selection or edit.
    if (request !== templateRequest || snapshot() !== previous) return;
    remember();
    layers.set([...expanded.layers, ...layers().filter((layer) => !layer.fromTemplate)]);
    frameSpec.set(expanded.canvas);
    activeTemplateId.set(templateId);
  }
  function clearTemplate() {
    remember();
    layers.set(layers().filter((layer) => !layer.fromTemplate));
    frameSpec.set(null);
    activeTemplateId.set(null);
  }
  function edit(next: Adjustments) {
    remember();
    adjustments.set(next);
  }
  function editLayers(next: Layer[]) {
    remember();
    layers.set(next);
  }
  function undo() {
    const past = history();
    if (past.length === 0) return;
    const last = past[past.length - 1]!;
    justSaved.set(false);
    adjustments.set(last.adjustments);
    layers.set(last.layers);
    frameSpec.set(last.frame);
    activeTemplateId.set(last.templateId);
    history.set(past.slice(0, -1));
  }
  keymap.bind({ "mod+z": () => undo() });
  const set = (key: AdjustmentKey, value: number) => edit({ ...adjustments(), [key]: value });
  const changed = computed(
    () =>
      DEVELOP_GROUPS.some((group) => group.controls.some((control) => isModified(control, adjustments()[control.key]))) || rotation() !== 0 || flipHorizontal() || flipVertical() || crop() !== null,
  );
  function resetAll() {
    aspect.set("free");
    edit({ ...DEFAULT_ADJUSTMENTS });
  }
  const toggleZoom = (clickCount: number) => {
    if (clickCount !== 2) return;
    if (fitMode()) zoomTo(2);
    else fit();
  };

  // One body for the docked panel and the narrow sheet; it shows one tool.
  // Until the asset is in, its controls wait (web/'s `disabled`).
  const panelBody = () => (
    <EditGesture.Provider value={editGesture}>
      <View class="gap-3" disabled={!asset()}>
        <If when={view() === "develop"}>
          <If when={narrow()}>
            <View class="self-start">
              <Button variant="ghost" label={t("studio.develop.resetAll")} disabled={!changed()} onPress={resetAll} />
            </View>
          </If>
          <DevelopSections adjustments={adjustments} onAdjustmentChange={set} onGeometryChange={(patch) => edit({ ...adjustments(), ...patch })} />
        </If>
        <If when={view() === "crop"}>
          <CropPanel aspectKey={aspect()} onAspectChange={setAspect} onReset={resetCrop} />
        </If>
        <If when={view() === "frame"}>
          <FramePanel
            spec={frameSpec}
            activeTemplateId={activeTemplateId}
            exifAvailable={() => hasSufficientExif(frameExif())}
            exif={frameExif}
            photo={turnedPhoto}
            src={assetUrls.thumbnail(assetId, "large")}
            onChange={editFrame}
            onApplyTemplate={(id) => void applyTemplateById(id)}
            onClearTemplate={clearTemplate}
          />
        </If>
        <If when={view() === "text"}>
          <TextPanel layers={layers} selectedId={selectedLayerId} onSelect={selectedLayerId.set} onChange={editLayers} />
        </If>
        <If when={view() === "info"}>
          <InfoPanel
            fileName={asset()?.original_filename ?? null}
            sizeText={formatBytes(asset()?.file_size)}
            dimensionsText={asset()?.width && asset()?.height ? `${asset()!.width} × ${asset()!.height}` : null}
            typeText={asset()?.mime_type ?? null}
            exifRows={exifRows()}
          />
        </If>
      </View>
    </EditGesture.Provider>
  );

  // The stage: the frame behind the photo at the framed output's size, the
  // developed photo (or the untouched original while comparing), and the
  // scrim, logos and text over it as the export draws them.
  const stageView = () => (
    <View class="items-center justify-center" style={{ width: stage().width, height: stage().height }}>
      <If when={!cropping() && !before() && isCanvasActive(frameSpec())}>
        <View
          testID="studio-frame"
          style={{
            position: "absolute",
            width: view2().outWidth,
            height: view2().outHeight,
            backgroundColor: backgroundColor(frameSpec()!.background),
            borderRadius: frameSpec()!.outerRadius * Math.min(view2().outWidth, view2().outHeight),
          }}
          class={frameSpec()!.background.kind === "frosted" ? "bg-bg-sunken" : undefined}
        />
      </If>
      <If
        when={before()}
        else={
          <View style={{ transform: transform(), marginLeft: cropping() ? 0 : view2().shiftX, marginTop: cropping() ? 0 : view2().shiftY }}>
            {/* The effect needs its own size (S9). A crop shows as the photo
                clipped to its box, scaled to fit. */}
            <ShaderEffect testID="studio-preview" source={DEVELOP_WGSL} uniforms={developUniforms(adjustments())} style={{ width: view2().width, height: view2().height }}>
              <View
                style={{ width: view2().width, height: view2().height, overflow: "hidden", borderRadius: cropping() ? 0 : (frameSpec()?.innerRadius ?? 0) * Math.min(view2().width, view2().height) }}
              >
                <Image
                  src={assetUrls.thumbnail(assetId, "large")}
                  accessibilityElementsHidden
                  style={{ position: "absolute", left: view2().left, top: view2().top, width: view2().imageWidth, height: view2().imageHeight }}
                />
              </View>
            </ShaderEffect>
            <If when={cropping()}>
              <CropOverlay
                source={source()}
                scale={fitScale()}
                rect={() => adjustments().crop ?? { x: 0, y: 0, width: source().width, height: source().height }}
                aspect={aspectRatio}
                onLive={(rect) => adjustments.set({ ...adjustments(), crop: rect })}
                onCommit={(start, rect) => {
                  // One drag, one Undo: history keeps the crop from before it.
                  const full = rect.x <= 1 && rect.y <= 1 && rect.width >= source().width - 1 && rect.height >= source().height - 1;
                  const previous = { ...adjustments(), crop: start.width >= source().width - 1 && start.height >= source().height - 1 && start.x <= 1 && start.y <= 1 ? null : start };
                  adjustments.set(previous);
                  edit({ ...previous, crop: full ? null : rect });
                }}
              />
            </If>
          </View>
        }
      >
        {/* "Before" is the photo itself, untouched by the edit. */}
        <Image src={assetUrls.thumbnail(assetId, "large")} accessibilityElementsHidden style={{ width: stage().width, height: stage().height, objectFit: "contain" }} />
      </If>
      <If when={!cropping() && !before()}>
        <View style={{ position: "absolute", width: view2().outWidth, height: view2().outHeight }}>
          <If when={frameSpec()?.scrim}>
            <Canvas
              testID="studio-scrim"
              style={{
                position: "absolute",
                left: view2().photoLeft,
                top: view2().photoTop,
                width: view2().photoWidth,
                height: view2().photoHeight,
                borderRadius: (frameSpec()?.innerRadius ?? 0) * Math.min(view2().photoWidth, view2().photoHeight),
                overflow: "hidden",
              }}
              draw={(cx, size) => {
                const scrim = frameSpec()?.scrim;
                cx.clearRect(0, 0, size.width, size.height);
                if (!scrim) return;
                const bandHeight = Math.min(1, Math.max(0, scrim.height)) * size.height;
                if (bandHeight <= 0) return;
                const fromTop = scrim.edge === "top";
                const bandY = fromTop ? 0 : size.height - bandHeight;
                const gradient = cx.createLinearGradient(0, fromTop ? bandY + bandHeight : bandY, 0, fromTop ? bandY : bandY + bandHeight);
                gradient.addColorStop(0, scrim.from);
                gradient.addColorStop(1, scrim.to);
                cx.fillStyle = gradient;
                cx.fillRect(0, bandY, size.width, bandHeight);
              }}
            />
          </If>
          <LogoOverlay layers={layers} width={view2().outWidth} height={view2().outHeight} />
          <TextOverlay
            layers={layers}
            width={view2().outWidth}
            height={view2().outHeight}
            interactive={view() === "text"}
            selectedId={selectedLayerId()}
            onSelect={selectedLayerId.set}
            onBegin={remember}
            onChange={layers.set}
          />
        </View>
      </If>
    </View>
  );

  return (
    <>
      <WorkbenchPage
        surround="canvas"
        bar={
          <TopBar
            fileName={asset()?.original_filename ?? t("studio.editor.loading")}
            saveState={saveState()}
            canUndo={history().length > 0}
            beforeActive={before()}
            isSaving={saving()}
            saveDisabled={!asset() || !unsaved() || saving()}
            exportDisabled={!asset() || exportOpen()}
            panelOpen={panelOpen()}
            infoActive={view() === "info"}
            narrow={narrow()}
            compact={compact()}
            onBack={() => props.navigate("/assets")}
            onUndo={undo}
            onToggleBefore={() => before.set(!before())}
            onSave={() => void save()}
            onExport={() => exportOpen.set(true)}
            onTogglePanel={() => panelChoice.set(!panelOpen())}
            onToggleInfo={() => selectView("info")}
          />
        }
        leftRail={
          <If when={!narrow()}>
            <ToolRail orientation="rail" active={activeView()} onSelect={selectView} />
          </If>
        }
        panel={
          <If when={!narrow() && panelOpen()}>
            <SidePanel
              width={360}
              title={viewLabel(view())}
              onClose={() => panelChoice.set(false)}
              actions={
                <If when={view() === "develop"}>
                  <TextButton label={t("studio.develop.resetAll")} text={t("studio.develop.reset")} disabled={!asset() || !changed()} onPress={resetAll} />
                </If>
              }
            >
              {panelBody()}
            </SidePanel>
          </If>
        }
        footer={
          <>
            <StatusBar
              fitMode={fitMode()}
              scale={zoom()}
              onZoom={zoomTo}
              onFit={fit}
              dimensions={asset() ? `${edited().width} × ${edited().height}` : null}
              busy={loading()}
              error={failure()}
              onDismissError={() => failure.set(null)}
            />
            <If when={narrow()}>
              <ToolRail orientation="row" active={activeView()} onSelect={selectView} />
            </If>
          </>
        }
      >
        {/* web/'s Viewport: the picture on the surround and nothing else; a
            double click toggles fit and 200 %, Ctrl/⌘ + wheel zooms. */}
        <View
          class="flex-1"
          onLayout={(e) => box.set({ width: e.bounds.size.width, height: e.bounds.size.height })}
          onWheel={(e) => {
            if (!(e.modifiers.control || e.modifiers.platform)) return;
            zoomTo(zoom() * (e.delta.y < 0 ? 1.12 : 1 / 1.12));
          }}
        >
          <If
            when={asset()}
            else={
              <View class="flex-1 items-center justify-center">
                <Text class="text-sm text-fg-muted">{t("studio.editor.waiting")}</Text>
              </View>
            }
          >
            <If when={fitMode()}>
              <View focusable={false} class="flex-1 items-center justify-center overflow-hidden" onPressUp={(e) => toggleZoom(e.clickCount)}>
                {stageView()}
              </View>
            </If>
            <If when={!fitMode()}>
              <Scroll class="flex-1">
                <Scroll horizontal style={{ height: Math.max(box().height, stage().height + VIEWPORT_PAD * 2) }}>
                  <View
                    focusable={false}
                    class="items-center justify-center"
                    style={{ width: Math.max(box().width, stage().width + VIEWPORT_PAD * 2), height: Math.max(box().height, stage().height + VIEWPORT_PAD * 2) }}
                    onPressUp={(e) => toggleZoom(e.clickCount)}
                  >
                    {stageView()}
                  </View>
                </Scroll>
              </Scroll>
            </If>
          </If>
        </View>
      </WorkbenchPage>
      <If when={narrow()}>
        <Sheet side="bottom" widthClass="w-full" open={panelOpen()} title={viewLabel(view())} closeLabel={t("common.close")} onClose={() => panelChoice.set(false)}>
          <Scroll style={{ maxHeight: Math.round(windowSize().height * 0.6) }}>{panelBody()}</Scroll>
        </Sheet>
      </If>
      <ExportDialog
        open={exportOpen()}
        description={t("photoExport.studioSource")}
        note={(format) => (format === "png" ? t("photoExport.pngMetadata") : t("photoExport.studioMetadata"))}
        settings={exportSettings}
        onChange={exportSettings.set}
        width={asset() ? edited().width : 0}
        height={asset() ? edited().height : 0}
        onExport={exportImage}
        onClose={() => exportOpen.set(false)}
      />
    </>
  );
}
