// web/'s Studio: an asset (`/studio?assetId=`) previewed through the frozen
// develop shader as a ShaderEffect (S9), with Light/Color/Detail sliders,
// rotation and flips, Reset all, held "before" view, crop, frame presets and
// borders (with scrim and camera brand logos), text layers, undo, save, and
// export through web/'s export dialog.
import { findFont, resolveFontFamily, resolveFontWeight } from "./fonts";
import { FONT_FACE_SOURCES } from "./fontFaces";
import { loadStudioFonts } from "./loadFonts";
import { recordRecentEdit } from "./recentEdits";
import { Canvas, Image, Scroll, ShaderEffect, Text, View, keymap, signal, untracked } from "nsh";
import { t } from "nsh/i18n";
import { Button, Empty, Heading, Icon, IconButton } from "lumilio-ui";
import { Select, Slider } from "lumilio-ui/controls";
import { ASPECT_PRESETS, createDefaultCropRect, getAspectRatio } from "./cropMath";
import { CropOverlay } from "./CropOverlay";
import { normalizeLayers, type Layer, isTextLayer } from "./layers";
import { backgroundColor, isCanvasActive, normalizeCanvasSpec, type CanvasSpec } from "./canvasSpec";
import { LogoOverlay, TextOverlay, TextPanel } from "./TextLayers";
import { FramePanel } from "./FramePanel";
import { expandWithInk } from "./expandTemplate";
import { extractFrameExif, hasSufficientExif, type FrameExif } from "./frameExif";
import { findTemplate } from "./frameTemplates";
import { collectExportLogos } from "./logoRegistry";
import { ExportDialog } from "./ExportDialog";
import { defaultPhotoExportSettings, exportLongEdge, photoExportFilename, PHOTO_EXPORT_MIME, type PhotoExportSettings } from "../../lib/photoExport/model";
import { assetUrls, refreshMediaToken, type Asset } from "../../lib/assets";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import { exportDeveloped, sampleStudioInk } from "../../platform/download";
import { DEFAULT_ADJUSTMENTS, DEVELOP_GROUPS, developUniforms, isModified, pickAdjustments, sidecarRequest, type Adjustments, type AdjustmentKey } from "./developConfig";
import { DEVELOP_WGSL } from "./developWgsl";

