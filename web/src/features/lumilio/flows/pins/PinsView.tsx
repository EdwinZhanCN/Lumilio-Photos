import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Alert, Button } from "@lumilio/ui";
import { EmptyState } from "@/components/collection";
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

interface PinsViewProps {
  /** The panel fills the content area: lay pins out in columns. */
  wide: boolean;
  /** Step the panel aside when a pin opens in the library on a narrow screen. */
  onOpenPin?: () => void;
}

/** The Pins tab: every result the person kept, as cards. Removing a pin waits
 * five seconds with an Undo, because it is reversible until then. */
export function PinsView({ wide, onOpenPin }: PinsViewProps) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const pinsQuery = useAgentPins(true);
  const pins = useMemo(() => pinsQuery.data ?? [], [pinsQuery.data]);
  const [operationError, setOperationError] = useState<string | null>(null);
  const [pendingDelete, setPendingDelete] = useState<PendingDelete | null>(null);
  const pendingDeleteRef = useRef<PendingDelete | null>(null);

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

  if (pinsQuery.isLoading) {
    return (
      <div role="status" className="p-4 text-body text-fg-muted">
        {t("common.loading", "Loading")}
      </div>
    );
  }

  if (pinsQuery.isError) {
    return (
      <div className="p-4">
        <Alert
          tone="danger"
          action={
            <Button size="sm" onClick={() => void pinsQuery.refetch()}>
              {t("common.retry", "Retry")}
            </Button>
          }
        >
          {t("lumilio.pins.loadFailed", "Your pins could not be loaded.")}
        </Alert>
      </div>
    );
  }

  const visible = pendingDelete ? pins.filter((pin) => pin.pin_id !== pendingDelete.pin.pin_id) : pins;

  return (
    <div className="flex flex-col gap-3 p-4">
      {operationError && (
        <Alert tone="danger" onDismiss={() => setOperationError(null)}>
          {operationError}
        </Alert>
      )}
      {pendingDelete && (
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
      )}
      {visible.length === 0 && !pendingDelete ? (
        <EmptyState
          icon="assistant"
          title={t("lumilio.pins.emptyTitle", "Nothing is pinned")}
          sentence={t(
            "lumilio.pins.empty",
            "Pin a result from the conversation to keep it here.",
          )}
        />
      ) : (
        <ul
          className={
            wide
              ? "grid grid-cols-[repeat(auto-fill,minmax(20rem,1fr))] gap-3"
              : "flex flex-col gap-3"
          }
        >
          {visible.map((pin) => (
            <li key={pin.pin_id}>
              <PinCard
                pin={pin}
                onOpen={onOpenPin}
                onRename={(title) =>
                  renameMutation.mutate({
                    params: { path: { id: pin.pin_id! } },
                    body: { title },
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
      )}
    </div>
  );
}
