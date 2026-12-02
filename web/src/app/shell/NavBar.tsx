import type { ReactNode } from "react";
import { useLocation } from "react-router-dom";
import { Menu } from "lucide-react";
import { IconButton } from "@lumilio/ui";
import { Breadcrumbs } from "@/components/breadcrumbs";
import { MessageCenter } from "@/features/notifications";
import { useI18n } from "@/lib/i18n.tsx";
import { activeNavKey } from "./navigation";
import TopSearch from "./TopSearch";
import UploadEntry from "./UploadEntry";
import { useNavLabels } from "./useNavLabels";

export interface NavBarProps {
  narrow: boolean;
  onOpenMenu: () => void;
}

/**
 * The 48 px top bar: where you are, the one field (search, or the assistant's
 * prompt through the island), Upload, and notifications. The assistant panel
 * has no toggle here; it opens from the island's trace, from the asset viewer,
 * and at `/lumilio`.
 */
export default function NavBar({ narrow, onOpenMenu }: NavBarProps): ReactNode {
  const { t } = useI18n();
  const { pathname } = useLocation();
  const labels = useNavLabels();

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
        <MessageCenter />
      </div>
    </header>
  );
}
