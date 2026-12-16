// web/'s Event page (EventDetailFlow, first slice): the Event's wall (the
// Assets page in its Event variant) under a <header> banner with the title
// (the name a person gave it, else its dates), its count and facts, and Share
// (a frozen snapshot) and Edit name and visibility. Not yet here: the route
// strip, Add assets, Merge, and the per-selection corrections.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading, Icon, IconButton } from "lumilio-ui";
import { Switch } from "lumilio-ui/controls";
import { ConfirmDialog, Dialog, Menu } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { AssetsPage } from "../assets";
import { ShareDialog } from "../share";
import { getEvent, patchEvent, removeFromEvent, splitEvent } from "./api";
import { AddToEventDialog, MergeEventsDialog, MoveToEventDialog } from "./EventDialogs";
import { loadEventRoute, RouteStrip, type RoutePoint } from "./RouteStrip";
import { eventDateRange, eventName, eventTitle, type EventDetail, type EventPatch } from "./model";

function EditDialog(props: { event: EventDetail; onClose: () => void; onSaved: () => void }) {
  const name = signal(props.event.title_override ?? "");
  const hidden = signal(Boolean(props.event.is_hidden));
  const failure = signal("");
  const busy = signal(false);
  async function save() {
    const trimmed = name().trim();
    const patch: EventPatch = {};
    if (trimmed !== (props.event.title_override ?? "")) {
      if (trimmed) patch.title_override = trimmed;
      else patch.clear_title_override = true;
    }
    if (hidden() !== Boolean(props.event.is_hidden)) patch.is_hidden = hidden();
    if (Object.keys(patch).length === 0) return props.onClose();
    busy.set(true);
    try {
      await patchEvent(props.event.event_id, patch);
      toast(t("events.edit.success"), { tone: "success" });
      props.onSaved();
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("events.edit.error")));
    } finally {
      busy.set(false);
    }
  }
  return (
    <Dialog
      open
      title={t("events.edit.title")}
      onClose={props.onClose}
      footer={
        <View class="flex-row gap-2">
          <Button variant="ghost" label={t("common.cancel")} onPress={props.onClose} />
          <Button variant="primary" label={t("common.save")} disabled={busy()} onPress={() => void save()} />
        </View>
      }
    >
      <View class="gap-4">
        {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
        <Field label={t("events.edit.nameLabel")} hint={t("events.edit.nameHint")} placeholder={eventDateRange(props.event, effectiveLanguage())} value={name()} onChange={(value) => name.set(value)} onSubmit={() => void save()} />
        <View class="gap-1">
          <Switch label={t("events.edit.hiddenLabel")} checked={hidden()} onChange={(value) => hidden.set(value)} />
          <Text class="text-xs text-fg-muted">{t("events.edit.hiddenHint")}</Text>
        </View>
      </View>
    </Dialog>
  );
}

