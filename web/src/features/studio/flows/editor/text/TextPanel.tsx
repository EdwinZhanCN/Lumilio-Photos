import React from "react";
import type { TFunction } from "i18next";
import { AlignCenter, AlignLeft, AlignRight, Copy, Italic, Plus, Trash2 } from "lucide-react";
import { Button, cx, IconButton, Select, SegmentedControl, Switch, Textarea } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import type { DepthStatus } from "../StudioEditor";
import { STUDIO_FONTS } from "../../../model/fonts";
import {
  createTextLayer,
  DEFAULT_SHADOW,
  displayText,
  isTextLayer,
  type Layer,
  type TextAlign,
  type TextCase,
  type TextLayer,
} from "../../../model/layers";
import { ValueSlider } from "../../../components/ValueSlider";
import { ColorInput } from "../ColorInput";
import { PanelSection } from "../PanelSection";

type TextPanelProps = {
  layers: readonly Layer[];
  selectedLayerId: string | null;
  disabled?: boolean;
  onSelectLayer: (layerId: string | null) => void;
  onLayersChange: (next: Layer[]) => void;
  depthStatus: DepthStatus;
  depthFeather: number;
  depthUnavailableReason?: string;
  onGenerateDepth: () => void;
  onDepthFeatherChange: (value: number) => void;
};

function depthActionLabel(t: TFunction, status: DepthStatus): string {
  switch (status) {
    case "generating":
      return t("studio.depth.generating", { defaultValue: "Estimating…" });
    case "ready":
      return t("studio.depth.regenerate", { defaultValue: "Regenerate" });
    case "error":
      return t("studio.depth.retry", { defaultValue: "Retry" });
    default:
      return t("studio.depth.generate", { defaultValue: "Estimate depth" });
  }
}

/**
 * Text layers: the stack, and the properties of whichever one is selected.
 *
 * Logo layers appear in the stack but are not editable here: they are placed
 * by templates and carry no typography. Showing them keeps the stack honest
 * about draw order, which is what the list represents.
 */
export function TextPanel({
  layers,
  selectedLayerId,
  disabled = false,
  onSelectLayer,
  onLayersChange,
  depthStatus,
  depthFeather,
  depthUnavailableReason,
  onGenerateDepth,
  onDepthFeatherChange,
}: TextPanelProps): React.JSX.Element {
  const { t } = useI18n();
  const selected = layers.find((layer) => layer.id === selectedLayerId) ?? null;
  const depthReady = depthStatus === "ready";

  const replaceLayer = (next: TextLayer) =>
    onLayersChange(layers.map((layer) => (layer.id === next.id ? next : layer)));

  const addLayer = () => {
    const layer = createTextLayer({
      text: t("studio.text.newLayer", { defaultValue: "Your text" }),
      y: 0.85,
      shadow: { ...DEFAULT_SHADOW },
    });
    onLayersChange([...layers, layer]);
    onSelectLayer(layer.id);
  };

  const duplicateLayer = (layer: TextLayer) => {
    const copy = createTextLayer({ ...layer, y: Math.min(0.98, layer.y + 0.05) });
    onLayersChange([...layers, copy]);
    onSelectLayer(copy.id);
  };

  const removeLayer = (layerId: string) => {
    onLayersChange(layers.filter((layer) => layer.id !== layerId));
    if (selectedLayerId === layerId) onSelectLayer(null);
  };

  return (
    <>
      <PanelSection title={t("studio.text.layers", { defaultValue: "Layers" })} defaultOpen>
        <div className="flex flex-col gap-2">
          {layers.length === 0 ? (
            <p className="text-caption text-fg-subtle">
              {t("studio.text.empty", {
                defaultValue: "No text yet. Add a layer, or apply a frame preset.",
              })}
            </p>
          ) : (
            <ul className="flex flex-col gap-1">
              {layers.map((layer) => {
                const active = layer.id === selectedLayerId;
                const isText = isTextLayer(layer);
                return (
                  <li
                    key={layer.id}
                    className={cx(
                      "flex items-center gap-1 rounded-md border pl-2",
                      active ? "border-accent bg-hover" : "border-border",
                    )}
                  >
                    <button
                      type="button"
                      onClick={() => onSelectLayer(isText ? layer.id : null)}
                      disabled={disabled || !isText}
                      aria-pressed={active}
                      className="flex min-h-8 min-w-0 flex-1 cursor-pointer flex-col justify-center py-0.5 text-left disabled:cursor-default"
                    >
                      <span className="truncate text-body">
                        {isText
                          ? displayText(layer) ||
                            t("studio.text.untitled", { defaultValue: "Empty text" })
                          : layer.brand}
                      </span>
                      {isText ? null : (
                        <span className="truncate text-caption text-fg-subtle">
                          {layer.variant}
                        </span>
                      )}
                    </button>
                    {isText ? (
                      <IconButton
                        size="sm"
                        icon={<Copy />}
                        label={t("studio.text.duplicate", { defaultValue: "Duplicate" })}
                        disabled={disabled}
                        onClick={() => duplicateLayer(layer)}
                      />
                    ) : null}
                    <IconButton
                      size="sm"
                      icon={<Trash2 />}
                      label={t("common.delete", { defaultValue: "Delete" })}
                      disabled={disabled}
                      onClick={() => removeLayer(layer.id)}
                    />
                  </li>
                );
              })}
            </ul>
          )}
          <Button
            variant="outline"
            leadingIcon={<Plus />}
            disabled={disabled}
            onClick={addLayer}
            className="self-start"
          >
            {t("studio.text.add", { defaultValue: "Add text" })}
          </Button>
        </div>
      </PanelSection>

      {/* Scene depth: estimate once, then layers can sit behind nearer pixels. */}
      <PanelSection title={t("studio.depth.title", { defaultValue: "Scene depth" })}>
        <div className="flex flex-col gap-2">
          <p className="text-caption text-fg-subtle">
            {depthUnavailableReason ??
              (depthReady
                ? t("studio.depth.readyHint", {
                    defaultValue: "Lower a layer's Depth to tuck it behind nearer objects.",
                  })
                : t("studio.depth.hint", {
                    defaultValue: "Estimate depth to let text sit inside the scene.",
                  }))}
          </p>
          <Button
            variant="outline"
            className="self-start"
            pending={depthStatus === "generating"}
            disabled={disabled || Boolean(depthUnavailableReason)}
            onClick={onGenerateDepth}
          >
            {depthActionLabel(t, depthStatus)}
          </Button>
          {depthReady ? (
            <ValueSlider
              label={t("studio.depth.feather", { defaultValue: "Feather" })}
              value={depthFeather}
              defaultValue={0.08}
              min={0}
              max={0.4}
              step={0.01}
              modified={depthFeather !== 0.08}
              disabled={disabled}
              onChange={onDepthFeatherChange}
            />
          ) : null}
        </div>
      </PanelSection>

      {selected && isTextLayer(selected) ? (
        <PanelSection title={t("studio.text.properties", { defaultValue: "Text" })} defaultOpen>
          <TextLayerEditor
            layer={selected}
            disabled={disabled}
            depthReady={depthReady}
            onChange={replaceLayer}
          />
        </PanelSection>
      ) : null}
    </>
  );
}

