import { Suspense, type ReactNode } from "react";
import { Outlet } from "react-router-dom";
import { AreaNavLayout, type AreaNavGroup } from "@/components/page";
import { useAuth } from "@/features/auth";
import { useI18n } from "@/lib/i18n.tsx";
import RouteLoadingFallback from "@/app/router/RouteLoadingFallback";

/**
 * The Settings area: one left sub-navigation over every section, including the
 * administration pages that other features own (Storage, Processing, Lumen
 * Intelligence). A group or entry appears only for a person who can use it.
 */
export default function SettingsAreaLayout(): ReactNode {
  const { t } = useI18n();
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";

  const groups: AreaNavGroup[] = [
    {
      label: t("settings.nav.personal", "Personal"),
      items: [
        { to: "/settings/account", label: t("settings.nav.account", "Account"), icon: "account" },
        {
          to: "/settings/appearance",
          label: t("settings.nav.appearance", "Appearance"),
          icon: "appearance",
        },
        ...(isAdmin
          ? [
              {
                to: "/settings/assistant",
                label: t("settings.nav.assistant", "Assistant"),
                icon: "assistant" as const,
              },
            ]
          : []),
      ],
    },
    {
      label: t("settings.nav.library", "Library"),
      items: [
        ...(isAdmin
          ? [
              {
                to: "/settings/storage",
                label: t("settings.nav.storage", "Storage"),
                icon: "storage" as const,
              },
              {
                to: "/settings/processing",
                label: t("settings.nav.processing", "Processing"),
                icon: "processing" as const,
              },
              {
                to: "/settings/lumen",
                label: t("settings.nav.lumen", "Lumen Intelligence"),
                icon: "lumen" as const,
              },
            ]
          : []),
        {
          to: "/settings/cloud-import",
          label: t("settings.nav.cloudImport", "Cloud import"),
          icon: "cloud-import",
        },
      ],
    },
    {
      label: t("settings.nav.serverGroup", "Server"),
      items: [
        ...(isAdmin
          ? [
              {
                to: "/settings/users",
                label: t("settings.nav.users", "Users"),
                icon: "users" as const,
              },
            ]
          : []),
        { to: "/settings/server", label: t("settings.nav.server", "Server"), icon: "server" },
        { to: "/settings/about", label: t("settings.nav.about", "About"), icon: "about" },
      ],
    },
  ];

  return (
    <AreaNavLayout aria-label={t("routes.settings", "Settings")} groups={groups}>
      <Suspense fallback={<RouteLoadingFallback />}>
        <Outlet />
      </Suspense>
    </AreaNavLayout>
  );
}