export function EventPage(props: { eventId: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const event = signal<EventDetail | null>(null);
  const failure = signal("");
  const dialog = signal<"edit" | "share" | "merge" | "add" | null>(null);
  // Selection corrections waiting for a confirmation or a target Event.
  const pending = signal<{ kind: "split" | "remove" | "move"; mediaIds: string[]; assetIds: string[]; done: () => void } | null>(null);
  const route = signal<RoutePoint[]>([]);
  void loadEventRoute(props.eventId).then((points) => route.set(points), () => null);
  const load = () =>
    void getEvent(props.eventId).then(
      (value) => {
        event.set(value);
        // A merged Event answers for its survivor: show the survivor's address.
        if (value.event_id !== props.eventId) props.navigate(`/collections/events/${value.event_id}`, true);
      },
      (error) => failure.set(localizeAPIProblem(error, t("events.detailError"))),
    );
  load();
  const reloadAll = () => {
    load();
    void loadEventRoute(props.eventId).then((points) => route.set(points), () => null);
  };
  async function setCover(mediaId: string, done: () => void) {
    try {
      await patchEvent(props.eventId, { cover_media_item_id: mediaId });
      toast(t("events.coverSuccess"), { tone: "success" });
      done();
    } catch (error) {
      toast(t("events.coverError", { message: localizeAPIProblem(error, t("home.errors.unknown")) }), { tone: "danger" });
    }
  }
  async function confirmPending() {
    const target = pending();
    if (!target) return;
    try {
      if (target.kind === "split") {
        await splitEvent(props.eventId, target.mediaIds[0]!);
        toast(t("events.splitSuccess"), { tone: "success" });
      } else {
        for (const mediaId of target.mediaIds) await removeFromEvent(props.eventId, mediaId);
        toast(tn("events.removeSuccess", target.mediaIds.length), { tone: "success" });
      }
      target.done();
      reloadAll();
    } catch (error) {
      const message = localizeAPIProblem(error, t("home.errors.unknown"));
      toast(target.kind === "split" ? t("events.splitError", { message }) : t("events.removeError", { message }), { tone: "danger" });
    }
  }
  const locale = () => effectiveLanguage();
  const title = () => (event() ? eventTitle(event()!, locale(), t("events.undated")) : "");
  const shareTooLarge = () => (event()?.displayable_count ?? 0) > 5000;

  return (
    <View class="flex-1">
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{failure()}</Alert>
      ) : (
        <View class="flex-1 gap-3">
        <RouteStrip points={route()} playKey={`event:${props.eventId}`} label={t("events.routeLabel")} />
        <AssetsPage
          path={props.path}
          assetId={props.assetId}
          navigate={props.navigate}
          eventId={props.eventId}
          selectionActions={{
            items: (logical) => {
              const mediaIds = [...new Set(logical.flatMap((item) => item.media_item_ids))];
              const single = logical.length === 1 && logical.every((item) => item.complete) && mediaIds.length === 1;
              return [
                { id: "event-cover", label: t("events.setCover"), disabled: !single, separatorBefore: true },
                { id: "event-split", label: t("events.splitBefore"), disabled: !single },
                { id: "event-move", label: t("events.moveSelected"), disabled: logical.length === 0 },
                { id: "event-remove", label: t("events.removeSelected"), disabled: mediaIds.length === 0, destructive: true },
              ];
            },
            onSelect: (id, assetIds, done, logical) => {
              const mediaIds = [...new Set(logical.flatMap((item) => item.media_item_ids))];
              if (id === "event-cover") void setCover(mediaIds[0]!, done);
              else pending.set({ kind: id === "event-split" ? "split" : id === "event-move" ? "move" : "remove", mediaIds, assetIds, done });
            },
          }}
          header={(total) =>
            <View web={{ element: "header" }} class="flex-1 flex-row items-start gap-2">
              <View class="min-w-0 flex-1 gap-0.5">
                <View class="flex-row items-baseline gap-2">
                  <Heading level={1}>{title()}</Heading>
                  {typeof total === "number" ? <Text class="text-sm text-fg-muted">{String(total)}</Text> : null}
                </View>
                {event() && eventName(event()!) ? <Text class="text-xs text-fg-subtle">{eventDateRange(event()!, locale())}</Text> : null}
                {event()?.is_hidden ? <Text class="text-xs text-fg-subtle">{t("events.hiddenSentence")}</Text> : null}
                {event()?.pending_rebuild ? <Text role="alert" class="text-xs text-fg-subtle">{t("events.pendingRebuild")}</Text> : null}
                {shareTooLarge() ? <Text class="text-xs text-fg-subtle">{t("events.shareTooLarge")}</Text> : null}
              </View>
              <Button variant="ghost" size="sm" leadingIcon="lucide/plus" label={t("events.addMedia")} disabled={!event()} onPress={() => dialog.set("add")} />
              <Menu
                trigger={<IconButton size="sm" label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} disabled={!event()} onPress={() => undefined} />}
                items={[
                  { id: "share", label: t("common.share"), disabled: shareTooLarge() },
                  { id: "edit", label: t("events.editAction") },
                  { id: "merge", label: t("events.merge") },
                ]}
                onSelect={(id) => dialog.set(id as "edit" | "share" | "merge")}
              />
            </View>
          }
        />
        </View>
      )}
      {dialog() === "merge" && event() ? <MergeEventsDialog eventId={props.eventId} title={title()} onClose={() => dialog.set(null)} onMerged={reloadAll} /> : null}
      {dialog() === "add" ? <AddToEventDialog eventId={props.eventId} onClose={() => dialog.set(null)} onAdded={reloadAll} /> : null}
      {pending()?.kind === "move" ? (
        <MoveToEventDialog
          eventId={props.eventId}
          assetIds={pending()!.assetIds}
          onClose={() => pending.set(null)}
          onMoved={() => {
            pending()?.done();
            reloadAll();
          }}
        />
      ) : null}
      <ConfirmDialog
        open={pending()?.kind === "split" || pending()?.kind === "remove"}
        destructive={pending()?.kind === "remove"}
        title={pending()?.kind === "split" ? t("events.splitConfirmTitle") : t("events.removeConfirmTitle")}
        description={pending()?.kind === "split" ? t("events.splitConfirmMessage") : t("events.removeConfirmMessage")}
        confirmLabel={pending()?.kind === "split" ? t("events.splitBefore") : t("events.removeSelected")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void confirmPending()}
        onClose={() => pending.set(null)}
      />
      {dialog() === "edit" && event() ? <EditDialog event={event()!} onClose={() => dialog.set(null)} onSaved={load} /> : null}
      {dialog() === "share" && event() ? (
        <ShareDialog source={{ kind: "event", eventId: event()!.event_id }} defaultTitle={title()} errorMessage={t("events.shareError")} onClose={() => dialog.set(null)} />
      ) : null}
    </View>
  );
}
