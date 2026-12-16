// Its hex colours are image content colours (contract 6): the frame's own colour.
// web/'s Frame tab: presets by family plus border controls (padding, solid/
// gradient/frosted background, corners, vignette, and Reset border).
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { SegmentedControl, Select, Slider } from "lumilio-ui/controls";
import { DEFAULT_CANVAS, DEFAULT_FROSTED_BACKGROUND, type CanvasBackground, type CanvasSpec } from "./canvasSpec";
import type { TemplateFamily } from "./frameTemplate";
import { FRAME_TEMPLATES } from "./frameTemplates";

const COLORS = ["#ffffff", "#000000", "#f2efe9", "#2b2b2b"];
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

export function FramePanel(props: {
  spec: () => CanvasSpec | null;
  activeTemplateId: () => string | null;
  exifAvailable: () => boolean;
  onChange: (spec: CanvasSpec | null) => void;
  onApplyTemplate: (templateId: string) => void;
  onClearTemplate: () => void;
}) {
  const spec = () => props.spec() ?? DEFAULT_CANVAS;
  // web/'s CanvasControls: one width for every side, plus an extra at the bottom.
  const even = () => Math.min(spec().pad.top, spec().pad.left, spec().pad.right);
  const extra = () => Math.max(0, spec().pad.bottom - even());
  const setBackground = (background: CanvasBackground) => props.onChange({ ...spec(), background });
  const setPad = (width: number, bottomExtra: number) => props.onChange({ ...spec(), pad: { top: width, left: width, right: width, bottom: width + bottomExtra } });
  return (
    <View class="gap-3">
      <View role="group" accessibilityLabel={t("studio.frame.templates")} class="gap-2">
        <Text class="text-xs font-medium text-fg-muted">{t("studio.frame.templates")}</Text>
        {!props.exifAvailable() ? <Text class="text-xs text-fg-muted">{t("studio.frame.noExif")}</Text> : null}
        {FAMILY_ORDER.map((family) => {
          const items = FRAME_TEMPLATES.filter((template) => template.family === family);
          const groupTitle = familyLabel(family);
          return (
            <View role="group" accessibilityLabel={groupTitle} class="gap-1">
              <Text class="text-xs text-fg-subtle">{groupTitle}</Text>
              <View class="flex-row flex-wrap gap-1">
                {items.map((template) => (
                  <Button
                    size="sm"
                    variant={props.activeTemplateId() === template.id ? "primary" : "secondary"}
                    label={t(template.nameKey)}
                    onPress={() => props.onApplyTemplate(template.id)}
                  />
                ))}
              </View>
            </View>
          );
        })}
        {props.activeTemplateId() ? <Button size="sm" variant="ghost" label={t("studio.frame.clear")} onPress={props.onClearTemplate} /> : null}
      </View>

      <View role="group" accessibilityLabel={t("studio.tab.frame")} class="gap-2">
        <Text class="text-xs font-medium text-fg-muted">{t("studio.tab.frame")}</Text>
        <Slider label={t("studio.frame.padding")} min={0} max={0.25} step={0.005} value={even()} onChange={(width) => setPad(width, extra())} />
        <Slider label={t("studio.frame.bottomExtra")} min={0} max={0.5} step={0.005} value={extra()} onChange={(bottomExtra) => setPad(even(), bottomExtra)} />
        <SegmentedControl
          label={t("studio.frame.background")}
          value={spec().background.kind}
          onChange={(kind) =>
            setBackground(
              kind === "gradient" ? { kind: "gradient", from: "#ffffff", to: "#000000", angle: 90 } : kind === "frosted" ? { ...DEFAULT_FROSTED_BACKGROUND } : { kind: "solid", color: COLORS[0]! },
            )
          }
          options={[
            { value: "solid", title: t("studio.frame.solid") },
            { value: "gradient", title: t("studio.frame.gradient") },
            { value: "frosted", title: t("studio.frame.frosted") },
          ]}
        />
        {(() => {
          const bg = spec().background;
          if (bg.kind === "solid")
            return <Select label={t("studio.frame.color")} value={bg.color} onChange={(color) => setBackground({ kind: "solid", color: color ?? COLORS[0]! })} options={COLORS.map((color) => ({ value: color, title: color }))} />;
          if (bg.kind === "gradient")
            return (
              <View class="gap-2">
                <Select label={t("studio.frame.gradientFrom")} value={bg.from} onChange={(from) => setBackground({ ...bg, from: from ?? bg.from })} options={COLORS.map((color) => ({ value: color, title: color }))} />
                <Select label={t("studio.frame.gradientTo")} value={bg.to} onChange={(to) => setBackground({ ...bg, to: to ?? bg.to })} options={COLORS.map((color) => ({ value: color, title: color }))} />
                <Slider label={t("studio.frame.gradientAngle")} min={0} max={360} step={5} value={bg.angle} onChange={(angle) => setBackground({ ...bg, angle })} />
              </View>
            );
          return (
            <View class="gap-2">
              <Slider label={t("studio.frame.blur")} min={0} max={0.15} step={0.005} value={bg.blur} onChange={(blur) => setBackground({ ...bg, blur })} />
              <Slider label={t("studio.frame.brightness")} min={0.3} max={1.3} step={0.05} value={bg.brightness} onChange={(brightness) => setBackground({ ...bg, brightness })} />
            </View>
          );
        })()}
        <Slider label={t("studio.frame.outerRadius")} min={0} max={0.25} step={0.005} value={spec().outerRadius} onChange={(outerRadius) => props.onChange({ ...spec(), outerRadius })} />
        <Slider label={t("studio.frame.innerRadius")} min={0} max={0.25} step={0.005} value={spec().innerRadius} onChange={(innerRadius) => props.onChange({ ...spec(), innerRadius })} />
        <Slider label={t("studio.frame.vignette")} min={0} max={1} step={0.05} value={spec().vignette} onChange={(vignette) => props.onChange({ ...spec(), vignette })} />
        <Button size="sm" variant="ghost" label={t("studio.frame.resetBorder")} disabled={props.spec() === null} onPress={() => props.onChange(null)} />
      </View>
    </View>
  );
}
