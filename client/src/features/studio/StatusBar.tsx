// web/'s Studio StatusBar: a thin strip docked under the canvas with the zoom,
// the output size and a sentence while the preview is working. A failure
// opens a row above it instead of floating over the picture. (web/'s
// Renderer fact names the worker's WebGL/WebGPU backend; nsh's ShaderEffect
// reports none, so it is left out, as web/ does when the engine is unknown.)
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Icon, IconButton, Spinner } from "lumilio-ui";
import { TextButton } from "./PanelParts";

export const MIN_ZOOM = 0.25;
export const MAX_ZOOM = 5;

export function StatusBar(props: {
  /** True while the photo is fitted to the viewport. */
  fitMode: boolean;
  /** The scale relative to the fitted size: 1 when fitted. */
  scale: number;
  onZoom: (scale: number) => void;
  onFit: () => void;
  /** Output size in pixels once known, as "6000 × 4000". */
  dimensions: string | null;
  busy: boolean;
  error: string | null;
  onDismissError: () => void;
}) {
  return (
    <View class="bg-bg">
      <If when={props.error}>
        <View class="border-t border-border px-3 py-2">
          <Alert tone="danger" title={t("studio.editor.renderFailed")} onDismiss={props.onDismissError} dismissLabel={t("common.close")}>
            {props.error}
          </Alert>
        </View>
      </If>
      <View web={{ element: "footer" }} class="h-8 flex-row items-center gap-4 border-t border-border px-3">
        <View accessibilityLiveRegion="polite" class="min-w-0 flex-1 flex-row items-center gap-2">
          <If when={props.busy}>
            <Spinner label={t("studio.editor.rendering")} size={12} />
            <Text class="truncate text-xs text-fg-muted">{t("studio.editor.rendering")}</Text>
          </If>
        </View>
        <View role="group" accessibilityLabel={t("studio.editor.zoom")} class="flex-row items-center gap-1">
          <IconButton
            size="sm"
            icon={<Icon name="lucide/minus" />}
            label={t("studio.editor.zoomOut")}
            disabled={props.scale <= MIN_ZOOM + 0.001}
            onPress={() => props.onZoom(props.scale / 1.25)}
          />
          <TextButton
            label={t("studio.editor.fitToScreen")}
            text={props.fitMode ? t("studio.editor.fit") : `${Math.round(props.scale * 100)}%`}
            minWidth={56}
            onPress={props.onFit}
          />
          <IconButton
            size="sm"
            icon={<Icon name="lucide/plus" />}
            label={t("studio.editor.zoomIn")}
            disabled={props.scale >= MAX_ZOOM - 0.001}
            onPress={() => props.onZoom(props.scale * 1.25)}
          />
        </View>
        <View class="flex-row items-baseline gap-1.5">
          <Text class="text-xs text-fg-muted">{t("studio.editor.dimensions")}</Text>
          <Text class="tabular-nums text-xs text-fg">{props.dimensions ?? "—"}</Text>
        </View>
      </View>
    </View>
  );
}
