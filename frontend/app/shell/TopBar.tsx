// The 48 px top bar (web/src/app/shell/NavBar.tsx on nsh): where you are, and
// the one search field, which follows `?q=` on searchable pages and submits
// through web/'s searchTarget. Upload and notifications arrive with Phases 4
// and 6; the agent island with Phase 6. Upload opens the upload dialog.
import { effect, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { breadcrumbs } from "../../src/lib/breadcrumbs";
import { Icon, IconButton, SearchField } from "lumilio-ui";
import { uploadDialogOpen } from "../../src/features/upload";
import { Island, IslandToggle, IslandTrace, islandActive } from "../../src/features/agent";
import { activeNavKey } from "./navigation";
import { MessageCenter } from "./MessageCenter";
import { isMusicPath, searchTarget } from "./searchTarget";
import { registerShortcuts } from "../../src/lib/shortcuts";

export function TopBar(props: { path: string; title: (key: ReturnType<typeof activeNavKey>) => string; navigate: (path: string) => void }) {
  const pathname = () => props.path.split(/[?#]/)[0];
  // web/'s TopSearch: ⌘K / Ctrl+K focuses the search (the Agent's off).
  let field: { focus(): void } | null = null;
  registerShortcuts([
    {
      id: "shell.search",
      keys: "mod+k",
      label: () => t("shell.search.assets"),
      run: () => {
        islandActive.set(false);
        queueMicrotask(() => field?.focus());
      },
    },
  ]);
  const search = () => {
    const query = props.path.split("#")[0].split("?")[1];
    return query ? `?${query}` : "";
  };
  const searchable = () => pathname() === "/" || pathname().startsWith("/assets") || isMusicPath(pathname());
  const urlQuery = () => new URLSearchParams(search()).get("q") ?? "";
  const value = signal("");
  // The field shows the page's query, and follows it when the URL changes.
  effect(() => {
    value.set(searchable() ? urlQuery() : "");
  });
  return (
    <View web={{ element: "header" }} class="border-b border-border">
      <View class="min-h-12 flex-row items-center gap-3 px-6 py-1.5">
      <View class="min-w-0 flex-1">
        {breadcrumbs().length > 0 ? (
          <View role="navigation" accessibilityLabel={t("shell.breadcrumb.label")} class="flex-row items-center gap-1">
            {breadcrumbs().map((crumb, i) => {
              const last = i === breadcrumbs().length - 1;
              return (
                <View class="flex-row items-center gap-1">
                  {i > 0 ? <Text accessibilityElementsHidden class="text-sm text-fg-subtle">/</Text> : null}
                  {crumb.to && !last ? (
                    <View role="link" accessibilityLabel={crumb.label} onPress={() => props.navigate(crumb.to!)}>
                      <Text class="text-sm text-fg-subtle">{crumb.label}</Text>
                    </View>
                  ) : (
                    <Text class={`text-sm ${last ? "font-medium text-fg" : "text-fg-subtle"}`}>{crumb.label}</Text>
                  )}
                </View>
              );
            })}
          </View>
        ) : (
          <Text class="text-sm text-fg-muted">{props.title(activeNavKey(pathname()))}</Text>
        )}
      </View>
      <View class="w-90 max-w-full flex-row items-center gap-1">
        {islandActive() ? (
          <Island />
        ) : (
          <View class="flex-1">
            <SearchField
              label={isMusicPath(pathname()) ? t("shell.search.music") : t("shell.search.assets")}
              value={value()}
              onChange={(next) => value.set(next)}
              onSubmit={(query) => props.navigate(searchTarget(pathname(), search(), query))}
              inputRef={(node) => (field = node)}
            />
          </View>
        )}
        <IslandToggle />
      </View>
      <View class="flex-1 flex-row items-center justify-end gap-1">
        <IconButton label={t("shell.upload")} icon={<Icon name="lucide/upload" />} onPress={() => uploadDialogOpen.set(true)} />
        <MessageCenter navigate={props.navigate} />
      </View>
      </View>
      <IslandTrace />
    </View>
  );
}
