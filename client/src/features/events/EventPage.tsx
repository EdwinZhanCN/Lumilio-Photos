// web/'s Event page (EventDetailFlow): the Event's wall (the Assets page in
// its Event variant) under web/'s PageHeader: the title (the name a person
// gave it, else its dates), its count, one line of facts (its dates when
// named, its places, hidden, rebuilding, too large to share), Add assets, and More
// actions: Share (a frozen snapshot), Edit name and visibility, Merge Events.
// The route strip leads the wall; a selection can set the cover, split,
// move or remove. Until the Event is read the page shows web/'s skeleton, or
// its error with Retry.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Icon, IconButton, Skeleton } from "lumilio-ui";
import { Switch } from "lumilio-ui/controls";
import { ConfirmDialog, Dialog, Menu } from "lumilio-ui/overlays";
import { CollectionState } from "../../components/collection";
import { PageHeader, TablePage } from "../../components/page";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { tn } from "../../lib/i18n";
import { onLibraryChange } from "../../lib/libraryVersion";
import { effectiveLanguage } from "../../lib/preferences";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { AssetsPage } from "../assets";
import { ShareDialog } from "../share";
import { getEvent, patchEvent, removeFromEvent, splitEvent } from "./api";
import { AddToEventDialog, MergeEventsDialog, MoveToEventDialog } from "./EventDialogs";
import { loadEventRoute, RouteStrip, type RoutePoint } from "./RouteStrip";
import { eventDateRange, eventName, eventPlaces, eventTitle, type EventDetail, type EventPatch } from "./model";

