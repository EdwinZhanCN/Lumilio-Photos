// Its hex colours are image content colours (contract 6): the frame's own colour.
// web/'s Frame tool: Presets (web/'s TemplateGrid, a preview of this photo per
// template, grouped by family, the chosen one in the accent ring; Remove
// frame) and Border (web/'s CanvasControls: background kind, an even width
// plus extra at the bottom, colours, corners, vignette, Reset border). A
// preset writes a canvas and layers; the border controls edit that canvas.
import { computed, Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, LabelText, Pressable } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { backgroundColor, DEFAULT_CANVAS, DEFAULT_FROSTED_BACKGROUND, resolveCanvasGeometry, type CanvasBackground, type CanvasSpec } from "./canvasSpec";
import { expandTemplate } from "./expandTemplate";
import type { FrameExif } from "./frameExif";
import type { FrameTemplate, TemplateFamily } from "./frameTemplate";
import { FRAME_TEMPLATES } from "./frameTemplates";
import { ColorRow, ColorWell, PanelSection, ValueSlider } from "./PanelParts";
import { LogoOverlay, TextOverlay } from "./TextLayers";

const FAMILY_ORDER: TemplateFamily[] = ["bar", "margin", "editorial", "overlay", "dual", "vertical"];

function familyLabel(family: TemplateFamily): string {
  switch (family) {
    case "bar":
      return t("studio.frame.family.bar");
    case "margin":
      return t("studio.frame.family.margin");
    case "editorial":
      return t("studio.frame.family.editorial");
    case "overlay":
      return t("studio.frame.family.overlay");
    case "dual":
      return t("studio.frame.family.dual");
    case "vertical":
      return t("studio.frame.family.vertical");
  }
}

/** The two columns of web/'s `grid-cols-2`. */
function pairs<T>(items: readonly T[]): (T | null)[][] {
  const rows: (T | null)[][] = [];
  for (let i = 0; i < items.length; i += 2) rows.push([items[i]!, items[i + 1] ?? null]);
  return rows;
}

/**
 * A template drawn small over this photo: its border, background and layers
 * laid out as the stage lays them out. web/ rasterizes the developed photo;
 * this shows the photo as it is, filling the photo's box, and leaves out the
 * scrim.
 */
function TemplatePreview(props: { template: FrameTemplate; photo: () => { width: number; height: number }; exif: () => FrameExif; src: string }) {
  const tile = signal({ width: 0, height: 0 });
  const expanded = computed(() => expandTemplate(props.template, { photoWidth: props.photo().width, photoHeight: props.photo().height, exif: props.exif() }));
  const geometry = computed(() => {
    const photo = props.photo();
    const canvas = expanded().canvas;
    const g = resolveCanvasGeometry(photo.width, photo.height, canvas);
    const box = tile();
    const scale = box.width > 0 && box.height > 0 ? Math.min(box.width / g.outWidth, box.height / g.outHeight) : 0;
    return {
      outWidth: g.outWidth * scale,
      outHeight: g.outHeight * scale,
      photoX: g.photoX * scale,
      photoY: g.photoY * scale,
      photoWidth: photo.width * scale,
      photoHeight: photo.height * scale,
      outerRadius: canvas.outerRadius * Math.min(g.outWidth, g.outHeight) * scale,
      innerRadius: canvas.innerRadius * Math.min(photo.width, photo.height) * scale,
    };
  });
  return (
    <View
      accessibilityElementsHidden
      class="w-full items-center justify-center overflow-hidden rounded-sm bg-canvas"
      style={{ aspectRatio: 4 / 3 }}
      onLayout={(e) => tile.set({ width: e.bounds.size.width, height: e.bounds.size.height })}
    >
      <If when={tile().width > 0}>
        <View
          class={expanded().canvas.background.kind === "frosted" ? "overflow-hidden bg-bg-sunken" : "overflow-hidden"}
          style={{ width: geometry().outWidth, height: geometry().outHeight, backgroundColor: backgroundColor(expanded().canvas.background), borderRadius: geometry().outerRadius }}
        >
          <Image
            src={props.src}
            accessibilityElementsHidden
            style={{
              position: "absolute",
              left: geometry().photoX,
              top: geometry().photoY,
              width: geometry().photoWidth,
              height: geometry().photoHeight,
              borderRadius: geometry().innerRadius,
              objectFit: "cover",
            }}
          />
          <LogoOverlay layers={() => expanded().layers} width={geometry().outWidth} height={geometry().outHeight} decorative />
          <TextOverlay layers={() => expanded().layers} width={geometry().outWidth} height={geometry().outHeight} decorative />
        </View>
      </If>
    </View>
  );
}

