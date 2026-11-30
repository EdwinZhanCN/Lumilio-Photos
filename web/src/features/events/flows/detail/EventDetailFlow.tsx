import { useState } from "react";
import { Navigate, useParams } from "react-router-dom";
import { EyeOff, MoreHorizontal, Pencil, Plus, Share2, Merge } from "lucide-react";
import { Button, IconButton, Menu, MenuItem, Skeleton } from "@lumilio/ui";
import { PageHeader, TablePage } from "@/components/page";
import { CollectionState } from "@/components/collection";
import { AssetBrowser, AssetBrowserScope } from "@/features/assets";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n";
import { useEvent } from "../../api/useEvents";
import { useEventRoute } from "../../api/useEventRoute";
import type { EventDetail } from "../../model/event";
import { eventDateRange, eventName, eventTitle } from "../../model/event";
import EventAddMediaModal from "./components/EventAddMediaModal";
import EventEditModal from "./components/EventEditModal";
import EventMergeDialog from "./components/EventMergeDialog";
import EventShareModal from "./components/EventShareModal";
import { RouteStrip } from "./components/RouteStrip";
import { useEventBulkActions } from "./useEventBulkActions";

type EventQuery = ReturnType<typeof useEvent>;
type Dialogs = "edit" | "merge" | "add" | "share" | null;

function EventGallery({
  event,
  eventQuery,
  title,
}: {
  event: EventDetail;
  eventQuery: EventQuery;
  title: string;
}) {
  const { t, i18n } = useI18n();
  const locale = i18n.resolvedLanguage || i18n.language;
  const [open, setOpen] = useState<Dialogs>(null);
  const { bulkActions, dialogs } = useEventBulkActions(event, eventQuery);
  const route = useEventRoute(event.event_id);
  const shareTooLarge = (event.displayable_count ?? 0) > 5000;
  const named = eventName(event) !== undefined;
  const close = () => setOpen(null);

  const facts = (
    <span className="flex flex-wrap items-center gap-x-4">
      {named ? <span>{eventDateRange(event, locale)}</span> : null}
      {event.is_hidden ? (
        <span className="inline-flex items-center gap-1">
          <EyeOff className="size-3.5" aria-hidden="true" />
          {t("events.hiddenSentence", "Hidden from the Events list.")}
        </span>
      ) : null}
      {event.pending_rebuild ? (
        <span role="status">
          {t(
            "events.pendingRebuild",
            "Event recognition is rebuilding. This Event will update when it finishes.",
          )}
        </span>
      ) : null}
      {shareTooLarge ? (
        <span>
          {t("events.shareTooLarge", "Events with more than 5,000 assets cannot be shared.")}
        </span>
      ) : null}
    </span>
  );
  const hasFacts = named || event.is_hidden || event.pending_rebuild || shareTooLarge;

  return (
    <AssetBrowserScope
      scopeId={`event:${event.event_id}`}
      basePath={`/collections/events/${event.event_id}`}
    >
      <TablePage
        scroll="content"
        header={
          <PageHeader
            title={title}
            count={event.displayable_count ?? event.media_count}
            facts={hasFacts ? facts : undefined}
            actions={
              <>
                <Button
                  variant="ghost"
                  leadingIcon={<Plus />}
                  disabled={eventQuery.isAdding}
                  onClick={() => setOpen("add")}
                >
                  {t("events.addMedia", "Add assets")}
                </Button>
                <Menu
                  align="end"
                  trigger={
                    <IconButton
                      label={t("common.moreActions", "More actions")}
                      icon={<MoreHorizontal />}
                    />
                  }
                >
                  <MenuItem
                    icon={<Share2 />}
                    disabled={shareTooLarge || eventQuery.isSharing}
                    onSelect={() => setOpen("share")}
                  >
                    {t("common.share", "Share")}
                  </MenuItem>
                  <MenuItem icon={<Pencil />} onSelect={() => setOpen("edit")}>
                    {t("events.editAction", "Edit name and visibility")}
                  </MenuItem>
                  <MenuItem icon={<Merge />} onSelect={() => setOpen("merge")}>
                    {t("events.merge", "Merge Events")}
                  </MenuItem>
                </Menu>
              </>
            }
          />
        }
      >
        <div className="flex h-full min-h-0 flex-col">
          <div className="shrink-0 pb-3">
            <RouteStrip
              points={route.points}
              playKey={`event:${event.event_id}`}
              label={t(
                "events.routeLabel",
                "The route of this Event, in the order it was photographed.",
              )}
            />
          </div>
          <div className="min-h-0 flex-1">
            <AssetBrowser
              title={title}
              constraint={{ event_id: event.event_id }}
              bulkActions={bulkActions}
              hiddenBulkActions={["delete-assets"]}
              embedded
              viewKey={`event:${event.event_id}`}
            />
          </div>
        </div>
      </TablePage>
      <EventEditModal
        open={open === "edit"}
        event={event}
        automaticTitle={eventDateRange(event, locale)}
        isSaving={eventQuery.isPatching}
        onClose={close}
        onSave={eventQuery.patch}
      />
      <EventMergeDialog
        open={open === "merge"}
        eventId={event.event_id ?? ""}
        title={title}
        isMerging={eventQuery.isMerging}
        onClose={close}
        onMerge={eventQuery.merge}
      />
      <EventShareModal
        open={open === "share"}
        title={title}
        isSharing={eventQuery.isSharing}
        onClose={close}
        onShare={eventQuery.share}
      />
      <EventAddMediaModal
        open={open === "add"}
        eventId={event.event_id ?? ""}
        isAdding={eventQuery.isAdding}
        onClose={close}
        onAdd={eventQuery.addAssets}
      />
      {dialogs}
    </AssetBrowserScope>
  );
}

export function EventDetailFlow() {
  const { eventId } = useParams<{ eventId: string }>();
  const { t, i18n } = useI18n();
  const locale = i18n.resolvedLanguage || i18n.language;
  const eventQuery = useEvent(eventId);
  const event = eventQuery.data;
  const title = event ? eventTitle(event, locale, t("events.undated", "Undated")) : "";

  useBreadcrumbs([
    { label: t("events.title", "Events"), to: "/collections/events" },
    ...(title ? [{ label: title }] : []),
  ]);

  if (!eventId) return <Navigate to="/collections/events" replace />;
  if (event) return <EventGallery event={event} eventQuery={eventQuery} title={title} />;

  return (
    <TablePage header={<PageHeader title={<Skeleton className="h-6 w-48" />} />}>
      <CollectionState
        status={eventQuery.isError ? "error" : "loading"}
        empty={null}
        loading={
          <div className="flex flex-col gap-3">
            <Skeleton className="h-30 w-full" />
            <div className="grid grid-cols-3 gap-0.5 sm:grid-cols-5">
              {Array.from({ length: 10 }, (_, index) => (
                <Skeleton key={index} className="aspect-square w-full" />
              ))}
            </div>
          </div>
        }
        error={{
          message: localizeProblem(
            eventQuery.error,
            t,
            t("events.detailError", "This Event could not be loaded."),
          ),
          onRetry: () => void eventQuery.refetch(),
        }}
      >
        {null}
      </CollectionState>
    </TablePage>
  );
}
