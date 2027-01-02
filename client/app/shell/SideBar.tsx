// The sidebar: where to go, and the account (web/src/app/shell/SideBar.tsx
// on nsh), with the system status line above the account.
import logo from "../../src/components/logo.png";
import { Image, Scroll, Text, View } from "nsh";
import { titleBar } from "nsh/desktop";
import { t } from "nsh/i18n";
import { headingFace, Icon, isLumi, LabelText, Link, partClass, type Part } from "lumilio-ui";
import { TitleBar } from "lumilio-ui/layout";
import { motion } from "lumilio-ui/motion";
import { canSeeSubjects } from "../../src/features/subjects";
import { AccountMenu } from "./AccountMenu";
import { SystemStatusLine } from "./SystemStatusLine";
import { activeNavKey, navTargets, type NavKey } from "./navigation";

/** The sections' names, read where shown so they follow the language. */
export const labels = (): Record<NavKey, string> => ({
  assets: t("shell.nav.assets"),
  events: t("shell.nav.events"),
  people: t("shell.nav.people"),
  subjects: t("shell.nav.subjects"),
  places: t("shell.nav.places"),
  map: t("shell.nav.map"),
  albums: t("shell.nav.albums"),
  folders: t("shell.nav.folders"),
  tags: t("shell.nav.tags"),
  favourites: t("shell.nav.favourites"),
  pinboard: t("shell.nav.pinboard"),
  music: t("shell.nav.music"),
  utilities: t("shell.nav.utilities"),
  trash: t("shell.nav.trash"),
  settings: t("shell.nav.settings"),
});

const partOf: Record<NavKey, Part> = {
  assets: "assets",
  events: "explore",
  people: "explore",
  subjects: "explore",
  places: "explore",
  map: "explore",
  albums: "collections",
  folders: "collections",
  tags: "collections",
  favourites: "collections",
  pinboard: "collections",
  music: "music",
  utilities: "system",
  trash: "system",
  settings: "system",
};

function NavRow(props: { target: NavKey; label: string; active: boolean; navigate: (path: string) => void }) {
  const { to, icon } = navTargets[props.target];
  const part = partClass[partOf[props.target]];
  return (
    <Link
      href={to}
      label={props.label}
      current={props.active}
      onPress={() => props.navigate(to)}
      feedback="none"
      class={`group relative h-8 flex-row items-center gap-2.5 rounded-md px-2 ${motion.colors} active:bg-active ${props.active ? part.ground : "hover:bg-hover"}`}
    >
      <If when={props.active && !isLumi()}>
        <View class="absolute -left-2 top-1.5 h-5 w-0.5 rounded-sm bg-accent" />
      </If>
      <View class={props.active ? part.icon : `${part.rest} ${isLumi() ? "" : "group-hover:text-fg"}`}>
        <Icon name={icon} />
      </View>
      <Text class={`text-sm ${props.active ? `font-medium ${part.ink}` : "text-fg-muted group-hover:text-fg"}`}>{props.label}</Text>
    </Link>
  );
}

const NavLabel = (props: { children: string }) => <LabelText class="px-2 pb-1 pt-4">{props.children}</LabelText>;

export function SideBar(props: { pathname: string; navigate: (path: string) => void; isAdmin: boolean }) {
  // A component body runs once: read the path and the labels where they are
  // shown, so a navigation or a language change updates the rows.
  const row = (key: NavKey) => <NavRow target={key} label={labels()[key]} active={activeNavKey(props.pathname) === key} navigate={props.navigate} />;
  // macOS's window controls leave room for the name alone.
  const beside = () => titleBar().left > 0;
  return (
    <View web={{ element: "nav" }} accessibilityLabel={t("shell.nav.label")} class="h-full w-56 border-r border-sidebar-border bg-sidebar">
      {/* In a desktop window the bar beside the name moves the window. */}
      <TitleBar>
        <Link
          href="/"
          label={t("app.name")}
          onPress={() => props.navigate("/")}
          feedback="none"
          class={`h-12 min-w-0 ${titleBar().height > 0 ? "shrink" : "flex-1"} flex-row items-center gap-2 ${beside() ? "px-2" : "px-4"}`}
        >
          <If when={!beside()}>
            <Image src={logo} accessibilityElementsHidden class="size-5" />
          </If>
          <Text class={`min-w-0 shrink truncate text-sm ${headingFace()} text-fg`}>{t("app.name")}</Text>
        </Link>
      </TitleBar>
      <Scroll class="flex-1">
        <View class="min-h-full gap-px px-2 pb-2">
          {row("assets")}
          <NavLabel>{t("shell.nav.explore")}</NavLabel>
          {row("events")}
          {row("people")}
          <If when={canSeeSubjects()}>{row("subjects")}</If>
          {row("places")}
          {row("map")}
          <NavLabel>{t("shell.nav.collections")}</NavLabel>
          {row("albums")}
          {row("folders")}
          {row("tags")}
          {row("favourites")}
          {row("pinboard")}
          <View class="pt-2">{row("music")}</View>
          <View class="mt-auto gap-px pt-3">
            {row("utilities")}
            {row("trash")}
            {row("settings")}
          </View>
        </View>
      </Scroll>
      <View class="gap-1 border-t border-border p-2">
        <SystemStatusLine isAdmin={props.isAdmin} navigate={props.navigate} />
        <AccountMenu navigate={props.navigate} />
      </View>
    </View>
  );
}
