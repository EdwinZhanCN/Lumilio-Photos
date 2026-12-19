// web/'s Studio TopBar, the one bar: back and the asset name (with its save
// state) on the left; undo, compare, save, the Info and panel toggles, and
// the single ink button, Export, at the right end. Below 768 px the toggles
// go to the bottom tool row; below 640 px Save is an icon.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, IconButton } from "lumilio-ui";

export function TopBar(props: {
  fileName: string;
  /** "Unsaved changes", "Saved" or "Up to date". */
  saveState: string;
  canUndo: boolean;
  beforeActive: boolean;
  isSaving: boolean;
  saveDisabled: boolean;
  exportDisabled: boolean;
  panelOpen: boolean;
  infoActive: boolean;
  /** The window is narrower than 768 px (`md`). */
  narrow: boolean;
  /** The window is narrower than 640 px (`sm`). */
  compact: boolean;
  onBack: () => void;
  onUndo: () => void;
  onToggleBefore: () => void;
  onSave: () => void;
  onExport: () => void;
  onTogglePanel: () => void;
  onToggleInfo: () => void;
}) {
  return (
    <View web={{ element: "header" }} class="h-12 flex-row items-center gap-1 border-b border-border bg-bg px-3">
      <IconButton label={t("common.back")} icon={<Icon name="lucide/arrow-left" />} onPress={props.onBack} />
      <View class="ml-1 min-w-0 flex-1">
        <Text class="truncate text-sm font-medium text-fg">{props.fileName}</Text>
        <Text class="truncate text-xs text-fg-muted">{props.saveState}</Text>
      </View>
      <View class="shrink-0 flex-row items-center gap-1">
        <IconButton label={t("studio.editor.undo")} icon={<Icon name="lucide/undo-2" />} disabled={!props.canUndo} onPress={props.onUndo} />
        {/* web/ shows the original while the button is held; lumilio-ui's
            IconButton has no press-down/up, so it toggles. */}
        <IconButton label={t("studio.editor.beforeHold")} icon={<Icon name="lucide/eye" />} pressed={props.beforeActive} onPress={props.onToggleBefore} />
        <If
          when={props.compact}
          else={<Button variant="secondary" leadingIcon="lucide/save" label={t("studio.editor.save")} pending={props.isSaving} disabled={props.saveDisabled} onPress={props.onSave} />}
        >
          <IconButton label={t("studio.editor.save")} icon={<Icon name="lucide/save" />} pending={props.isSaving} disabled={props.saveDisabled} onPress={props.onSave} />
        </If>
        <If when={!props.narrow}>
          <View accessibilityElementsHidden class="mx-1 h-5 w-px bg-border" />
          <IconButton label={t("studio.panel.info")} icon={<Icon name="lucide/info" />} pressed={props.panelOpen && props.infoActive} onPress={props.onToggleInfo} />
          <IconButton label={t("studio.panel.toggle")} icon={<Icon name="lucide/panel-right" />} pressed={props.panelOpen} onPress={props.onTogglePanel} />
        </If>
        <View class="ml-1">
          <Button variant="primary" label={t("studio.editor.export")} disabled={props.exportDisabled} onPress={props.onExport} />
        </View>
      </View>
    </View>
  );
}
