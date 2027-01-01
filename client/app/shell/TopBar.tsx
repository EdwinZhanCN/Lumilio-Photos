// The 48 px top bar (web/src/app/shell/NavBar.tsx and TopSearch.tsx on nsh):
// where you are, the one field, upload and notifications. The field is the
// Search / Agent Island: its search follows `?q=` on searchable pages and
// submits through web/'s searchTarget; its toggle turns it into the Agent's
// prompt. Below 768 px it is an icon that expands over the bar. The bar
// stacks above the page so the island can open down over it. In a desktop
// window it is also the title bar, which moves the window.
import { computed, linkedSignal, signal, Text, View, windowSize } from "nsh";
import { titleBar } from "nsh/desktop";
import { t } from "nsh/i18n";
import { breadcrumbs } from "../../src/lib/breadcrumbs";
import { searchShortcut } from "../../src/platform/keyboard";
import { Button, Icon, IconButton, Kbd, TextLink } from "lumilio-ui";
import type { AgentIslandHandle } from "lumilio-ui/agent";
import { TitleBar } from "lumilio-ui/layout";
import { uploadDialogOpen } from "../../src/features/upload";
import { Island, IslandSlot } from "../../src/features/agent";
import { activeNavKey } from "./navigation";
import { MessageCenter } from "./MessageCenter";
import { isMusicPath, searchTarget } from "./searchTarget";
import { registerShortcuts } from "../../src/lib/shortcuts";

export function TopBar(props: { path: string; title: (key: ReturnType<typeof activeNavKey>) => string; navigate: (path: string) => void; narrow?: boolean; onOpenMenu?: () => void }) {
  const pathname = () => props.path.split(/[?#]/)[0];
  // Window controls at the right (Windows) take the room that the field needs
  // beside Upload, before the window is narrow.
  const compact = computed(() => Boolean(props.narrow) || (titleBar().right > 0 && windowSize().width - titleBar().right < 896));
  const searchExpanded = signal(false);
  // web/'s TopSearch: ⌘K / Ctrl+K focuses the island (its search, or the
  // prompt while the Agent is on).
  let island: AgentIslandHandle | null = null;
  registerShortcuts([
    {
      id: "shell.search",
      keys: "mod+k",
      label: () => t("shell.search.assets"),
      run: () => {
        if (compact()) searchExpanded.set(true);
        queueMicrotask(() => island?.focus());
      },
    },
  ]);
  const search = () => {
    const query = props.path.split("#")[0].split("?")[1];
    return query ? `?${query}` : "";
  };
  const searchable = () => pathname() === "/" || pathname().startsWith("/assets") || isMusicPath(pathname());
  const urlQuery = () => new URLSearchParams(search()).get("q") ?? "";
  // The field shows the page's query, and follows it when the URL changes.
  const value = linkedSignal(() => (searchable() ? urlQuery() : ""));
  const searchLabel = () => (isMusicPath(pathname()) ? t("shell.search.music") : t("shell.search.assets"));
  const submitSearch = (query: string) => {
    props.navigate(searchTarget(pathname(), search(), query));
    searchExpanded.set(false);
  };
  const shortcutHint = searchShortcut();
  const islandOpen = () => !compact() || searchExpanded();
  const renderIsland = () => (
    <Island
      islandRef={(handle) => (island = handle)}
      search={{
        value: value(),
        label: searchLabel(),
        onChange: (next) => value.set(next),
        onSubmit: submitSearch,
        hint: compact() ? undefined : <Kbd>{shortcutHint()}</Kbd>,
      }}
    />
  );
  return (
    <View web={{ element: "header" }} class="border-b border-border bg-bg" style={{ zIndex: 1 }}>
      <TitleBar>
        <View class={`min-h-12 min-w-0 flex-1 flex-row items-center gap-2 py-1.5 ${compact() ? "px-3" : "gap-3 px-6"}`}>
          <If when={props.narrow && props.onOpenMenu && !searchExpanded()}>
            <IconButton size="sm" label={t("shell.openMenu")} icon={<Icon name="lucide/menu" />} onPress={() => props.onOpenMenu?.()} />
          </If>
          <If when={!islandOpen() || !compact()}>
            <View class="min-w-0 flex-1">
              {breadcrumbs().length > 0 ? (
                <View role="navigation" accessibilityLabel={t("shell.breadcrumb.label")} class="flex-row items-center gap-1 overflow-hidden">
                  {(compact() ? breadcrumbs().slice(-2) : breadcrumbs()).map((crumb, i, list) => {
                    const last = i === list.length - 1;
                    return (
                      <View class="min-w-0 flex-row items-center gap-1">
                        {i > 0 ? (
                          <View accessibilityElementsHidden class="text-fg-subtle">
                            <Icon name="lucide/chevron-right" size={14} />
                          </View>
                        ) : null}
                        {crumb.to && !last ? (
                          <TextLink href={crumb.to!} label={crumb.label} tone="subtle" onPress={() => props.navigate(crumb.to!)} />
                        ) : (
                          <Text class={`truncate text-sm ${last ? "font-medium text-fg" : "text-fg-subtle"}`}>{crumb.label}</Text>
                        )}
                      </View>
                    );
                  })}
                </View>
              ) : (
                <Text class="truncate text-sm text-fg-muted">{props.title(activeNavKey(pathname()))}</Text>
              )}
            </View>
          </If>
          <If when={islandOpen()} else={<IconButton size="sm" label={searchLabel()} icon={<Icon name="lucide/search" />} onPress={() => searchExpanded.set(true)} />}>
            <If when={compact()} else={<IslandSlot class="w-90 max-w-full">{renderIsland()}</IslandSlot>}>
              <View class="min-w-0 flex-1 flex-row items-center gap-1">
                <IslandSlot class="min-w-0 flex-1">{renderIsland()}</IslandSlot>
                <IconButton size="sm" label={t("common.close")} icon={<Icon name="lucide/x" />} onPress={() => searchExpanded.set(false)} />
              </View>
            </If>
          </If>
          <If when={!islandOpen() || !compact()}>
            <View class={compact() ? "flex-row items-center justify-end gap-1" : "flex-1 flex-row items-center justify-end gap-1"}>
              <If when={compact()} else={<Button label={t("shell.upload")} leadingIcon="lucide/upload" onPress={() => uploadDialogOpen.set(true)} />}>
                <IconButton label={t("shell.upload")} icon={<Icon name="lucide/upload" />} onPress={() => uploadDialogOpen.set(true)} />
              </If>
              <MessageCenter navigate={props.navigate} />
            </View>
          </If>
        </View>
      </TitleBar>
    </View>
  );
}
