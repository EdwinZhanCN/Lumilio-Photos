import type { ReactNode } from "react";
import { Link, useLocation } from "react-router-dom";
import { cx, Icon, iconHostProps } from "@lumilio/ui";
import { useAuth } from "@/features/auth";
import { useI18n } from "@/lib/i18n.tsx";
import SystemStatusLine from "@/app/status/SystemStatusLine";
import AccountMenu from "./AccountMenu";
import { activeNavKey, navTargets, type NavKey } from "./navigation";
import { useNavLabels } from "./useNavLabels";

function NavRow({ target, label, active }: { target: NavKey; label: string; active: boolean }) {
  const { to, icon } = navTargets[target];
  return (
    <Link
      to={to}
      {...iconHostProps}
      aria-current={active ? "page" : undefined}
      className={cx(
        "relative flex h-8 shrink-0 items-center gap-2.5 rounded-md px-2 text-body transition-colors duration-fast ease-enter",
        active
          ? "bg-accent-soft font-medium text-fg before:absolute before:inset-y-1.5 before:-left-2 before:w-0.5 before:rounded-sm before:bg-accent [&_svg]:text-accent-text"
          : "text-fg-muted hover:bg-hover hover:text-fg",
      )}
    >
      <Icon name={icon} />
      <span className="min-w-0 truncate">{label}</span>
    </Link>
  );
}

function NavLabel({ children }: { children: ReactNode }) {
  return <div className="px-2 pt-4 pb-1 text-label text-fg-subtle">{children}</div>;
}

/** The sidebar: where to go, and the account. Shown in a drawer below 1024 px. */
export default function SideBar({ withBrand = true }: { withBrand?: boolean }): ReactNode {
  const { t } = useI18n();
  const { pathname } = useLocation();
  const active = activeNavKey(pathname);
  const labels = useNavLabels();
  // Lumen Intelligence reads the whole instance: administrators only, like its route.
  const isAdmin = useAuth().user?.role === "admin";

  const row = (key: NavKey) => <NavRow target={key} label={labels[key]} active={active === key} />;

  return (
    <nav
      aria-label={t("shell.nav.label", "Main")}
      className="flex h-full min-h-0 w-full min-w-0 flex-col bg-bg-sunken select-none"
    >
      {withBrand ? (
        <Link
          to="/"
          className="flex h-12 shrink-0 items-center gap-2 px-4 text-body font-semibold text-fg"
        >
          <img src="/logo.png" alt="" className="size-5 shrink-0 object-contain" />
          <span className="truncate">{t("app.name")}</span>
        </Link>
      ) : null}

      <div className="flex min-h-0 flex-1 flex-col gap-px overflow-y-auto px-2 pb-2">
        {row("assets")}
        <NavLabel>{t("shell.nav.explore", "Explore")}</NavLabel>
        {row("events")}
        {row("people")}
        {row("places")}
        {row("map")}
        <NavLabel>{t("shell.nav.collections", "Collections")}</NavLabel>
        {row("albums")}
        {row("folders")}
        {row("tags")}
        {row("favourites")}
        {row("pinboard")}
        <div className="pt-2">{row("music")}</div>

        <div className="mt-auto flex flex-col gap-px pt-3">
          {isAdmin ? row("lumen") : null}
          {row("utilities")}
          {row("trash")}
          {row("settings")}
        </div>
      </div>

      <div className="flex shrink-0 flex-col gap-1 border-t border-border p-2">
        <SystemStatusLine />
        <AccountMenu />
      </div>
    </nav>
  );
}
