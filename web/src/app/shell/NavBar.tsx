import { useEffect, type ReactNode } from "react";
import { useLocation } from "react-router-dom";
import { Menu } from "lucide-react";
import { IconButton } from "@lumilio/ui";
import { Breadcrumbs } from "@/components/breadcrumbs";
import { AgentDockLauncher } from "@/features/lumilio";
import { MessageCenter } from "@/features/notifications";
import { useDockStore } from "@/lib/assistant";
import { useI18n } from "@/lib/i18n.tsx";
import { activeNavKey } from "./navigation";
import TopSearch from "./TopSearch";
import UploadEntry from "./UploadEntry";
import { useNavLabels } from "./useNavLabels";

/** `Ctrl/Cmd+J` toggles the assistant panel. */
function useAssistantShortcut() {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === "j") {
        event.preventDefault();
        const { collapsedOverride, setCollapsed } = useDockStore.getState();
        setCollapsed(collapsedOverride === false ? true : false);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);
}

export interface NavBarProps {
  narrow: boolean;
  onOpenMenu: () => void;
}

/** The 48 px top bar: where you are, the one search, and the three actions. */
export default function NavBar({ narrow, onOpenMenu }: NavBarProps): ReactNode {
  const { t } = useI18n();
  const { pathname } = useLocation();
  const labels = useNavLabels();
  useAssistantShortcut();

  const key = activeNavKey(pathname);
  const fallback = key ? [{ label: labels[key] }] : undefined;

  return (
    <header className="relative flex h-12 shrink-0 items-center gap-3 border-b border-border pr-4 pl-4 text-fg-muted lg:pl-6">
      {narrow ? (
        <IconButton label={t("shell.openMenu", "Open menu")} icon={<Menu />} onClick={onOpenMenu} />
      ) : null}
      <div className="flex min-w-0 flex-1 basis-0 items-center">
        <Breadcrumbs fallback={fallback} />
      </div>
      <TopSearch narrow={narrow} />
      <div className="flex flex-1 basis-0 items-center justify-end gap-1">
        <UploadEntry narrow={narrow} />
        <AgentDockLauncher />
        <MessageCenter />
      </div>
    </header>
  );
}
