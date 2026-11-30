import {
  Archive,
  Cloud,
  Copy,
  FolderSearch,
  History,
  Info,
  Layers,
  MapPin,
  Pencil,
  ScanSearch,
  Trash2,
  XCircle,
} from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { Button, MenuItem, MenuSeparator } from "@lumilio/ui";
import { removeMissingLabel, emptyTrashLabel } from "@/lib/assets/lifecycleCopy";
import { useI18n } from "@/lib/i18n";
import { storageActionLabel } from "../../model/storageActionCopy";
import type { RepositoryRow } from "./storageViewModel";

export type RepositoryCommand =
  | "details"
  | "removeMissing"
  | "emptyTrash"
  | "verify"
  | "cancelVerification"
  | "verificationHistory"
  | "detectStacks"
  | "detectDuplicates"
  | "rebuildLocations"
  | "rename"
  | "remove"
  | "cloudSources"
  | "locate"
  | "recovery";

type Props = {
  row: RepositoryRow;
  onCommand: (command: RepositoryCommand, row: RepositoryRow) => void;
  /** Native Folder reveal is only offered when a Desktop host can serve it. */
  nativeHostAvailable: boolean;
  /** A scan request for this Repository is in flight. */
  isScanning: boolean;
};

/**
 * The one visible action of a Repository row, chosen by what the row needs
 * most: cancel a running scan, reconnect an unavailable Repository, review its
 * missing assets, or scan it. Everything else is in the row's overflow menu.
 * Reconnect appears only when the Server lists it for this row and a Desktop
 * host can serve the folder choice, and never moves data.
 */
export function RepositoryRowAction({ row, onCommand, nativeHostAvailable, isScanning }: Props) {
  const { t } = useI18n();
  const allows = (action: (typeof row.actions)[number]) => row.actions.includes(action);

  if (row.state === "scanning") {
    return (
      <Button size="sm" onClick={() => onCommand("cancelVerification", row)}>
        {t("storagePanel.action.cancelVerification", "Cancel scan")}
      </Button>
    );
  }
  if (nativeHostAvailable && allows("reconnect")) {
    return (
      <Button size="sm" onClick={() => onCommand("locate", row)}>
        {storageActionLabel("reconnect", t)}
      </Button>
    );
  }
  if ((row.missingCount ?? 0) > 0) {
    return (
      <Button size="sm" render={<Link to={`/storage/${row.id}/missing`} />}>
        {t("storagePanel.action.reviewMissing", "Review missing")}
      </Button>
    );
  }
  if (allows("verify")) {
    return (
      <Button size="sm" pending={isScanning} onClick={() => onCommand("verify", row)}>
        {storageActionLabel("verify", t)}
      </Button>
    );
  }
  return null;
}

/**
 * Row commands, as the items of the row's overflow menu. Rename, Remove, and
 * the native Reconnect entry render only when the Server's role-aware policy
 * lists them for this row, so the menu never offers a command the Server would
 * refuse on the same facts; the Primary never shows them. The destructive
 * entry sits last, after a separator.
 */
export function RepositoryMenuItems({ row, onCommand, nativeHostAvailable }: Props) {
  const { t } = useI18n();
  const allows = (action: (typeof row.actions)[number]) => row.actions.includes(action);
  const item = (
    command: RepositoryCommand,
    icon: ReactNode,
    label: string,
    options?: { danger?: boolean },
  ) => (
    <MenuItem icon={icon} danger={options?.danger} onSelect={() => onCommand(command, row)}>
      {label}
    </MenuItem>
  );

  return (
    <>
      {row.state === "scanning"
        ? item(
            "cancelVerification",
            <XCircle aria-hidden />,
            t("storagePanel.action.cancelVerification", "Cancel scan"),
          )
        : item("verify", <ScanSearch aria-hidden />, t("storagePanel.action.scan", "Scan now"))}
      {item(
        "verificationHistory",
        <History aria-hidden />,
        t("storagePanel.action.verificationHistory", "Scan history"),
      )}
      {item("details", <Info aria-hidden />, t("storagePanel.action.details", "Details"))}
      <MenuSeparator />
      {item("removeMissing", <Trash2 aria-hidden />, removeMissingLabel(t))}
      {item("emptyTrash", <Trash2 aria-hidden />, emptyTrashLabel(t))}
      {item(
        "detectStacks",
        <Layers aria-hidden />,
        t("storagePanel.action.stacks", "Detect stacks"),
      )}
      {item(
        "detectDuplicates",
        <Copy aria-hidden />,
        t("storagePanel.action.detectDuplicates", "Detect duplicates"),
      )}
      {item(
        "rebuildLocations",
        <MapPin aria-hidden />,
        t("storagePanel.action.rebuild", "Rebuild location"),
      )}
      {item(
        "recovery",
        <Archive aria-hidden />,
        t("storagePanel.action.recovery", "Recovery inventory"),
      )}
      {nativeHostAvailable && allows("reconnect")
        ? item(
            "locate",
            <FolderSearch aria-hidden />,
            t("storagePanel.action.reconnect", "Reconnect"),
          )
        : null}
      <MenuSeparator />
      {allows("rename")
        ? item(
            "rename",
            <Pencil aria-hidden />,
            t("storagePanel.action.rename", "Rename Repository"),
          )
        : null}
      {item(
        "cloudSources",
        <Cloud aria-hidden />,
        t("storagePanel.action.cloudSources", "Cloud sources"),
      )}
      {allows("detach") ? (
        <>
          <MenuSeparator />
          {item(
            "remove",
            <Trash2 aria-hidden />,
            t("storagePanel.action.remove", "Remove from Lumilio"),
            { danger: true },
          )}
        </>
      ) : null}
    </>
  );
}
