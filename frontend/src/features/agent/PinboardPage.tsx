// web/'s Pinboard (flows/pins/PinsView): the user's pinned Agent results as
// widget cards. A card renames (its title field, on commit) and changes view,
// each a PATCH that is undone on failure; Remove hides it at once and deletes
// it after 5 s unless Undo. Readable while the Agent itself is off.
import { signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Button, Empty, Field, Heading, Spinner } from "lumilio-ui";
import { api } from "../../lib/session";
import { WidgetCard } from "./widgets/WidgetCard";

type Pin = components["schemas"]["AgentPinDTO"];

/** The pin's title: Enter saves a changed, non-empty one. */
function PinTitle(props: { title: string; onCommit: (title: string) => void }) {
  const draft = signal(untracked(() => props.title));
  const commit = () => {
    const next = draft().trim();
    if (next && next !== props.title) props.onCommit(next);
  };
  return <Field label={t("lumilio.widgets.menu.rename")} value={draft()} onChange={draft.set} onSubmit={commit} />;
}

export function PinboardPage() {
  const pins = signal<Pin[] | null>(null);
  const failed = signal(false);
  const changeError = signal("");
  const pending = signal<{ pin: Pin; timer: ReturnType<typeof setTimeout> } | null>(null);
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
    }, 5000);
    pending.set({ pin, timer });
  }
  const undo = () => {
    const current = pending();
    if (!current) return;
    clearTimeout(current.timer);
    pending.set(null);
  };
  const shown = () => (pins() ?? []).filter((pin) => pin.pin_id !== pending()?.pin.pin_id);
  return (
    <View class="gap-4">
      <Heading level={1}>{t("shell.nav.pinboard")}</Heading>
      {changeError() ? <Alert tone="danger">{changeError()}</Alert> : null}
      {pending() ? (
        <View accessibilityLiveRegion="polite" class="flex-row items-center gap-3 rounded-md bg-bg-sunken px-3 py-2">
          <Text class="flex-1 text-sm text-fg">{t("lumilio.pins.removePending", { title: pending()!.pin.title || t("lumilio.widgets.untitled") })}</Text>
          <Button size="sm" label={t("common.undo")} onPress={undo} />
        </View>
      ) : null}
      {failed() ? (
        <Alert tone="warning">{t("lumilio.pins.loadFailed")}</Alert>
      ) : pins() === null ? (
        <Spinner label={t("common.loading")} />
      ) : shown().length === 0 ? (
        <Empty icon="pinboard" title={t("lumilio.pins.emptyTitle")} description={t("lumilio.pins.empty")} />
      ) : (
        <View web={{ element: "ul" }} accessibilityLabel={t("shell.nav.pinboard")} class="flex-row flex-wrap gap-4">
          {shown().map((pin) => (
            <View web={{ element: "li" }}>
              <WidgetCard
                source={{ kind: "pin", pinId: pin.pin_id }}
                view={pin.widget}
                title={pin.title}
                pinned={{ count: pin.count, mode: pin.mode }}
                onViewChange={(view) => void patch(pin, "widget", view)}
                actions={
                  <View class="flex-row items-end gap-2">
                    <View class="flex-1">
                      <PinTitle title={pin.title} onCommit={(value) => void patch(pin, "title", value)} />
                    </View>
                    <Button size="sm" variant="ghost" label={t("lumilio.widgets.menu.remove")} onPress={() => remove(pin)} />
                  </View>
                }
              />
            </View>
          ))}
        </View>
      )}
    </View>
  );
}
