// Its hex values are image content colours (contract 6): the text's own colour.
// web/'s Studio text: TextPanel (the layer stack, with the selected text
// layer's properties under it) and the layers drawn over the preview. A
// layer's position and size are fractions of the composed output, so preview
// and export agree. The stack lists logo layers too (placed by presets, no
// typography): they can be removed, not edited. In the Text tool a text layer
// on the photo is selected by pressing it and dragged into place. Han text is
// set in the CJK family and a weight snaps to a shipped one (web/'s
// resolveFont*), in the preview and the export alike. (web/'s scene depth and
// a layer's Depth are dropped by the owner, 2026-12-15.)
import { Image, PanResponder, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, ButtonGroup, Icon, IconButton, Pressable, TextArea } from "lumilio-ui";
import { SegmentedControl, Select, Switch } from "lumilio-ui/controls";
import { createTextLayer, DEFAULT_SHADOW, displayText, isLogoLayer, isTextLayer, type Layer, type LogoLayer, type TextAlign, type TextCase, type TextLayer } from "./layers";
import { findFont, resolveFontFamily, resolveFontWeight, STUDIO_FONTS } from "./fonts";
import { logoDataUri, resolveLogoVariantForLayer } from "./logoRegistry";
import { ColorRow, ColorWell, PanelSection, ValueSlider } from "./PanelParts";

type StudioFontWeight = "300" | "400" | "500" | "700" | "800" | "900";
const toFontWeight = (weight: number): StudioFontWeight => {
  switch (weight) {
    case 300:
      return "300";
    case 500:
      return "500";
    case 700:
      return "700";
    case 800:
      return "800";
    case 900:
      return "900";
    default:
      return "400";
  }
};

function caseLabel(textCase: TextCase): string {
  switch (textCase) {
    case "upper":
      return t("studio.text.caseUpper");
    case "lower":
      return t("studio.text.caseLower");
    case "title":
      return t("studio.text.caseTitle");
    default:
      return t("studio.text.caseNone");
  }
}

const ALIGNS: { value: TextAlign; icon: "lucide/text-align-start" | "lucide/text-align-center" | "lucide/text-align-end"; label: () => string }[] = [
  { value: "left", icon: "lucide/text-align-start", label: () => t("studio.text.alignLeft") },
  { value: "center", icon: "lucide/text-align-center", label: () => t("studio.text.alignCenter") },
  { value: "right", icon: "lucide/text-align-end", label: () => t("studio.text.alignRight") },
];