const CASE_OPTIONS: TextCase[] = ["none", "upper", "lower", "title"];

/** Spelled out so the i18n extractor can see the keys; it cannot read a computed one. */
function caseLabel(t: TFunction, textCase: TextCase): string {
  switch (textCase) {
    case "upper":
      return t("studio.text.caseUpper", { defaultValue: "AA" });
    case "lower":
      return t("studio.text.caseLower", { defaultValue: "aa" });
    case "title":
      return t("studio.text.caseTitle", { defaultValue: "Ab" });
    default:
      return t("studio.text.caseNone", { defaultValue: "Aa" });
  }
}

function TextLayerEditor({
  layer,
  disabled,
  depthReady,
  onChange,
}: {
  layer: TextLayer;
  disabled: boolean;
  depthReady: boolean;
  onChange: (next: TextLayer) => void;
}): React.JSX.Element {
  const { t } = useI18n();
  const font = STUDIO_FONTS.find((f) => f.family === layer.font.family) ?? STUDIO_FONTS[0];

  const patch = (changes: Partial<TextLayer>) => onChange({ ...layer, ...changes });
  const patchFont = (changes: Partial<TextLayer["font"]>) =>
    onChange({ ...layer, font: { ...layer.font, ...changes } });

  const alignOptions: Array<{ value: TextAlign; icon: React.ReactNode; label: string }> = [
    {
      value: "left",
      icon: <AlignLeft />,
      label: t("studio.text.alignLeft", { defaultValue: "Align left" }),
    },
    {
      value: "center",
      icon: <AlignCenter />,
      label: t("studio.text.alignCenter", { defaultValue: "Align center" }),
    },
    {
      value: "right",
      icon: <AlignRight />,
      label: t("studio.text.alignRight", { defaultValue: "Align right" }),
    },
  ];

  return (
    <div className="flex flex-col gap-2">
      <Textarea
        value={layer.text}
        disabled={disabled}
        rows={2}
        onChange={(e) => patch({ text: e.target.value })}
        aria-label={t("studio.text.content", { defaultValue: "Text" })}
      />

      <div className="flex gap-2">
        <div className="min-w-0 flex-1">
          <Select
            value={layer.font.family}
            disabled={disabled}
            onValueChange={(family) => patchFont({ family })}
            aria-label={t("studio.text.font", { defaultValue: "Font" })}
            options={STUDIO_FONTS.map((option) => ({
              value: option.family,
              label: option.family,
            }))}
          />
        </div>
        <div className="w-24 shrink-0">
          <Select
            value={String(layer.font.weight)}
            disabled={disabled}
            onValueChange={(weight) => patchFont({ weight: Number(weight) })}
            aria-label={t("studio.text.weight", { defaultValue: "Weight" })}
            options={font.weights.map((weight) => ({
              value: String(weight),
              label: String(weight),
            }))}
          />
        </div>
        <IconButton
          variant="outline"
          icon={<Italic />}
          label={t("studio.text.italic", { defaultValue: "Italic" })}
          pressed={layer.font.italic}
          disabled={disabled || !font.hasItalic}
          onClick={() => patchFont({ italic: !layer.font.italic })}
        />
      </div>

      <div className="flex flex-wrap gap-2">
        <SegmentedControl
          aria-label={t("studio.text.align", { defaultValue: "Alignment" })}
          value={layer.align}
          disabled={disabled}
          onValueChange={(align) => patch({ align: align as TextAlign })}
          options={alignOptions.map((option) => ({
            value: option.value,
            icon: option.icon,
            label: <span className="sr-only">{option.label}</span>,
          }))}
        />
        <SegmentedControl
          aria-label={t("studio.text.case", { defaultValue: "Letter case" })}
          value={layer.textCase}
          disabled={disabled}
          onValueChange={(textCase) => patch({ textCase: textCase as TextCase })}
          options={CASE_OPTIONS.map((option) => ({
            value: option,
            label: caseLabel(t, option),
          }))}
        />
      </div>

      <ValueSlider
        label={t("studio.text.size", { defaultValue: "Size" })}
        value={layer.font.size}
        defaultValue={0.06}
        min={0.005}
        max={0.4}
        step={0.002}
        modified={layer.font.size !== 0.06}
        disabled={disabled}
        onChange={(size) => patchFont({ size })}
      />
      <ValueSlider
        label={t("studio.text.tracking", { defaultValue: "Letter spacing" })}
        value={layer.font.tracking}
        defaultValue={0}
        min={-0.1}
        max={0.6}
        step={0.01}
        modified={layer.font.tracking !== 0}
        disabled={disabled}
        onChange={(tracking) => patchFont({ tracking })}
      />
      <ValueSlider
        label={t("studio.text.lineHeight", { defaultValue: "Line height" })}
        value={layer.font.lineHeight}
        defaultValue={1.2}
        min={0.7}
        max={3}
        step={0.05}
        modified={layer.font.lineHeight !== 1.2}
        disabled={disabled}
        onChange={(lineHeight) => patchFont({ lineHeight })}
      />

      <div className="flex items-center justify-between gap-2 py-1">
        <span className="text-body text-fg-muted">
          {t("studio.text.color", { defaultValue: "Color" })}
        </span>
        <ColorInput
          value={layer.fill.kind === "solid" ? layer.fill.color : layer.fill.from}
          disabled={disabled}
          onChange={(color) => patch({ fill: { kind: "solid", color, opacity: 1 } })}
          aria-label={t("studio.text.color", { defaultValue: "Color" })}
        />
      </div>

      <Switch
        label={t("studio.text.shadow", { defaultValue: "Shadow" })}
        checked={layer.shadow !== null}
        disabled={disabled}
        onCheckedChange={(on) => patch({ shadow: on ? { ...DEFAULT_SHADOW } : null })}
      />
      <Switch
        label={t("studio.text.outline", { defaultValue: "Outline" })}
        checked={layer.stroke !== null}
        disabled={disabled}
        onCheckedChange={(on) => patch({ stroke: on ? { color: "#000000", width: 0.002 } : null })}
      />

      <ValueSlider
        label={t("studio.text.opacity", { defaultValue: "Opacity" })}
        value={layer.opacity}
        defaultValue={1}
        min={0}
        max={1}
        step={0.02}
        modified={layer.opacity !== 1}
        disabled={disabled}
        onChange={(opacity) => patch({ opacity })}
      />
      <ValueSlider
        label={t("studio.text.rotation", { defaultValue: "Rotation" })}
        value={layer.rotation}
        defaultValue={0}
        min={-180}
        max={180}
        step={1}
        unit="°"
        modified={layer.rotation !== 0}
        disabled={disabled}
        onChange={(rotation) => patch({ rotation })}
      />
      <ValueSlider
        label={t("studio.text.positionX", { defaultValue: "Horizontal" })}
        value={layer.x}
        defaultValue={0.5}
        min={0}
        max={1}
        step={0.005}
        modified={layer.x !== 0.5}
        disabled={disabled}
        onChange={(x) => patch({ x })}
      />
      <ValueSlider
        label={t("studio.text.positionY", { defaultValue: "Vertical" })}
        value={layer.y}
        defaultValue={0.5}
        min={0}
        max={1}
        step={0.005}
        modified={layer.y !== 0.5}
        disabled={disabled}
        onChange={(y) => patch({ y })}
      />
      {/* 1 = always in front; lower tucks the layer behind nearer scene pixels. */}
      <ValueSlider
        label={t("studio.text.depth", { defaultValue: "Depth" })}
        value={layer.zPosition}
        defaultValue={1}
        min={0}
        max={1}
        step={0.02}
        modified={layer.zPosition !== 1}
        disabled={disabled || !depthReady}
        onChange={(zPosition) => patch({ zPosition })}
      />
    </div>
  );
}