function TemplateGrid(props: {
  activeTemplateId: () => string | null;
  photo: () => { width: number; height: number };
  exif: () => FrameExif;
  src: string;
  onSelect: (templateId: string) => void;
}) {
  return (
    <View class="gap-4">
      {FAMILY_ORDER.map((family) => (
        <View role="group" accessibilityLabel={familyLabel(family)} class="gap-2">
          <LabelText role="header" accessibilityLevel={4}>
            {familyLabel(family)}
          </LabelText>
          {pairs(FRAME_TEMPLATES.filter((template) => template.family === family)).map((row) => (
            <View class="flex-row gap-2">
              {row.map((template) =>
                template ? (
                  <View class="min-w-0 flex-1">
                    <Pressable
                      label={t(template.nameKey)}
                      pressed={props.activeTemplateId() === template.id}
                      onPress={() => props.onSelect(template.id)}
                      class={`gap-1 rounded-sm ${props.activeTemplateId() === template.id ? "outline-2 outline-offset-2 outline-accent" : ""}`}
                    >
                      <TemplatePreview template={template} photo={props.photo} exif={props.exif} src={props.src} />
                      <Text class={`truncate text-xs ${props.activeTemplateId() === template.id ? "font-medium text-fg" : "text-fg-muted"}`}>{t(template.nameKey)}</Text>
                    </Pressable>
                  </View>
                ) : (
                  <View class="min-w-0 flex-1" />
                ),
              )}
            </View>
          ))}
        </View>
      ))}
    </View>
  );
}

/** web/'s CanvasControls: the border's width, colours, corners and vignette. */
function CanvasControls(props: { canvas: () => CanvasSpec; onChange: (next: CanvasSpec) => void }) {
  const canvas = () => props.canvas();
  // The even border is what the three non-bottom sides agree on; the bottom
  // extra is how much further the bottom band reaches.
  const even = () => Math.min(canvas().pad.top, canvas().pad.left, canvas().pad.right);
  const extra = () => Math.max(0, canvas().pad.bottom - even());
  const setBackground = (background: CanvasBackground) => props.onChange({ ...canvas(), background });
  const solid = () => (canvas().background.kind === "solid" ? (canvas().background as Extract<CanvasBackground, { kind: "solid" }>) : null);
  const gradient = () => (canvas().background.kind === "gradient" ? (canvas().background as Extract<CanvasBackground, { kind: "gradient" }>) : null);
  const frosted = () => (canvas().background.kind === "frosted" ? (canvas().background as Extract<CanvasBackground, { kind: "frosted" }>) : null);
  return (
    <View>
      <ValueSlider
        label={t("studio.frame.padding")}
        value={even()}
        defaultValue={0}
        min={0}
        max={0.3}
        step={0.005}
        modified={even() > 0}
        onChange={(value) => props.onChange({ ...canvas(), pad: { top: value, left: value, right: value, bottom: value + extra() } })}
      />
      <ValueSlider
        label={t("studio.frame.bottomExtra")}
        value={extra()}
        defaultValue={0}
        min={0}
        max={0.4}
        step={0.005}
        modified={extra() > 0}
        onChange={(value) => props.onChange({ ...canvas(), pad: { ...canvas().pad, bottom: even() + value } })}
      />
      <If when={solid()}>
        {(bg) => (
          <ColorRow label={t("studio.frame.color")}>
            <ColorWell label={t("studio.frame.color")} value={bg().color} onChange={(color) => setBackground({ kind: "solid", color })} />
          </ColorRow>
        )}
      </If>
      <If when={gradient()}>
        {(bg) => (
          <>
            <ColorRow label={t("studio.frame.gradientStops")}>
              <ColorWell label={t("studio.frame.gradientFrom")} value={bg().from} onChange={(from) => setBackground({ ...bg(), from })} />
              <ColorWell label={t("studio.frame.gradientTo")} value={bg().to} onChange={(to) => setBackground({ ...bg(), to })} />
            </ColorRow>
            <ValueSlider
              label={t("studio.frame.gradientAngle")}
              value={bg().angle}
              defaultValue={180}
              min={0}
              max={360}
              step={1}
              unit="°"
              modified={bg().angle !== 180}
              onChange={(angle) => setBackground({ ...bg(), angle })}
            />
          </>
        )}
      </If>
      <If when={frosted()}>
        {(bg) => (
          <>
            <ValueSlider
              label={t("studio.frame.blur")}
              value={bg().blur}
              defaultValue={0.06}
              min={0}
              max={0.2}
              step={0.005}
              modified={bg().blur !== 0.06}
              onChange={(blur) => setBackground({ ...bg(), blur })}
            />
            <ValueSlider
              label={t("studio.frame.brightness")}
              value={bg().brightness}
              defaultValue={-0.16}
              min={-1}
              max={1}
              step={0.02}
              modified={bg().brightness !== -0.16}
              onChange={(brightness) => setBackground({ ...bg(), brightness })}
            />
          </>
        )}
      </If>
      <ValueSlider
        label={t("studio.frame.innerRadius")}
        value={canvas().innerRadius}
        defaultValue={0}
        min={0}
        max={0.2}
        step={0.005}
        modified={canvas().innerRadius > 0}
        onChange={(innerRadius) => props.onChange({ ...canvas(), innerRadius })}
      />
      <ValueSlider
        label={t("studio.frame.outerRadius")}
        value={canvas().outerRadius}
        defaultValue={0}
        min={0}
        max={0.2}
        step={0.005}
        modified={canvas().outerRadius > 0}
        onChange={(outerRadius) => props.onChange({ ...canvas(), outerRadius })}
      />
      <ValueSlider
        label={t("studio.frame.vignette")}
        value={canvas().vignette}
        defaultValue={0}
        min={0}
        max={1}
        step={0.02}
        modified={canvas().vignette > 0}
        onChange={(vignette) => props.onChange({ ...canvas(), vignette })}
      />
    </View>
  );
}