/** The selected text layer's properties (web/'s TextLayerEditor). */
function TextLayerEditor(props: { layer: () => TextLayer; onChange: (next: TextLayer) => void }) {
  const layer = () => props.layer();
  const font = () => findFont(layer().font.family) ?? STUDIO_FONTS[0]!;
  const patch = (changes: Partial<TextLayer>) => props.onChange({ ...layer(), ...changes });
  const patchFont = (changes: Partial<TextLayer["font"]>) => props.onChange({ ...layer(), font: { ...layer().font, ...changes } });
  return (
    <View class="gap-2">
      {/* web/'s Textarea changes the layer as it is typed; lumilio-ui's
          TextArea commits when the focus leaves it (one Undo step). */}
      <TextArea label={t("studio.text.content")} value={layer().text} rows={2} onCommit={(text) => patch({ text })} />
      <View class="flex-row items-center gap-2">
        <View class="min-w-0 flex-1">
          <Select
            label={t("studio.text.font")}
            value={layer().font.family}
            onChange={(family) => patchFont({ family: family ?? layer().font.family })}
            options={STUDIO_FONTS.map((option) => ({ value: option.family, title: option.family }))}
          />
        </View>
        <View class="w-24 shrink-0">
          <Select
            label={t("studio.text.weight")}
            value={String(resolveFontWeight(layer().font.family, layer().font.weight))}
            onChange={(weight) => patchFont({ weight: Number(weight ?? 400) })}
            options={font().weights.map((weight) => ({ value: String(weight), title: String(weight) }))}
          />
        </View>
        <IconButton
          variant="outline"
          icon={<Icon name="lucide/italic" />}
          label={t("studio.text.italic")}
          pressed={layer().font.italic}
          disabled={!font().hasItalic}
          onPress={() => patchFont({ italic: !layer().font.italic })}
        />
      </View>
      <View class="flex-row flex-wrap items-center gap-2">
        {/* web/'s alignment SegmentedControl shows icons; lumilio-ui's takes
            titles only, so the three are pressed icon toggles in a group. */}
        <ButtonGroup label={t("studio.text.align")}>
          {ALIGNS.map((option) => (
            <IconButton size="sm" icon={<Icon name={option.icon} />} label={option.label()} pressed={layer().align === option.value} onPress={() => patch({ align: option.value })} />
          ))}
        </ButtonGroup>
        <SegmentedControl
          label={t("studio.text.case")}
          value={layer().textCase}
          onChange={(textCase) => patch({ textCase: textCase as TextCase })}
          options={(["none", "upper", "lower", "title"] as TextCase[]).map((option) => ({ value: option, title: caseLabel(option) }))}
        />
      </View>
      <ValueSlider
        label={t("studio.text.size")}
        value={layer().font.size}
        defaultValue={0.06}
        min={0.005}
        max={0.4}
        step={0.002}
        modified={layer().font.size !== 0.06}
        onChange={(size) => patchFont({ size })}
      />
      <ValueSlider
        label={t("studio.text.tracking")}
        value={layer().font.tracking}
        defaultValue={0}
        min={-0.1}
        max={0.6}
        step={0.01}
        modified={layer().font.tracking !== 0}
        onChange={(tracking) => patchFont({ tracking })}
      />
      <ValueSlider
        label={t("studio.text.lineHeight")}
        value={layer().font.lineHeight}
        defaultValue={1.2}
        min={0.7}
        max={3}
        step={0.05}
        modified={layer().font.lineHeight !== 1.2}
        onChange={(lineHeight) => patchFont({ lineHeight })}
      />
      <ColorRow label={t("studio.text.color")}>
        <ColorWell
          label={t("studio.text.color")}
          value={layer().fill.kind === "solid" ? (layer().fill as { color: string }).color : (layer().fill as { from: string }).from}
          onChange={(color) => patch({ fill: { kind: "solid", color, opacity: 1 } })}
        />
      </ColorRow>
      <Switch label={t("studio.text.shadow")} checked={layer().shadow !== null} onChange={(on) => patch({ shadow: on ? { ...DEFAULT_SHADOW } : null })} />
      <Switch label={t("studio.text.outline")} checked={layer().stroke !== null} onChange={(on) => patch({ stroke: on ? { color: "#000000", width: 0.002 } : null })} />
      <ValueSlider label={t("studio.text.opacity")} value={layer().opacity} defaultValue={1} min={0} max={1} step={0.02} modified={layer().opacity !== 1} onChange={(opacity) => patch({ opacity })} />
      <ValueSlider
        label={t("studio.text.rotation")}
        value={layer().rotation}
        defaultValue={0}
        min={-180}
        max={180}
        step={1}
        unit="°"
        modified={layer().rotation !== 0}
        onChange={(rotation) => patch({ rotation })}
      />
      <ValueSlider label={t("studio.text.positionX")} value={layer().x} defaultValue={0.5} min={0} max={1} step={0.005} modified={layer().x !== 0.5} onChange={(x) => patch({ x })} />
      <ValueSlider label={t("studio.text.positionY")} value={layer().y} defaultValue={0.5} min={0} max={1} step={0.005} modified={layer().y !== 0.5} onChange={(y) => patch({ y })} />
    </View>
  );
}

