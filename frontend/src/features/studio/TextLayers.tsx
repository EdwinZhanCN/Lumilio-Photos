// Its hex values are image content colours (contract 6): the text's own colour.
// web/'s Studio text (TextPanel and TextOverlay), first slice: text layers over
// the photo, each a TextLayer of web/'s model (layers.ts) whose position and
// size are fractions of the edited image, so preview and export agree. The
// panel adds a layer and edits its text, size, colour, alignment, case and
// position, rotation, opacity, shadow and outline (as web/'s panel; a
// background block comes from frame presets, and is drawn when present), or
// removes it, with its family (web/'s seven bundled families), weight (the
// family's own), italic (where the family has it), letter spacing and line
// height; on the preview a layer is dragged into place. Han text is set in
// the CJK family and a weight snaps to a shipped one (web/'s resolveFont*),
// in the preview and the export alike. (web/'s
// depth is dropped by the owner, 2026-12-15.)
import { Image, PanResponder, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, IconButton, Icon } from "lumilio-ui";
import { SegmentedControl, Select, Slider, Switch } from "lumilio-ui/controls";
import { createTextLayer, DEFAULT_SHADOW, displayText, isLogoLayer, isTextLayer, type Layer, type LogoLayer, type TextLayer } from "./layers";
import { findFont, resolveFontFamily, resolveFontWeight, STUDIO_FONTS } from "./fonts";
import { logoDataUri, resolveLogoVariantForLayer } from "./logoRegistry";

const COLORS = ["#ffffff", "#000000", "#f5d76e", "#e74c3c", "#3498db"];

export function TextPanel(props: { layers: () => Layer[]; onChange: (layers: Layer[]) => void }) {
  const texts = () => props.layers().filter(isTextLayer);
  const update = (id: string, patch: Partial<TextLayer>) => props.onChange(props.layers().map((layer) => (layer.id === id && isTextLayer(layer) ? { ...layer, ...patch } : layer)));
  return (
    <View class="gap-2">
      <View class="flex-row items-center gap-2">
        <Text class="flex-1 text-xs font-medium text-fg-muted">{t("studio.tab.text")}</Text>
        <Button size="sm" variant="ghost" leadingIcon="lucide/plus" label={t("studio.text.add")} onPress={() => props.onChange([...props.layers(), createTextLayer({ text: t("studio.text.newLayer") })])} />
      </View>
      {texts().length === 0 ? <Text class="text-xs text-fg-muted">{t("studio.text.empty")}</Text> : null}
      {texts().map((layer, index) => (
        <View role="group" accessibilityLabel={`${t("studio.text.properties")} ${index + 1}`} class="gap-2 rounded-md border border-border p-2">
          <View class="flex-row items-end gap-2">
            <View class="flex-1">
              <Field label={t("studio.text.content")} value={layer.text} onChange={(text) => update(layer.id, { text })} />
            </View>
            <IconButton label={t("common.remove")} icon={<Icon name="lucide/trash-2" />} onPress={() => props.onChange(props.layers().filter((other) => other.id !== layer.id))} />
          </View>
          <Slider label={t("studio.text.size")} min={0.01} max={0.3} step={0.005} value={layer.font.size} onChange={(size) => update(layer.id, { font: { ...layer.font, size } })} />
          <Select
            label={t("studio.text.font")}
            value={layer.font.family}
            onChange={(family) => update(layer.id, { font: { ...layer.font, family: family ?? layer.font.family } })}
            options={STUDIO_FONTS.map((font) => ({ value: font.family, title: font.family }))}
          />
          <Select
            label={t("studio.text.weight")}
            value={String(resolveFontWeight(layer.font.family, layer.font.weight))}
            onChange={(weight) => update(layer.id, { font: { ...layer.font, weight: Number(weight ?? 400) } })}
            options={(findFont(layer.font.family) ?? STUDIO_FONTS[0]!).weights.map((weight) => ({ value: String(weight), title: String(weight) }))}
          />
          <Switch label={t("studio.text.italic")} checked={layer.font.italic} disabled={!(findFont(layer.font.family) ?? STUDIO_FONTS[0]!).hasItalic} onChange={(italic) => update(layer.id, { font: { ...layer.font, italic } })} />
          <Slider label={t("studio.text.tracking")} min={-0.1} max={0.5} step={0.01} value={layer.font.tracking} onChange={(tracking) => update(layer.id, { font: { ...layer.font, tracking } })} />
          <Slider label={t("studio.text.lineHeight")} min={0.8} max={2.5} step={0.05} value={layer.font.lineHeight} onChange={(lineHeight) => update(layer.id, { font: { ...layer.font, lineHeight } })} />
          <Select label={t("studio.text.color")} value={layer.fill.kind === "solid" ? layer.fill.color : COLORS[0]!} onChange={(color) => update(layer.id, { fill: { kind: "solid", color: color ?? COLORS[0]!, opacity: 1 } })} options={COLORS.map((color) => ({ value: color, title: color }))} />
          <SegmentedControl
            label={t("studio.text.align")}
            value={layer.align}
            onChange={(align) => update(layer.id, { align: align as TextLayer["align"] })}
            options={[
              { value: "left", title: t("studio.text.alignLeft") },
              { value: "center", title: t("studio.text.alignCenter") },
              { value: "right", title: t("studio.text.alignRight") },
            ]}
          />
          <SegmentedControl
            label={t("studio.text.case")}
            value={layer.textCase}
            onChange={(textCase) => update(layer.id, { textCase: textCase as TextLayer["textCase"] })}
            options={[
              { value: "none", title: t("studio.text.caseNone") },
              { value: "upper", title: t("studio.text.caseUpper") },
              { value: "lower", title: t("studio.text.caseLower") },
              { value: "title", title: t("studio.text.caseTitle") },
            ]}
          />
          <Slider label={t("studio.text.rotation")} min={-180} max={180} step={1} value={layer.rotation} onChange={(rotation) => update(layer.id, { rotation })} />
          <Slider label={t("studio.text.opacity")} min={0} max={1} step={0.05} value={layer.opacity} onChange={(opacity) => update(layer.id, { opacity })} />
          <Switch label={t("studio.text.shadow")} checked={layer.shadow !== null} onChange={(on) => update(layer.id, { shadow: on ? { ...DEFAULT_SHADOW } : null })} />
          <Switch label={t("studio.text.outline")} checked={layer.stroke !== null} onChange={(on) => update(layer.id, { stroke: on ? { color: "#000000", width: 0.003 } : null })} />
          <Slider label={t("studio.text.positionX")} min={0} max={1} step={0.01} value={layer.x} onChange={(x) => update(layer.id, { x })} />
          <Slider label={t("studio.text.positionY")} min={0} max={1} step={0.01} value={layer.y} onChange={(y) => update(layer.id, { y })} />
        </View>
      ))}
    </View>
  );
}

