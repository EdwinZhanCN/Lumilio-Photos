// The Settings area (web/'s SettingsAreaLayout): one sub-navigation over every
// section, administration included (Storage, Processing, AI, Users), shown
// only to an admin. Sections not ported yet name themselves (Phase 8).
import { Scroll, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Heading, Icon, type IconName } from "lumilio-ui";
import { user } from "../../src/features/auth";
import { StoragePage } from "../../src/features/repositories";
import { ProcessingPage } from "../../src/features/monitor";
import { AboutSection, AccountSection, AISection, CloudSection, AppearanceSection, ServerSection, UsersSection } from "../../src/features/settings";

export type SettingsSection = "account" | "appearance" | "storage" | "processing" | "ai" | "cloud-import" | "users" | "server" | "about";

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
export function settingsRedirect(path: string): string | null {
  const [pathname, query = ""] = path.split("#")[0].split("?");
  const params = new URLSearchParams(query);
  if (pathname === "/storage") return `/settings/storage${query ? `?${query}` : ""}`;
  if (pathname !== "/settings" && pathname !== "/settings/") return null;
  const section = TAB_TO_SECTION[params.get("tab") ?? ""] ?? "account";
  params.delete("tab");
  const rest = params.toString();
  return `/settings/${section}${rest ? `?${rest}` : ""}`;
}

export function SettingsArea(props: { section: SettingsSection; navigate: (path: string) => void }) {
  const isAdmin = () => user()?.role === "admin";
  return (
    <View class="flex-1 flex-row gap-6">
      <View web={{ element: "nav" }} accessibilityLabel={t("routes.settings")} class="w-52">
        {GROUPS.map((group) => (
          <View class="gap-0.5">
            <Text class="px-2 pb-1 pt-3 text-xs font-medium text-fg-subtle">{group.label()}</Text>
            {group.items
              .filter((item) => !item.admin || isAdmin())
              .map((item) => (
                <View
                  role="link"
                  accessibilityLabel={item.label()}
                  accessibilityState={{ current: props.section === item.section ? "page" : false }}
                  onPress={() => props.navigate(`/settings/${item.section}`)}
                  class={`h-8 flex-row items-center gap-2.5 rounded-md px-2 ${props.section === item.section ? "bg-accent-soft" : ""}`}
                >
                  <View class={props.section === item.section ? "text-accent-text" : "text-fg-muted"}>
                    <Icon name={item.icon} />
                  </View>
                  <Text class={`text-sm ${props.section === item.section ? "font-medium text-fg" : "text-fg-muted"}`}>{item.label()}</Text>
                </View>
              ))}
          </View>
        ))}
      </View>
      {/* The section scrolls under the fixed settings navigation. */}
      <Scroll class="flex-1">
        <View class="pb-8">
        {props.section === "cloud-import" ? (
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
          <Heading level={1}>{GROUPS.flatMap((group) => group.items).find((item) => item.section === props.section)?.label() ?? ""}</Heading>
        )}
        </View>
      </Scroll>
    </View>
  );
}
