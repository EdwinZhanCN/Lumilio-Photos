import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Alert, Button, Skeleton } from "@lumilio/ui";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { CollectionState, EmptyState } from "@/components/collection";
import { PageHeader, TablePage } from "@/components/page";
import { $api } from "@/lib/http-commons/queryClient";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { useAgentPins } from "../../api/pins";
import { PinCard } from "../../modules/widgets/chrome/PinCard";
import type { AgentPinDTO } from "../../modules/widgets/types";

const DELETE_UNDO_MS = 5000;
const PINS_QUERY_KEY = ["get", "/api/v1/agent/pins"] as const;

type PendingDelete = { pin: AgentPinDTO; timer: ReturnType<typeof setTimeout> };
type MutationContext = { previousPins?: AgentPinDTO[] };

function PinboardSkeleton() {
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(20rem,1fr))] gap-4 px-6 pb-8">
      {Array.from({ length: 6 }, (_, index) => (
        <div
          key={index}
          className="flex flex-col overflow-hidden rounded-lg border border-border bg-bg"
        >
          <div className="flex h-10 items-center gap-2 border-b border-border px-3">
            <Skeleton className="h-4 w-28" />
            <Skeleton className="h-3 w-8" />
          </div>
          <div className="h-48 p-3">
            <Skeleton className="h-full w-full rounded-none" />
          </div>
          <div className="flex h-8 items-center border-t border-border px-3">
            <Skeleton className="h-3 w-12" />
          </div>
        </div>
      ))}
    </div>
  );
}

/**
 * Pinboard: every pinned Lumilio Agent result, rendered as a Table page of
 * switchable cards. Removing a pin waits five seconds with Undo.
 */
export function PinsView() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const pinsQuery = useAgentPins(true);
  const pins = useMemo(() => pinsQuery.data ?? [], [pinsQuery.data]);
  const [operationError, setOperationError] = useState<string | null>(null);
  const [pendingDelete, setPendingDelete] = useState<PendingDelete | null>(null);
  const pendingDeleteRef = useRef<PendingDelete | null>(null);

  const title = t("shell.nav.pinboard", "Pinboard");
  useBreadcrumbs([{ label: title }]);

  useEffect(() => {
    pendingDeleteRef.current = pendingDelete;
  }, [pendingDelete]);
  useEffect(
    () => () => {
      if (pendingDeleteRef.current) clearTimeout(pendingDeleteRef.current.timer);
    },
    [],
  );

  const mutationMessage = (error: unknown) =>
    localizeAPIProblem(
      error,
      t,
      t("lumilio.pins.changeFailed", "The change could not be saved. The pin was restored."),
    );

  const deleteMutation = $api.useMutation("delete", "/api/v1/agent/pins/{id}", {
    onError: (error) => setOperationError(mutationMessage(error)),
    onSettled: () => {
      setPendingDelete(null);
      void queryClient.invalidateQueries({ queryKey: PINS_QUERY_KEY });
    },
  });

  const optimisticPinMutation = (field: "title" | "widget") => ({
    onMutate: async (variables: unknown) => {
      setOperationError(null);
      const vars = variables as
        | { params: { path: { id: string } }; body: Record<string, string> }
        | undefined;
      if (!vars) return {};
      await queryClient.cancelQueries({ queryKey: PINS_QUERY_KEY });
      const previousPins = queryClient.getQueryData<AgentPinDTO[]>(PINS_QUERY_KEY);
      queryClient.setQueryData<AgentPinDTO[] | undefined>(PINS_QUERY_KEY, (current) =>
        current?.map((pin) =>
          pin.pin_id === vars.params.path.id ? { ...pin, [field]: vars.body[field] } : pin,
        ),
      );
      return { previousPins };
    },
    onError: (error: unknown, _variables: unknown, context: unknown) => {
      const typed = context as MutationContext | undefined;
      if (typed?.previousPins) queryClient.setQueryData(PINS_QUERY_KEY, typed.previousPins);
      setOperationError(mutationMessage(error));
    },
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: PINS_QUERY_KEY }),
  });

  const renameMutation = $api.useMutation(
    "patch",
    "/api/v1/agent/pins/{id}",
    optimisticPinMutation("title"),
  );
  const updateViewMutation = $api.useMutation(
    "patch",
    "/api/v1/agent/pins/{id}",
    optimisticPinMutation("widget"),
  );

  const scheduleDelete = useCallback(
    (pin: AgentPinDTO) => {
      if (!pin.pin_id) return;
      if (pendingDelete) clearTimeout(pendingDelete.timer);
      setOperationError(null);
      const timer = setTimeout(() => {
        deleteMutation.mutate({ params: { path: { id: pin.pin_id! } } });
      }, DELETE_UNDO_MS);
      setPendingDelete({ pin, timer });
    },
    [deleteMutation, pendingDelete],
  );

  const undoDelete = useCallback(() => {
    if (!pendingDelete) return;
    clearTimeout(pendingDelete.timer);
    setPendingDelete(null);
  }, [pendingDelete]);

  const visible = pendingDelete
    ? pins.filter((pin) => pin.pin_id !== pendingDelete.pin.pin_id)
    : pins;

  const status = pinsQuery.isLoading
    ? "loading"
    : pinsQuery.isError
      ? "error"
      : visible.length === 0 && !pendingDelete
        ? "empty"
        : "ready";

  return (
    <TablePage
      header={<PageHeader title={title} count={status === "ready" ? visible.length : undefined} />}
    >
      {operationError || pendingDelete ? (
        <div className="flex flex-col gap-3 px-6 pb-4">
          {operationError ? (
            <Alert tone="danger" onDismiss={() => setOperationError(null)}>
              {operationError}
            </Alert>
          ) : null}
          {pendingDelete ? (
            <Alert
              tone="neutral"
              action={
                <Button size="sm" onClick={undoDelete}>
                  {t("common.undo", "Undo")}
                </Button>
              }
            >
              {t("lumilio.pins.removePending", "{{title}} will be removed in 5 seconds.", {
                title: pendingDelete.pin.title || t("lumilio.widgets.untitled", "Untitled"),
              })}
            </Alert>
          ) : null}
        </div>
      ) : null}

      <CollectionState
        status={status}
        loading={<PinboardSkeleton />}
        empty={
          <EmptyState
            className="px-6"
            icon="pinboard"
            title={t("lumilio.pins.emptyTitle", "Nothing is pinned")}
            sentence={t(
              "lumilio.pins.empty",
              "Pin a result from Lumilio Agent to keep it on your Pinboard.",
            )}
          />
        }
        error={{
          message: t("lumilio.pins.loadFailed", "Your pins could not be loaded."),
          onRetry: () => void pinsQuery.refetch(),
        }}
      >
        <ul
          aria-label={title}
          className="grid grid-cols-[repeat(auto-fill,minmax(20rem,1fr))] gap-4 px-6 pb-8"
        >
          {visible.map((pin) => (
            <li key={pin.pin_id}>
              <PinCard
                pin={pin}
                onRename={(nextTitle) =>
                  renameMutation.mutate({
                    params: { path: { id: pin.pin_id! } },
                    body: { title: nextTitle },
                  })
                }
                onViewChange={(widget) => {
                  if (widget === pin.widget) return;
                  updateViewMutation.mutate({
                    params: { path: { id: pin.pin_id! } },
                    body: { widget },
                  });
                }}
                onRemove={() => scheduleDelete(pin)}
              />
            </li>
          ))}
        </ul>
      </CollectionState>
    </TablePage>
  );
}