// Canvas shadowBlur is twice the standard deviation used by CSS drop-shadow.
function previewShadow(shadow: NonNullable<Layer["shadow"]>, width: number, logo = false) {
  const alpha = Math.round(255 * shadow.opacity).toString(16).padStart(2, "0");
  const color = /^#[0-9a-f]{6}$/i.test(shadow.color) ? shadow.color + alpha : shadow.color;
  return `${shadow.offsetX * width}px ${shadow.offsetY * width}px ${shadow.blur * width * (logo ? 0.5 : 1)}px ${color}`;
}

/** The brand logo layers drawn over the preview (width × height px); each is dragged into place. */
export function LogoOverlay(props: { layers: () => Layer[]; width: number; height: number; onBegin?: () => void; onChange: (layers: Layer[]) => void }) {
  const drag = (layer: LogoLayer) => {
    let start = { x: layer.x, y: layer.y };
    return PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onPanResponderGrant: () => {
        props.onBegin?.();
        const current = props.layers().find((other) => other.id === layer.id);
        if (current) start = { x: current.x, y: current.y };
      },
      onPanResponderMove: (_event, gesture) =>
        props.onChange(
          props.layers().map((other) =>
            other.id === layer.id ? { ...other, x: Math.min(1, Math.max(0, start.x + gesture.dx / props.width)), y: Math.min(1, Math.max(0, start.y + gesture.dy / props.height)) } : other,
          ),
        ),
    }).panHandlers;
  };
  return (
    <View testID="logo-overlay" style={{ position: "absolute", left: 0, top: 0, width: props.width, height: props.height }}>
      {props.layers()
        .filter(isLogoLayer)
        .map((layer) => {
          const resolved = resolveLogoVariantForLayer(layer);
          if (!resolved) return null;
          const widthPx = layer.size * props.width;
          const heightPx = widthPx / resolved.variant.aspect;
          const src = logoDataUri(resolved.svg);
          return (
            <View
              testID={`logo-layer-${layer.id}`}
              {...drag(layer)}
              style={{
                position: "absolute",
                left: layer.x * props.width - widthPx / 2,
                top: layer.y * props.height - heightPx / 2,
                width: widthPx,
                height: heightPx,
                opacity: layer.opacity,
                filter: layer.shadow ? `drop-shadow(${previewShadow(layer.shadow, props.width, true)})` : undefined,
                transform: [{ rotate: `${layer.rotation}deg` }],
              }}
            >
              <Image
                testID={`studio-logo-${layer.brand}-${layer.variant}`}
                src={src}
                accessibilityElementsHidden
                style={{ width: widthPx, height: heightPx, tintColor: layer.color ?? undefined }}
              />
            </View>
          );
        })}
    </View>
  );
}

