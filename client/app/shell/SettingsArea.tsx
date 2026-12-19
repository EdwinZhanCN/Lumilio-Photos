// The Settings area (web/'s SettingsAreaLayout): one sub-navigation over every
// section, administration included (Storage, Processing, AI, Users), shown
// only to an admin. Built on AreaNavLayout so the left rail draws its
// full-height vertical hairline and every section owns its LedgerPage.
import { computed } from "nsh";
import { t } from "nsh/i18n";
import { Heading, type IconName } from "lumilio-ui";
import { AreaNavLayout, type AreaNavGroup } from "../../src/components/page";
import { user } from "../../src/features/auth";
import { useBreadcrumbs } from "../../src/lib/breadcrumbs";
import { StoragePage } from "../../src/features/repositories";
import { ProcessingPage } from "../../src/features/monitor";
import {
  AboutSection,
  AccountSection,
  AISection,
  AppearanceSection,
  CloudSection,
  ServerSection,
  UsersSection,
} from "../../src/features/settings";

export type SettingsSection =
  | "account"
  | "appearance"
  | "storage"
  | "processing"
  | "ai"
  | "cloud-import"
  | "users"
  | "server"
  | "about";

interface Item {
  section: SettingsSection;
  label: () => string;
  icon: IconName;
  admin?: boolean;
}

const GROUPS: { label: () => string; items: Item[] }[] = [
  {
    label: () => t("settings.nav.personal"),
    items: [
      { section: "account", label: () => t("settings.nav.account"), icon: "account" },
      { section: "appearance", label: () => t("settings.nav.appearance"), icon: "appearance" },
    ],
  },
  {
    label: () => t("settings.nav.media"),
    items: [
      { section: "storage", label: () => t("settings.nav.storage"), icon: "storage", admin: true },
      { section: "processing", label: () => t("settings.nav.processing"), icon: "processing", admin: true },
      { section: "ai", label: () => t("settings.nav.ai"), icon: "ai", admin: true },
      { section: "cloud-import", label: () => t("settings.nav.cloudImport"), icon: "cloud-import" },
    ],
  },
  {
    label: () => t("settings.nav.serverGroup"),
    items: [
      { section: "users", label: () => t("settings.nav.users"), icon: "users", admin: true },
      { section: "server", label: () => t("settings.nav.server"), icon: "server" },
      { section: "about", label: () => t("settings.nav.about"), icon: "about" },
    ],
  },
];

/** web/'s settingsTabToSection: `/settings?tab=` values and the section they became. */
const TAB_TO_SECTION: Record<string, SettingsSection> = {
  account: "account",
  appearance: "appearance",
  ai: "ai",
  cloud: "cloud-import",
  server: "server",
  users: "users",
  about: "about",
};

/**
 * web/'s Settings redirects: `/settings` and the retired `/settings?tab=<tab>`
 * open a section (Account by default), `/storage` is `/settings/storage`.
 * Null when the path is already where it belongs.
 */
export function settingsRedirect(path: string, phone = false): string | null {
  const [pathname, query = ""] = path.split("#")[0].split("?");
  const params = new URLSearchParams(query);
  if (pathname === "/storage") return `/settings/storage${query ? `?${query}` : ""}`;
  if (pathname !== "/settings" && pathname !== "/settings/") return null;
  // On a phone the Settings root is the list of sections (AreaNavLayout).
  if (phone && !params.get("tab")) return null;
  const section = TAB_TO_SECTION[params.get("tab") ?? ""] ?? "account";
  params.delete("tab");
  const rest = params.toString();
  return `/settings/${section}${rest ? `?${rest}` : ""}`;
}

/** `section` null: the area's root, the list of sections on a phone. */
export function SettingsArea(props: { section: SettingsSection | null; navigate: (path: string) => void }) {
  const isAdmin = () => user()?.role === "admin";
  const navGroups = computed<AreaNavGroup[]>(() =>
    GROUPS.map((group) => ({
      label: group.label(),
      items: group.items
        .filter((item) => !item.admin || isAdmin())
        .map((item) => ({
          id: item.section,
          to: `/settings/${item.section}`,
          label: item.label(),
          icon: item.icon,
        })),
    })).filter((group) => group.items.length > 0),
  );

  // The top bar reads "Settings", then the section the person is in.
  useBreadcrumbs(() => {
    const item = GROUPS.flatMap((group) => group.items).find((candidate) => candidate.section === props.section);
    return [{ label: t("routes.settings"), to: "/settings" }, ...(item ? [{ label: item.label() }] : [])];
  });

  const renderSection = () =>
    props.section === "cloud-import" ? (
      <CloudSection />
    ) : props.section === "processing" ? (
      <ProcessingPage />
    ) : props.section === "ai" ? (
      <AISection />
    ) : props.section === "about" ? (
      <AboutSection />
    ) : props.section === "users" ? (
      <UsersSection />
    ) : props.section === "account" ? (
      <AccountSection navigate={props.navigate} />
    ) : props.section === "appearance" ? (
      <AppearanceSection />
    ) : props.section === "storage" ? (
      <StoragePage navigate={props.navigate} />
    ) : props.section === "server" ? (
      <ServerSection />
    ) : (
      <Heading level={1}>
        {GROUPS.flatMap((group) => group.items)
          .find((item) => item.section === props.section)
          ?.label() ?? ""}
      </Heading>
    );

  return (
    <AreaNavLayout
      label={t("routes.settings")}
      groups={navGroups()}
      activeId={props.section}
      atIndex={props.section === null}
      onNavigate={props.navigate}
    >
      {renderSection()}
    </AreaNavLayout>
  );
}
