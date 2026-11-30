import React from "react";
import { ArrowLeft, Eye, Info, PanelRight, Save, Undo2 } from "lucide-react";
import { Button, IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";

type TopBarProps = {
  fileName: string;
  /** What the edit's save state says: "Unsaved changes", "Saved", or "Up to date". */
  saveState: string;
  canUndo: boolean;
  beforeActive: boolean;
  isSaving: boolean;
  exportDisabled: boolean;
  /** Desktop: the panel is docked and which view it shows. */
  panelOpen: boolean;
  infoActive: boolean;
  onBack: () => void;
  onUndo: () => void;
  onBeforeDown: () => void;
  onBeforeUp: () => void;
  onSave: () => void;
  onExport: () => void;
  onTogglePanel: () => void;
  onToggleInfo: () => void;
};

/**
 * Studio's one bar: back and the asset name on the left, undo, compare, save
 * and the info and panel toggles beside the single ink button, Export, at the
 * right end. Below `md` the toggles go to the bottom tool row.
 */
export function TopBar({
  fileName,
  saveState,
  canUndo,
  beforeActive,
  isSaving,
  exportDisabled,
  panelOpen,
  infoActive,
  onBack,
  onUndo,
  onBeforeDown,
  onBeforeUp,
  onSave,
  onExport,
  onTogglePanel,
  onToggleInfo,
}: TopBarProps): React.JSX.Element {
  const { t } = useI18n();
  const holdKeys = {
    onKeyDown: (event: React.KeyboardEvent) => {
      if (event.key === " " || event.key === "Enter") onBeforeDown();
    },
    onKeyUp: (event: React.KeyboardEvent) => {
      if (event.key === " " || event.key === "Enter") onBeforeUp();
    },
  };

  return (
    <header className="flex h-12 items-center gap-1 border-b border-on-media-border bg-media-panel px-3 text-on-media">
      <IconButton
        onMedia
        label={t("common.back", { defaultValue: "Back" })}
        icon={<ArrowLeft />}
        onClick={onBack}
      />
      <div className="ml-1 flex min-w-0 flex-1 flex-col">
        <p className="truncate text-body font-medium">{fileName}</p>
        <p className="truncate text-caption text-on-media-muted">{saveState}</p>
      </div>

      <div className="flex shrink-0 items-center gap-1">
        <IconButton
          onMedia
          label={t("studio.editor.undo", { defaultValue: "Undo" })}
          icon={<Undo2 />}
          disabled={!canUndo}
          onClick={onUndo}
        />
        <IconButton
          onMedia
          label={t("studio.editor.beforeHold", { defaultValue: "Hold to view before" })}
          icon={<Eye />}
          pressed={beforeActive}
          onPointerDown={onBeforeDown}
          onPointerUp={onBeforeUp}
          onPointerLeave={onBeforeUp}
          onPointerCancel={onBeforeUp}
          {...holdKeys}
        />
        <Button
          variant="outline"
          leadingIcon={<Save />}
          pending={isSaving}
          onClick={onSave}
          className="max-sm:hidden"
        >
          {t("studio.editor.save", { defaultValue: "Save" })}
        </Button>
        <IconButton
          onMedia
          label={t("studio.editor.save", { defaultValue: "Save" })}
          icon={<Save />}
          pending={isSaving}
          onClick={onSave}
          className="sm:hidden"
        />
        <span className="mx-1 hidden h-5 w-px bg-on-media-border md:block" aria-hidden />
        <IconButton
          onMedia
          label={t("studio.panel.info", { defaultValue: "Info" })}
          icon={<Info />}
          pressed={panelOpen && infoActive}
          onClick={onToggleInfo}
          className="max-md:hidden"
        />
        <IconButton
          onMedia
          label={t("studio.panel.toggle", { defaultValue: "Panel" })}
          icon={<PanelRight />}
          pressed={panelOpen}
          onClick={onTogglePanel}
          className="max-md:hidden"
        />
        <Button variant="ink" disabled={exportDisabled} onClick={onExport} className="ml-1">
          {t("studio.editor.export", { defaultValue: "Export" })}
        </Button>
      </div>
    </header>
  );
}
