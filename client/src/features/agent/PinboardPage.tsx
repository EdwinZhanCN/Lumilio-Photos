// web/'s Pinboard (flows/pins/PinsView): the user's pinned Agent results as
// widget cards. A card's More menu renames it (a field in its place, Enter
// saves) and removes it; its view changes from the card. Each change is a
// PATCH undone on failure, the failure said in a dismissible alert. Remove
// hides the card at once and deletes it after 5 s unless Undo. Readable while
// the Agent itself is off.
import { signal, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Button, Field, Icon, IconButton, Skeleton } from "lumilio-ui";
import { Menu } from "lumilio-ui/overlays";
import { PageHeader, TablePage } from "../../components/page";
import { CollectionState, EmptyState, type CollectionStatus } from "../../components/collection";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { api } from "../../lib/session";
import { WidgetCard } from "./widgets/WidgetCard";

type Pin = components["schemas"]["AgentPinDTO"];

const DELETE_UNDO_MS = 5000;

/** Renaming in place: Enter saves a changed, non-empty title; an unchanged one just closes. */
function PinTitle(props: { title: string; onCommit: (title: string | null) => void }) {
  const draft = signal(untracked(() => props.title));
  const commit = () => {
    const next = draft().trim();
    props.onCommit(next && next !== props.title ? next : null);
  };
  return <Field size="sm" hideLabel autoFocus label={t("lumilio.widgets.menu.rename")} value={draft()} onChange={draft.set} onSubmit={commit} />;
}

/** web/'s PinboardSkeleton: six card outlines while the pins load. */
function PinboardSkeleton() {
  return (
    <View class="flex-row flex-wrap gap-4">
      {[0, 1, 2, 3, 4, 5].map(() => (
        <View class="w-80 overflow-hidden rounded-lg border border-border bg-bg">
          <View class="h-10 flex-row items-center gap-2 border-b border-border px-3">
            <Skeleton width={112} height={16} />
            <Skeleton width={32} height={12} />
          </View>
          <View class="h-48 p-3">
            <Skeleton width={294} height={168} />
          </View>
          <View class="h-8 flex-row items-center border-t border-border px-3">
            <Skeleton width={48} height={12} />
          </View>
        </View>
      ))}
    </View>
  );
}

export function PinboardPage() {
  const pins = signal<Pin[] | null>(null);
  const failed = signal(false);
  const changeError = signal("");
  const renaming = signal<string | null>(null);
  const pending = signal<{ pin: Pin; timer: ReturnType<typeof setTimeout> } | null>(null);
  useBreadcrumbs(() => [{ label: t("shell.nav.pinboard") }]);
  const load = () =>
    void api.GET("/api/v1/agent/pins", {}).then(
      ({ data }) => (data ? (pins.set(data as Pin[]), failed.set(false)) : failed.set(true)),
      () => failed.set(true),
    );
  load();
  async function patch(pin: Pin, field: "title" | "widget", value: string) {
    changeError.set("");
    const before = pins();
    pins.set((before ?? []).map((item) => (item.pin_id === pin.pin_id ? { ...item, [field]: value } : item)));
    const { response } = await api.PATCH("/api/v1/agent/pins/{id}", { params: { path: { id: pin.pin_id } }, body: { [field]: value } } as never).catch(() => ({ response: { ok: false } as Response }));
    if (!response.ok) {
      pins.set(before);
      changeError.set(t("lumilio.pins.changeFailed"));
    }
  }
  function remove(pin: Pin) {
    changeError.set("");
    // A second Remove commits the first rather than bringing it back (web/
    // cancels the first pin's removal silently).
    const previous = pending();
    if (previous) {
      clearTimeout(previous.timer);
      void api.DELETE("/api/v1/agent/pins/{id}", { params: { path: { id: previous.pin.pin_id } } } as never).then(load, load);
    }
    const timer = setTimeout(() => {
      pending.set(null);
      void api.DELETE("/api/v1/agent/pins/{id}", { params: { path: { id: pin.pin_id } } } as never).then(load, () => {
        changeError.set(t("lumilio.pins.changeFailed"));
        load();
      });
    }, DELETE_UNDO_MS);
    pending.set({ pin, timer });
  }
  const undo = () => {
    const current = pending();
    if (!current) return;
    clearTimeout(current.timer);
    pending.set(null);
  };
  const shown = () => (pins() ?? []).filter((pin) => pin.pin_id !== pending()?.pin.pin_id);
  // web/: the board stays (empty) while a removal waits for its Undo.
  const status = (): CollectionStatus => (failed() ? "error" : pins() === null ? "loading" : shown().length === 0 && !pending() ? "empty" : "ready");
  return (
    <TablePage
      header={<PageHeader title={t("shell.nav.pinboard")} count={status() === "ready" ? shown().length : undefined} />}
      toolbar={
        pending() || changeError() ? (
          <View class="gap-3">
            <If when={changeError()}>
              <Alert tone="danger" onDismiss={() => changeError.set("")} dismissLabel={t("common.close")}>
                {changeError()}
              </Alert>
            </If>
            <If when={pending()}>
              {(current) => (
                <Alert tone="neutral" action={<Button size="sm" label={t("common.undo")} onPress={undo} />}>
                  {t("lumilio.pins.removePending", { title: current().pin.title || t("lumilio.widgets.untitled") })}
                </Alert>
              )}
            </If>
          </View>
        ) : null
      }
    >
      <CollectionState
        status={status()}
        loading={<PinboardSkeleton />}
        empty={<EmptyState icon="pinboard" part="collections" title={t("lumilio.pins.emptyTitle")} sentence={t("lumilio.pins.empty")} />}
        error={{ message: t("lumilio.pins.loadFailed"), onRetry: load }}
      >
        <View web={{ element: "ul" }} accessibilityLabel={t("shell.nav.pinboard")} class="flex-row flex-wrap gap-4">
          <Each of={shown()} key={(pin) => pin.pin_id}>
            {(pin) => (
              <View web={{ element: "li" }}>
                <WidgetCard
                  source={{ kind: "pin", pinId: pin().pin_id }}
                  view={pin().widget}
                  title={pin().title}
                  pinned={{ count: pin().count, mode: pin().mode }}
                  onViewChange={(view) => void patch(pin(), "widget", view)}
                  actions={
                    <View class="flex-row items-center justify-end gap-2">
                      <If when={renaming() === pin().pin_id}>
                        <View class="min-w-0 flex-1">
                          <PinTitle
                            title={pin().title}
                            onCommit={(value) => {
                              renaming.set(null);
                              if (value) void patch(pin(), "title", value);
                            }}
                          />
                        </View>
                      </If>
                      {/* web/'s MoreMenu: Rename, then Remove last. */}
                      <Menu
                        trigger={<IconButton size="sm" label={t("lumilio.widgets.menu.more")} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
                        items={[
                          { id: "rename", label: t("lumilio.widgets.menu.rename"), icon: "lucide/pencil" },
                          { id: "remove", label: t("lumilio.widgets.menu.remove"), icon: "lucide/trash-2", destructive: true, separatorBefore: true },
                        ]}
                        onSelect={(id) => (id === "rename" ? renaming.set(pin().pin_id) : remove(pin()))}
                      />
                    </View>
                  }
                />
              </View>
            )}
          </Each>
        </View>
      </CollectionState>
    </TablePage>
  );
}