export function StudioPage(props: { assetId?: string; navigate: (path: string) => void }) {
  const adjustments = signal<Adjustments>({ ...DEFAULT_ADJUSTMENTS });
  // Media URLs carry the media token; Studio may be the first page opened.
  void refreshMediaToken();
  // web/'s bundled faces, registered once when Studio first opens.
  void loadStudioFonts().catch(() => null);
  // web/'s sidecar: the saved develop is loaded, and Save writes it back.
  const asset = signal<Asset | null>(null);
  // Text layers (web/'s composition layers), saved with the develop and in Undo.
  const layers = signal<Layer[]>([]);
  // The frame around the photo (web/'s canvas), saved with the edit and in Undo.
  const frameSpec = signal<CanvasSpec | null>(null);
  const snapshot = () => JSON.stringify({ adjustments: adjustments(), layers: layers(), canvas: frameSpec() });
  const saved = signal(snapshot());
  const activeTemplateId = signal<string | null>(null);
  const frameExif = signal<FrameExif>({});
  const saving = signal(false);
  const assetId = untracked(() => props.assetId);
  if (assetId) {
    void api.GET("/api/v1/assets/{id}", { params: { path: { id: assetId } } } as never).then(({ data }) => {
      const loaded = (data as Asset | undefined) ?? null;
      asset.set(loaded);
      // web/'s onActivity: opening an asset in Studio lists it under Edited.
      if (loaded) rememberEdit(loaded);
    }, () => null);
    void api.GET("/api/v1/assets/{id}/exif", { params: { path: { id: assetId } } } as never).then(({ data }) => {
      const raw = (data as { exif_raw?: Record<string, unknown> } | undefined)?.exif_raw;
      if (raw) frameExif.set(extractFrameExif(raw));
    }, () => null);
    void api.GET("/api/v1/assets/{id}/sidecar", { params: { path: { id: assetId } } }).then(({ data }) => {
      const sidecar = data?.sidecar;
      if (!sidecar) return;
      layers.set(normalizeLayers(sidecar.layers ?? []));
      frameSpec.set(sidecar.canvas ? normalizeCanvasSpec(sidecar.canvas) : null);
      if (sidecar.adjustments) adjustments.set({ ...DEFAULT_ADJUSTMENTS, ...pickAdjustments(sidecar.adjustments) });
      saved.set(snapshot());
    }, () => null);
  }
  // The photo's size, and the preview: the crop box (or the whole photo)
  // fitted into 640 × 480, with where the photo sits inside it.
  const source = () => ({ width: asset()?.width || 4, height: asset()?.height || 3 });
  const frame = () => {
    const s = source();
    const scale = Math.min(640 / s.width, 480 / s.height);
    return { width: s.width * scale, height: s.height * scale };
  };
  const view = () => {
    const s = source();
    // While the crop box is being set, the whole photo shows under it.
    const crop = (!cropping() && adjustments().crop) || { x: 0, y: 0, width: s.width, height: s.height };
    // The framed output fits 640 × 480: the turned crop plus its border, each
    // side a fraction of the turned crop's short edge (web/'s canvas geometry).
    const turned = ((adjustments().rotation % 360) + 360) % 180 === 90 ? { width: crop.height, height: crop.width } : { width: crop.width, height: crop.height };
    const pad = !cropping() && frameSpec() ? frameSpec()!.pad : { top: 0, right: 0, bottom: 0, left: 0 };
    const short = Math.min(turned.width, turned.height);
    const padPx = { top: pad.top * short, right: pad.right * short, bottom: pad.bottom * short, left: pad.left * short };
    const outWidth = turned.width + padPx.left + padPx.right;
    const outHeight = turned.height + padPx.top + padPx.bottom;
    const scale = cropping() ? Math.min(640 / crop.width, 480 / crop.height) : Math.min(640 / outWidth, 480 / outHeight);
    return {
      width: crop.width * scale,
      height: crop.height * scale,
      left: -crop.x * scale,
      top: -crop.y * scale,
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
  };
  const aspect = signal("free");
  const cropping = signal(false);
  const aspectRatio = () => {
    const s = source();
    return getAspectRatio(aspect(), s.width / s.height);
  };
  function setAspect(key: string) {
    aspect.set(key);
    const s = source();
    const ratio = getAspectRatio(key, s.width / s.height);
    edit({ ...adjustments(), crop: ratio === null && key === "free" ? null : createDefaultCropRect(s, ratio) });
  }
  const quarter = () => ((adjustments().rotation % 360) + 360) % 180 === 90;
  const exportOpen = signal(false);
  const exportSettings = signal<PhotoExportSettings>(defaultPhotoExportSettings("photo"));
  // The edited image's pixel size: the crop, turned a quarter when rotated so.
  // The turned crop, and the framed output the export writes (the worker's
  // geometry: each border side rounds from the photo's short edge).
  const turnedPhoto = () => {
    const s = source();
    const a = adjustments();
    const w = Math.round(a.crop?.width ?? s.width);
    const h = Math.round(a.crop?.height ?? s.height);
    return ((a.rotation % 360) + 360) % 180 === 90 ? { width: h, height: w } : { width: w, height: h };
  };
  const edited = () => {
    const photo = turnedPhoto();
    const pad = frameSpec()?.pad;
    if (!pad) return photo;
    const short = Math.min(photo.width, photo.height);
    const px = (f: number) => Math.round(f * short);
    return { width: photo.width + px(pad.left) + px(pad.right), height: photo.height + px(pad.top) + px(pad.bottom) };
  };
  function openExport() {
    const current = asset();
    if (!current) return;
    // A fresh file name each time from the asset (web/'s default), keeping the rest.
    exportSettings.set({ ...exportSettings(), filename: defaultPhotoExportSettings(current.original_filename ?? current.asset_id).filename });
    exportOpen.set(true);
  }
  const developValues = (a: Adjustments) => ({ exposure: a.exposure, contrast: a.contrast, highlights: a.highlights, shadows: a.shadows, whites: a.whites, blacks: a.blacks, temperature: a.temperature, tint: a.tint, vibrance: a.vibrance, saturation: a.saturation, clarity: a.clarity, sharpness: a.sharpness, noiseReduction: a.noiseReduction });
  async function exportImage() {
    const current = asset();
    if (!current) return;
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
    await exportDeveloped({
      url: assetUrls.original(current.asset_id),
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
    toast(t("photoExport.completed"), { tone: "success" });
  }
  const unsaved = () => snapshot() !== saved();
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
      toast(t("studio.editor.savedToast"), { tone: "success" });
      rememberEdit(current);
    } catch (error) {
      toast(localizeAPIProblem(error, t("studio.editor.saveFailed")), { tone: "danger" });
    } finally {
      saving.set(false);
    }
  }
  const before = signal(false);
  // web/'s history: every edit keeps the state before it (at most 50); Undo
  // returns to it.
  // Each entry is the develop and the text layers before an edit.
  const history = signal<{ adjustments: Adjustments; layers: Layer[]; frame: CanvasSpec | null; templateId: string | null }[]>([]);
  const remember = () => history.set([...history().slice(-49), { adjustments: adjustments(), layers: layers(), frame: frameSpec(), templateId: activeTemplateId() }]);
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
      if (!assetId) return Promise.resolve([]);
      // Normalized crop maps the original to the preview thumbnail.
      const crop = a.crop;
      return sampleStudioInk({
        url: assetUrls.thumbnail(assetId, "large"),
        adjustments: developValues(a),
        crop: crop && { x: crop.x / size.width, y: crop.y / size.height, width: crop.width / size.width, height: crop.height / size.height },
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
    adjustments.set(last.adjustments);
    layers.set(last.layers);
    frameSpec.set(last.frame);
    activeTemplateId.set(last.templateId);
    history.set(past.slice(0, -1));
  }
  keymap.bind({ "mod+z": () => undo() });
  const set = (key: AdjustmentKey, value: number) => edit({ ...adjustments(), [key]: value });
  const changed = () => DEVELOP_GROUPS.some((group) => group.controls.some((control) => isModified(control, adjustments()[control.key]))) || adjustments().rotation !== 0 || adjustments().flipHorizontal || adjustments().flipVertical || adjustments().crop !== null;
  const transform = () => {
    const a = adjustments();
    return [{ rotate: `${a.rotation}deg` }, { scaleX: a.flipHorizontal ? -1 : 1 }, { scaleY: a.flipVertical ? -1 : 1 }];
  };
  // Chosen in JSX: a read in the body would re-run it on every change (ARCHITECTURE).
  return (
    <>
    {!props.assetId ? (
      <Empty icon="edited" title={t("studio.empty.sentence")} action={<Button label={t("studio.empty.action")} onPress={() => props.navigate("/assets")} />} />
    ) : (
    <View class="flex-1 flex-row gap-4">
      <View class="flex-1 items-center justify-center overflow-hidden rounded-lg bg-media-surround">
        {/* The frame, behind the photo at the framed output's size. */}
        {!cropping() && !before() && isCanvasActive(frameSpec()) ? (
          <View
            testID="studio-frame"
            style={{
              position: "absolute",
              width: view().outWidth,
              height: view().outHeight,
              backgroundColor: backgroundColor(frameSpec()!.background),
              borderRadius: frameSpec()!.outerRadius * Math.min(view().outWidth, view().outHeight),
            }}
            class={frameSpec()!.background.kind === "frosted" ? "bg-bg-sunken" : undefined}
          />
        ) : null}
        <View style={{ transform: transform(), marginLeft: cropping() ? 0 : view().shiftX, marginTop: cropping() ? 0 : view().shiftY }}>
          {/* The preview: the shader over the photo; "before" shows it untouched. */}
          {/* "Before" is the photo itself; the effect needs its own size (S9).
              A crop shows as the photo clipped to its box, scaled to fit. */}
          {before() ? (
            <Image src={assetUrls.thumbnail(props.assetId!, "large")} accessibilityElementsHidden style={{ width: frame().width, height: frame().height, objectFit: "contain" }} />
          ) : (
            <ShaderEffect testID="studio-preview" source={DEVELOP_WGSL} uniforms={developUniforms(adjustments())} style={{ width: view().width, height: view().height }}>
              <View style={{ width: view().width, height: view().height, overflow: "hidden", borderRadius: cropping() ? 0 : (frameSpec()?.innerRadius ?? 0) * Math.min(view().width, view().height) }}>
                <Image
                  src={assetUrls.thumbnail(props.assetId!, "large")}
                  accessibilityElementsHidden
                  style={{ position: "absolute", left: view().left, top: view().top, width: view().imageWidth, height: view().imageHeight }}
                />
              </View>
            </ShaderEffect>
          )}
          {cropping() && !before() ? (
            <CropOverlay
              source={source()}
              scale={frame().width / source().width}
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
          ) : null}
        </View>
        {/* Scrim, logos, and text sit over the framed output as the export draws
            them: scrim clipped inside photo corners, logos and text upright. */}
        {!cropping() && !before() ? (
          <View style={{ position: "absolute", width: view().outWidth, height: view().outHeight }}>
            {frameSpec()?.scrim ? (
              <Canvas
                testID="studio-scrim"
                style={{
                  position: "absolute",
                  left: view().photoLeft,
                  top: view().photoTop,
                  width: view().photoWidth,
                  height: view().photoHeight,
                  borderRadius: (frameSpec()?.innerRadius ?? 0) * Math.min(view().photoWidth, view().photoHeight),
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
            ) : null}
            <LogoOverlay layers={layers} width={view().outWidth} height={view().outHeight} onBegin={remember} onChange={layers.set} />
            <TextOverlay layers={layers} width={view().outWidth} height={view().outHeight} onBegin={remember} onChange={layers.set} />
          </View>
        ) : null}
      </View>
      {/* The panel scrolls: the Studio page does not (its preview fills the height). */}
      <Scroll class="w-80">
      <View class="gap-4 pb-6">
        <Heading level={2}>{t("studio.tab.develop")}</Heading>
        {/* The actions wrap under the heading rather than squeezing it. */}
        <View class="flex-row flex-wrap items-center gap-2">
          <IconButton
            label={t("studio.editor.beforeHold")}
            icon={<Icon name="lucide/eye" />}
            pressed={before()}
            onPress={() => before.set(!before())}
          />
          <IconButton label={t("studio.editor.undo")} icon={<Icon name="lucide/undo-2" />} disabled={history().length === 0} onPress={undo} />
          <Button
            size="sm"
            variant="ghost"
            label={t("studio.develop.resetAll")}
            disabled={!changed()}
            onPress={() => {
              aspect.set("free");
              edit({ ...DEFAULT_ADJUSTMENTS });
            }}
          />
          <Button size="sm" variant="secondary" leadingIcon="lucide/download" label={t("studio.editor.export")} disabled={!asset()} onPress={openExport} />
          <Button size="sm" variant="primary" label={t("studio.editor.save")} disabled={!asset() || !unsaved() || saving()} onPress={() => void save()} />
        </View>
        <View class="gap-2">
          <Text class="text-xs font-medium text-fg-muted">{t("studio.develop.geometry")}</Text>
          <View class="flex-row gap-1">
            <IconButton label={t("studio.develop.rotateLeft")} icon={<Icon name="lucide/rotate-ccw" />} onPress={() => edit({ ...adjustments(), rotation: (adjustments().rotation + 270) % 360 })} />
            <IconButton label={t("studio.develop.rotateRight")} icon={<Icon name="lucide/rotate-cw" />} onPress={() => edit({ ...adjustments(), rotation: (adjustments().rotation + 90) % 360 })} />
            <IconButton label={t("studio.develop.flipHorizontal")} icon={<Icon name="lucide/flip-horizontal-2" />} pressed={adjustments().flipHorizontal} onPress={() => edit({ ...adjustments(), flipHorizontal: !adjustments().flipHorizontal })} />
            <IconButton label={t("studio.develop.flipVertical")} icon={<Icon name="lucide/flip-vertical-2" />} pressed={adjustments().flipVertical} onPress={() => edit({ ...adjustments(), flipVertical: !adjustments().flipVertical })} />
          </View>
        </View>
        <View class="gap-2">
          <View class="flex-row items-center gap-2">
            <Text class="flex-1 text-xs font-medium text-fg-muted">{t("studio.tab.crop")}</Text>
            <IconButton label={t("studio.tab.crop")} icon={<Icon name="lucide/crop" />} pressed={cropping()} onPress={() => cropping.set(!cropping())} />
          </View>
          {cropping() ? <Text class="text-xs text-fg-muted">{t("studio.crop.hint")}</Text> : null}
          <Select
            label={t("studio.crop.aspect")}
            value={aspect()}
            onChange={(value) => setAspect(value ?? "free")}
            options={ASPECT_PRESETS.map((preset) => ({ value: preset.key, title: preset.key === "free" ? t("studio.crop.free") : preset.key === "original" ? t("studio.crop.original") : preset.label }))}
          />
          <Button
            size="sm"
            variant="ghost"
            label={t("studio.crop.reset")}
            disabled={!adjustments().crop}
            onPress={() => {
              aspect.set("free");
              edit({ ...adjustments(), crop: null });
            }}
          />
        </View>
        <FramePanel
          spec={frameSpec}
          activeTemplateId={activeTemplateId}
          exifAvailable={() => hasSufficientExif(frameExif())}
          onChange={editFrame}
          onApplyTemplate={applyTemplateById}
          onClearTemplate={clearTemplate}
        />
        <TextPanel layers={layers} onChange={editLayers} />
        {DEVELOP_GROUPS.map((group) => (
          <View class="gap-2">
            <Text class="text-xs font-medium text-fg-muted">{t(`studio.develop.${group.id}`)}</Text>
            {group.controls.map((control) => (
              <View class="gap-0.5">
                <View class="flex-row items-center">
                  <Text class="flex-1 text-sm text-fg">{t(`studio.develop.${control.key}`)}</Text>
                  <Text class={`text-xs ${isModified(control, adjustments()[control.key]) ? "text-fg" : "text-fg-subtle"}`}>
                    {control.step < 1 ? adjustments()[control.key].toFixed(2) : String(Math.round(adjustments()[control.key]))}
                  </Text>
                </View>
                <Slider label={t(`studio.develop.${control.key}`)} value={adjustments()[control.key]} min={control.min} max={control.max} step={control.step} onChange={(value) => set(control.key, value)} />
              </View>
            ))}
          </View>
        ))}
      </View>
      </Scroll>
    </View>
    )}
    <ExportDialog
      open={exportOpen()}
      settings={exportSettings}
      onChange={exportSettings.set}
      width={edited().width}
      height={edited().height}
      onExport={exportImage}
      onClose={() => exportOpen.set(false)}
    />
    </>
  );
}
