import { useState } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Check, Pin } from "lucide-react";
import { Button } from "@lumilio/ui";
import { $api } from "@/lib/http-commons/queryClient";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";

interface PinButtonProps {
  refId: string;
  threadId: string;
  widget: string;
  title?: string;
  /** Called with the created pin id once persisted on the server. */
  onPinned?: (pinId: string | undefined) => void;
  /** Called when the user follows the Pinboard link after pinning. */
  onNavigate?: () => void;
}

/** Pins a Lumilio Agent result to Pinboard (POST /agent/pins). The pin copies
 * the ref snapshot server-side, so it outlives the conversation. */
export function PinButton({
  refId,
  threadId,
  widget,
  title,
  onPinned,
  onNavigate,
}: PinButtonProps) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const [pinned, setPinned] = useState(false);
  const mutation = $api.useMutation("post", "/api/v1/agent/pins", {
    onSuccess: (data) => {
      setPinned(true);
      onPinned?.(data?.pin_id);
      void queryClient.invalidateQueries({
        queryKey: ["get", "/api/v1/agent/pins"],
      });
    },
  });

  if (pinned) {
    return (
      <span role="status" className="inline-flex h-7 items-center gap-2 text-caption text-fg-muted">
        <span className="inline-flex items-center gap-1">
          <Check className="size-3.5" aria-hidden />
          {t("lumilio.widgets.pinned", "Pinned")}
        </span>
        <Link
          to="/collections/pinboard"
          onClick={onNavigate}
          className="text-accent-text underline-offset-2 hover:underline"
        >
          {t("shell.nav.pinboard", "Pinboard")}
        </Link>
      </span>
    );
  }

  return (
    <span className="inline-flex items-center gap-2">
      {mutation.isError && (
        <span role="alert" className="text-caption text-danger">
          {localizeAPIProblem(
            mutation.error,
            t,
            t("lumilio.widgets.pinFailed", "This result could not be pinned."),
          )}
        </span>
      )}
      <Button
        size="sm"
        variant="ghost"
        leadingIcon={<Pin />}
        pending={mutation.isPending}
        onClick={() =>
          mutation.mutate({
            body: {
              ref_id: refId,
              thread_id: threadId,
              title: title ?? "",
              widget,
            },
          })
        }
      >
        {t("lumilio.widgets.pin", "Pin")}
      </Button>
    </span>
  );
}
