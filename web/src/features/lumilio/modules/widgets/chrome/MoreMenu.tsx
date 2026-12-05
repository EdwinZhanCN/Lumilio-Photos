import { MoreHorizontal, Pencil, Trash2 } from "lucide-react";
import { IconButton, Menu, MenuItem, MenuSeparator } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { ViewSwitcher } from "./ViewSwitcher";

interface MoreMenuProps {
  view: string;
  onViewChange: (view: string) => void;
  /** Pins only: rename and remove. An inline result has neither. */
  onRename?: () => void;
  onRemove?: () => void;
}

/** A card's overflow menu: its view, then (for a pin) Rename, and Remove last. */
export function MoreMenu({ view, onViewChange, onRename, onRemove }: MoreMenuProps) {
  const { t } = useI18n();
  return (
    <Menu
      align="end"
      trigger={
        <IconButton
          size="sm"
          label={t("lumilio.widgets.menu.more", "More")}
          icon={<MoreHorizontal />}
        />
      }
    >
      <ViewSwitcher current={view} onChange={onViewChange} />
      {onRename && (
        <>
          <MenuSeparator />
          <MenuItem icon={<Pencil />} onSelect={onRename}>
            {t("lumilio.widgets.menu.rename", "Rename")}
          </MenuItem>
        </>
      )}
      {onRemove && (
        <>
          <MenuSeparator />
          <MenuItem danger icon={<Trash2 />} onSelect={onRemove}>
            {t("lumilio.widgets.menu.remove", "Remove")}
          </MenuItem>
        </>
      )}
    </Menu>
  );
}