/** The text layers drawn over the preview (width × height px); each is dragged into place. */
export function TextOverlay(props: { layers: () => Layer[]; width: number; height: number; onBegin?: () => void; onChange: (layers: Layer[]) => void }) {
  const drag = (layer: TextLayer) => {
    let start = { x: layer.x, y: layer.y };
    return PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onPanResponderGrant: () => {
        // One drag, one Undo: the state before it is remembered once.
        props.onBegin?.();
        const current = props.layers().find((other) => other.id === layer.id);
        if (current) start = { x: current.x, y: current.y };
      },
      onPanResponderMove: (_event, gesture) =>
        props.onChange(
          props.layers().map((other) =>
            other.id === layer.id ? { ...other, x: Math.min(1, Math.max(0, start.x + gesture.dx / props.width)), y: Math.min(1, Math.max(0, start.y + gesture.dy / props.height)) } : other,
          ),
        ),
    }).panHandlers;
  };
  return (
    <View testID="text-overlay" style={{ position: "absolute", left: 0, top: 0, width: props.width, height: props.height }}>
      {props.layers()
        .filter(isTextLayer)
        .map((layer) => {
          const fontPx = layer.font.size * props.width;
          const lines = Math.max(1, displayText(layer).split("\n").length);
          const boxHeight = fontPx * layer.font.lineHeight * lines;
          return (
            <View
              testID={`text-layer-${layer.id}`}
              {...drag(layer)}
              style={{ position: "absolute", left: layer.x * props.width - props.width / 2, top: layer.y * props.height - boxHeight / 2, width: props.width, height: boxHeight, justifyContent: "center", alignItems: layer.align === "left" ? "flex-start" : layer.align === "right" ? "flex-end" : "center", opacity: layer.opacity, transform: [{ rotate: `${layer.rotation}deg` }] }}
            >
              {/* The background block behind the text. Outlines remain export-only. */}
              <View
                style={
                  layer.background?.fill.kind === "solid"
                    ? {
                        backgroundColor: layer.background.fill.color,
                        opacity: layer.background.fill.opacity,
                        position: "absolute",
                        left: 0,
                        right: 0,
                        top: -layer.background.padding.top * fontPx,
                        bottom: -layer.background.padding.bottom * fontPx,
                      }
                    : { display: "none" }
                }
              />
              <Text
                style={{
                  color: layer.fill.kind === "solid" ? layer.fill.color : "#ffffff",
                  fontSize: fontPx,
                  lineHeight: fontPx * layer.font.lineHeight,
                  fontFamily: resolveFontFamily(layer.font.family, layer.text),
                  fontWeight: String(resolveFontWeight(resolveFontFamily(layer.font.family, layer.text), layer.font.weight)) as never,
                  fontStyle: layer.font.italic && findFont(resolveFontFamily(layer.font.family, layer.text))?.hasItalic ? "italic" : "normal",
                  letterSpacing: layer.font.tracking * fontPx,
                  textAlign: layer.align,
                  textShadow: layer.shadow ? previewShadow(layer.shadow, props.width) : undefined,
                }}
              >
                {displayText(layer)}
              </Text>
            </View>
          );
        })}
    </View>
  );
}