/** web/'s TextPanel: the layer stack, and the properties of the selected text layer. */
export function TextPanel(props: { layers: () => Layer[]; selectedId: () => string | null; onSelect: (id: string | null) => void; onChange: (layers: Layer[]) => void }) {
  const selected = () => {
    const layer = props.layers().find((other) => other.id === props.selectedId());
    return layer && isTextLayer(layer) ? layer : null;
  };
  const add = () => {
    const layer = createTextLayer({ text: t("studio.text.newLayer"), y: 0.85, shadow: { ...DEFAULT_SHADOW } });
    props.onChange([...props.layers(), layer]);
    props.onSelect(layer.id);
  };
  // web/ spreads the whole layer into createTextLayer, id included, so its
  // copy shares the original's id; the copy gets an id of its own here.
  const duplicate = (layer: TextLayer) => {
    const { id: _id, type: _type, ...rest } = layer;
    const copy = createTextLayer({ ...rest, y: Math.min(0.98, layer.y + 0.05) });
    props.onChange([...props.layers(), copy]);
    props.onSelect(copy.id);
  };
  const remove = (id: string) => {
    props.onChange(props.layers().filter((layer) => layer.id !== id));
    if (props.selectedId() === id) props.onSelect(null);
  };
  return (
    <>
      <PanelSection title={t("studio.text.layers")} defaultOpen last={!selected()}>
        <View class="gap-2">
          <If when={props.layers().length > 0} else={<Text class="text-xs text-fg-subtle">{t("studio.text.empty")}</Text>}>
            <View web={{ element: "ul" }} accessibilityLabel={t("studio.text.layers")} class="gap-1">
              <Each of={props.layers()} key={(layer) => layer.id}>
                {(layer) => (
                  <View web={{ element: "li" }} class={`flex-row items-center gap-1 rounded-md border pl-2 ${props.selectedId() === layer().id ? "border-accent bg-hover" : "border-border"}`}>
                    <Pressable
                      label={isTextLayer(layer()) ? displayText(layer() as TextLayer) || t("studio.text.untitled") : (layer() as LogoLayer).brand}
                      pressed={props.selectedId() === layer().id}
                      disabled={!isTextLayer(layer())}
                      onPress={() => props.onSelect(layer().id)}
                      class="min-h-8 min-w-0 flex-1 justify-center py-0.5"
                    >
                      <Text class="truncate text-sm text-fg">{isTextLayer(layer()) ? displayText(layer() as TextLayer) || t("studio.text.untitled") : (layer() as LogoLayer).brand}</Text>
                      <If when={isLogoLayer(layer())}>
                        <Text class="truncate text-xs text-fg-subtle">{(layer() as LogoLayer).variant}</Text>
                      </If>
                    </Pressable>
                    <If when={isTextLayer(layer())}>
                      <IconButton size="sm" icon={<Icon name="lucide/copy" />} label={t("studio.text.duplicate")} onPress={() => duplicate(layer() as TextLayer)} />
                    </If>
                    <IconButton size="sm" icon={<Icon name="lucide/trash-2" />} label={t("common.delete")} onPress={() => remove(layer().id)} />
                  </View>
                )}
              </Each>
            </View>
          </If>
          <View class="self-start">
            <Button variant="secondary" leadingIcon="lucide/plus" label={t("studio.text.add")} onPress={add} />
          </View>
        </View>
      </PanelSection>
      <If when={selected()}>
        {(layer) => (
          <PanelSection title={t("studio.text.properties")} defaultOpen last>
            <TextLayerEditor layer={layer} onChange={(next) => props.onChange(props.layers().map((other) => (other.id === next.id ? next : other)))} />
          </PanelSection>
        )}
      </If>
    </>
  );
}

// Canvas shadowBlur is twice the standard deviation used by CSS drop-shadow.
function previewShadow(shadow: NonNullable<Layer["shadow"]>, width: number, logo = false) {
  const alpha = Math.round(255 * shadow.opacity)
    .toString(16)
    .padStart(2, "0");
  const color = /^#[0-9a-f]{6}$/i.test(shadow.color) ? shadow.color + alpha : shadow.color;
  return `${shadow.offsetX * width}px ${shadow.offsetY * width}px ${shadow.blur * width * (logo ? 0.5 : 1)}px ${color}`;
}

/** The brand logo layers drawn over the preview (width × height px). As in web/, a mark is placed by its preset, not dragged. */
export function LogoOverlay(props: { layers: () => Layer[]; width: number; height: number; decorative?: boolean }) {
  return (
    <View testID={props.decorative ? undefined : "logo-overlay"} style={{ position: "absolute", left: 0, top: 0, width: props.width, height: props.height }}>
      <Each of={props.layers().filter(isLogoLayer)} key={(layer) => layer.id}>
        {(layer) => {
          const resolved = () => resolveLogoVariantForLayer(layer());
          const widthPx = () => layer().size * props.width;
          const heightPx = () => widthPx() / (resolved()?.variant.aspect ?? 1);
          return (
            <If when={resolved()}>
              <View
                testID={props.decorative ? undefined : `logo-layer-${layer().id}`}
                style={{
                  position: "absolute",
                  left: layer().x * props.width - widthPx() / 2,
                  top: layer().y * props.height - heightPx() / 2,
                  width: widthPx(),
                  height: heightPx(),
                  opacity: layer().opacity,
                  filter: layer().shadow ? `drop-shadow(${previewShadow(layer().shadow!, props.width, true)})` : undefined,
                  transform: [{ rotate: `${layer().rotation}deg` }],
                }}
              >
                <Image
                  testID={props.decorative ? undefined : `studio-logo-${layer().brand}-${layer().variant}`}
                  src={logoDataUri(resolved()!.svg)}
                  accessibilityElementsHidden
                  style={{ width: widthPx(), height: heightPx(), tintColor: layer().color ?? undefined }}
                />
              </View>
            </If>
          );
        }}
      </Each>
    </View>
  );
}