export function FramePanel(props: {
  spec: () => CanvasSpec | null;
  activeTemplateId: () => string | null;
  exifAvailable: () => boolean;
  exif: () => FrameExif;
  /** The edited photo's size (the crop, turned), which the presets frame. */
  photo: () => { width: number; height: number };
  /** The photo the previews show. */
  src: string;
  onChange: (spec: CanvasSpec | null) => void;
  onApplyTemplate: (templateId: string) => void;
  onClearTemplate: () => void;
}) {
  const spec = () => props.spec() ?? DEFAULT_CANVAS;
  const chooseBackground = (kind: string) =>
    props.onChange({
      ...spec(),
      background:
        kind === "gradient" ? { kind: "gradient", from: "#ffffff", to: "#d4d4d4", angle: 180 } : kind === "frosted" ? { ...DEFAULT_FROSTED_BACKGROUND } : { kind: "solid", color: "#ffffff" },
    });
  return (
    <>
      <PanelSection title={t("studio.frame.templates")} modified={props.activeTemplateId() !== null} defaultOpen>
        <View class="gap-3">
          <If when={!props.exifAvailable()}>
            <Text class="text-xs text-fg-subtle">{t("studio.frame.noExif")}</Text>
          </If>
          <TemplateGrid activeTemplateId={props.activeTemplateId} photo={props.photo} exif={props.exif} src={props.src} onSelect={props.onApplyTemplate} />
          <If when={props.activeTemplateId()}>
            <View class="self-start">
              <Button variant="ghost" label={t("studio.frame.clear")} onPress={props.onClearTemplate} />
            </View>
          </If>
        </View>
      </PanelSection>
      <PanelSection title={t("studio.frame.border")} modified={props.spec() !== null} last>
        <View class="gap-2">
          <SegmentedControl
            label={t("studio.frame.background")}
            value={spec().background.kind}
            onChange={chooseBackground}
            options={[
              { value: "solid", title: t("studio.frame.solid") },
              { value: "gradient", title: t("studio.frame.gradient") },
              { value: "frosted", title: t("studio.frame.frosted") },
            ]}
          />
          <CanvasControls canvas={spec} onChange={props.onChange} />
          {/* web/'s Reset border writes the default canvas, which still counts
              as a change; null is the frame actually gone. */}
          <View class="mt-1 self-start">
            <Button variant="ghost" label={t("studio.frame.resetBorder")} disabled={props.spec() === null} onPress={() => props.onChange(null)} />
          </View>
        </View>
      </PanelSection>
    </>
  );
}