/** web/'s EventEditModal: name and visibility; Save only once something changed, its failure kept inside. */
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
    if (Object.keys(patch).length === 0 || busy()) return;
    failure.set("");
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
  const changed = () => name().trim() !== (props.event.title_override ?? "") || hidden() !== Boolean(props.event.is_hidden);
  return (
    <Dialog
      open
      title={t("events.edit.title")}
      dismissible={!busy()}
      error={failure() || undefined}
      onClose={props.onClose}
      footer={
        <>
          <Button label={t("common.cancel")} disabled={busy()} onPress={props.onClose} />
          <Button variant="primary" label={t("common.save")} pending={busy()} disabled={!changed()} onPress={() => void save()} />
        </>
      }
    >
      <View class="gap-4">
        <Field
          label={t("events.edit.nameLabel")}
          hint={t("events.edit.nameHint")}
          placeholder={eventDateRange(props.event, effectiveLanguage())}
          value={name()}
          onChange={(value) => name.set(value)}
          onSubmit={() => void save()}
        />
        <Switch label={t("events.edit.hiddenLabel")} description={t("events.edit.hiddenHint")} checked={hidden()} onChange={(value) => hidden.set(value)} />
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
  void loadEventRoute(props.eventId).then(
    (points) => route.set(points),
    () => null,
  );
  const load = () => {
    failure.set("");
    void getEvent(props.eventId).then(
      (value) => {
        event.set(value);
        // A merged Event answers for its survivor: show the survivor's address.
        if (value.event_id !== props.eventId) props.navigate(`/collections/events/${value.event_id}`, true);
      },
      (error) => failure.set(localizeAPIProblem(error, t("events.detailError"))),
    );
  };
  load();
  const reloadAll = () => {
    load();
    void loadEventRoute(props.eventId).then(
      (points) => route.set(points),
      () => null,
    );
  };
  onLibraryChange(reloadAll);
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
  useBreadcrumbs(() => [{ label: t("events.title"), to: "/collections/events" }, ...(title() ? [{ label: title() }] : [])]);
  const shareTooLarge = () => (event()?.displayable_count ?? 0) > 5000;

  const named = () => Boolean(event() && eventName(event()!));
  const hasFacts = () => Boolean(event() && (named() || eventPlaces(event()!) || event()!.is_hidden || event()!.pending_rebuild || shareTooLarge()));
  // web/'s facts: one wrapping line under the title.
  const facts = () => (
    <View class="flex-row flex-wrap items-center gap-x-4">
      <If when={named()}>
        <Text class="text-sm text-fg-muted">{eventDateRange(event()!, locale())}</Text>
      </If>
      <If when={event() && eventPlaces(event()!)}>
        <Text class="text-sm text-fg-muted">{eventPlaces(event()!)}</Text>
      </If>
      <If when={event()?.is_hidden}>
        <View class="flex-row items-center gap-1">
          <View class="text-fg-muted">
            <Icon name="lucide/eye-off" size={14} />
          </View>
          <Text class="text-sm text-fg-muted">{t("events.hiddenSentence")}</Text>
        </View>
      </If>
      <If when={event()?.pending_rebuild}>
        <Text accessibilityLiveRegion="polite" class="text-sm text-fg-muted">
          {t("events.pendingRebuild")}
        </Text>
      </If>
      <If when={shareTooLarge()}>
        <Text class="text-sm text-fg-muted">{t("events.shareTooLarge")}</Text>
      </If>
    </View>
  );

  return (
    <View class="flex-1">
      <If
        when={event()}
        else={
          <TablePage
            header={
              <View web={{ element: "header" }} class="min-w-0 flex-row items-end">
                <Skeleton width={192} height={24} />
              </View>
            }
          >
            <CollectionState
              status={failure() ? "error" : "loading"}
              empty={null}
              loading={
                <View class="gap-3">
                  <View accessibilityElementsHidden class="w-full rounded-md bg-bg-sunken" style={{ height: 120 }} />
                  {[0, 1].map(() => (
                    <View class="flex-row gap-0.5">
                      {[0, 1, 2, 3, 4].map(() => (
                        <View accessibilityElementsHidden class="flex-1 rounded-md bg-bg-sunken" style={{ aspectRatio: 1 }} />
                      ))}
                    </View>
                  ))}
                </View>
              }
              error={{ message: failure(), onRetry: load }}
            />
          </TablePage>
        }
      >
        <AssetsPage
          lead={<RouteStrip points={route()} playKey={`event:${props.eventId}`} label={t("events.routeLabel")} />}
          path={props.path}
          assetId={props.assetId}
          navigate={props.navigate}
          eventId={props.eventId}
          selectionActions={{
            items: (logical) => {
              const mediaIds = [...new Set(logical.flatMap((item) => item.media_item_ids))];
              const single = logical.length === 1 && logical.every((item) => item.complete) && mediaIds.length === 1;
              return [
                { id: "event-cover", label: t("events.setCover"), icon: "lucide/image", disabled: !single, separatorBefore: true },
                { id: "event-split", label: t("events.splitBefore"), icon: "lucide/scissors", disabled: !single },
                { id: "event-move", label: t("events.moveSelected"), icon: "lucide/move-right", disabled: logical.length === 0 },
                { id: "event-remove", label: t("events.removeSelected"), icon: "lucide/trash-2", disabled: mediaIds.length === 0, destructive: true },
              ];
            },
            onSelect: (id, assetIds, done, logical) => {
              const mediaIds = [...new Set(logical.flatMap((item) => item.media_item_ids))];
              if (id === "event-cover") void setCover(mediaIds[0]!, done);
              else pending.set({ kind: id === "event-split" ? "split" : id === "event-move" ? "move" : "remove", mediaIds, assetIds, done });
            },
          }}
          header={() => (
            <PageHeader
              named
              title={title()}
              count={event()?.displayable_count ?? event()?.media_count}
              facts={hasFacts() ? facts() : undefined}
              actions={
                <>
                  <Button variant="ghost" leadingIcon="lucide/plus" label={t("events.addMedia")} disabled={dialog() === "add"} onPress={() => dialog.set("add")} />
                  <Menu
                    trigger={<IconButton label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
                    items={[
                      { id: "share", label: t("common.share"), icon: "lucide/share-2", disabled: shareTooLarge() },
                      { id: "edit", label: t("events.editAction"), icon: "lucide/pencil" },
                      { id: "merge", label: t("events.merge"), icon: "lucide/merge" },
                    ]}
                    onSelect={(id) => dialog.set(id as "edit" | "share" | "merge")}
                  />
                </>
              }
            />
          )}
        />
      </If>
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