/**
 * The text layers drawn over the preview (width × height px). In the Text
 * tool (`interactive`) pressing a layer selects it, the selected one is
 * outlined in the accent, and a drag moves it (one drag, one Undo).
 */
export function TextOverlay(props: {
  layers: () => Layer[];
  width: number;
  height: number;
  /** A preset preview: no test ids, no gestures. */
  decorative?: boolean;
  interactive?: boolean;
  selectedId?: string | null;
  onSelect?: (id: string) => void;
  onBegin?: () => void;
  onChange?: (layers: Layer[]) => void;
}) {
  const drag = (id: string) => {
    let start = { x: 0.5, y: 0.5 };
    return PanResponder.create({
      onStartShouldSetPanResponder: () => Boolean(props.interactive),
      onPanResponderGrant: () => {
        props.onSelect?.(id);
        props.onBegin?.();
        const current = props.layers().find((other) => other.id === id);
        if (current) start = { x: current.x, y: current.y };
      },
      onPanResponderMove: (_event, gesture) =>
        props.onChange?.(
          props
            .layers()
            .map((other) =>
              other.id === id ? { ...other, x: Math.min(1, Math.max(0, start.x + gesture.dx / props.width)), y: Math.min(1, Math.max(0, start.y + gesture.dy / props.height)) } : other,
            ),
        ),
    }).panHandlers;
  };
  return (
    <View testID={props.decorative ? undefined : "text-overlay"} style={{ position: "absolute", left: 0, top: 0, width: props.width, height: props.height }}>
      <Each of={props.layers().filter(isTextLayer)} key={(layer) => layer.id}>
        {(layer) => {
          const fontPx = () => layer().font.size * props.width;
          const lines = () => Math.max(1, displayText(layer()).split("\n").length);
          const boxHeight = () => fontPx() * layer().font.lineHeight * lines();
          const family = () => resolveFontFamily(layer().font.family, layer().text);
          const handlers = props.decorative ? {} : drag(untracked(() => layer().id));
          return (
            <View
              style={{
                position: "absolute",
                left: layer().x * props.width - props.width / 2,
                top: layer().y * props.height - boxHeight() / 2,
                width: props.width,
                height: boxHeight(),
                justifyContent: "center",
                alignItems: layer().align === "left" ? "flex-start" : layer().align === "right" ? "flex-end" : "center",
                opacity: layer().opacity,
                transform: [{ rotate: `${layer().rotation}deg` }],
              }}
            >
              {/* The background block behind the text. Outlines remain export-only. */}
              <View
                style={
                  layer().background?.fill.kind === "solid"
                    ? {
                        backgroundColor: (layer().background!.fill as { color: string }).color,
                        opacity: (layer().background!.fill as { opacity: number }).opacity,
                        position: "absolute",
                        left: 0,
                        right: 0,
                        top: -layer().background!.padding.top * fontPx(),
                        bottom: -layer().background!.padding.bottom * fontPx(),
                      }
                    : { display: "none" }
                }
              />
              <View
                testID={props.decorative ? undefined : `text-layer-${layer().id}`}
                {...handlers}
                class={props.interactive && props.selectedId === layer().id ? "rounded-sm outline-2 outline-accent" : undefined}
              >
                <Text
                  style={{
                    color: layer().fill.kind === "solid" ? (layer().fill as { color: string }).color : "#ffffff",
                    fontSize: fontPx(),
                    lineHeight: fontPx() * layer().font.lineHeight,
                    fontFamily: family(),
                    fontWeight: toFontWeight(resolveFontWeight(family(), layer().font.weight)),
                    fontStyle: layer().font.italic && findFont(family())?.hasItalic ? "italic" : "normal",
                    letterSpacing: layer().font.tracking * fontPx(),
                    textAlign: layer().align,
                    textShadow: layer().shadow ? previewShadow(layer().shadow!, props.width) : undefined,
                  }}
                >
                  {displayText(layer())}
                </Text>
              </View>
            </View>
          );
        }}
      </Each>
    </View>
  );
}
