import { useEffect } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Check, X } from "lucide-react";
import { Alert, Button, Spinner } from "@lumilio/ui";
import { MusicAgentResult } from "@/features/music";
import { useI18n } from "@/lib/i18n.tsx";
import { useLumilioChatStore } from "../../../state/chatStore";
import type { ConfirmationInfo, ConfirmBlock as ConfirmBlockData } from "../../../model/chatTypes";

interface ConfirmBlockProps {
  block: ConfirmBlockData;
}

const getAction = (info: ConfirmationInfo | undefined) => info?.action ?? info?.Action;
const getCount = (info: ConfirmationInfo | undefined) => info?.count ?? info?.Count;
const getLegacyMessage = (info: ConfirmationInfo | undefined) => info?.message ?? info?.Message;
const getTitle = (info: ConfirmationInfo | undefined) => info?.title ?? info?.Title;

/** Inline confirmation for a paused consequential action. It does not claim
 * success until a durable effect receipt arrives from the server. Every action
 * the assistant can pause on (add to an album, create an album, save a
 * playlist, like, tag) is reversible, so the primary button is the ink
 * "Confirm"; an irreversible action would use a danger button naming its verb
 * and object. */
export function ConfirmBlock({ block }: ConfirmBlockProps) {
  const { t } = useI18n();
  const confirmInterrupt = useLumilioChatStore((state) => state.confirmInterrupt);

  const threadId = useLumilioChatStore((state) => state.threadId);
  const queryClient = useQueryClient();
  const playlistId = block.receipt?.playlist_id;
  useEffect(() => {
    if (block.state !== "committed" || !playlistId) return;
    for (const path of [
      "/api/v1/music/playlists",
      "/api/v1/music/playlists/{id}",
      "/api/v1/music/playlists/{id}/entries",
    ])
      void queryClient.invalidateQueries({ queryKey: ["get", path] });
  }, [block.state, playlistId, queryClient]);

  const rootCause = block.interrupt.InterruptContexts.find((context) => context.IsRootCause);
  if (!rootCause) return null;

  const info = rootCause.Info;
  const action = getAction(info);
  const count = getCount(info);
  const title = getTitle(info);
  const message =
    action === "save_music_playlist" && title && typeof count === "number"
      ? info?.playlist_id
        ? t("music.agent.confirmAppend", "Append {{count}} tracks to “{{title}}”?", {
            count,
            title,
          })
        : t("music.agent.confirmCreate", "Create “{{title}}” with {{count}} tracks?", {
            count,
            title,
          })
      : action === "create_album" && title && typeof count === "number"
        ? t("lumilio.chat.confirmation.createAlbum", { count, title })
        : action === "add_to_album" && typeof count === "number"
          ? t("lumilio.chat.confirmation.addToAlbum", "Add {{count}} photos to this album?", {
              count,
            })
          : getLegacyMessage(info);

  const submitting =
    block.state === "submitting_approval" || block.state === "submitting_rejection";
  const canRespond = block.state === "pending" || block.state === "failed";

  return (
    <section
      aria-label={t("lumilio.chat.confirmation.title")}
      className="my-3 flex flex-col gap-2 rounded-lg border border-border-strong bg-bg-sunken p-3"
    >
      <h3 className="text-body font-medium">{t("lumilio.chat.confirmation.title")}</h3>
      {message && <p className="text-body text-fg">{message}</p>}

      {action === "save_music_playlist" && info?.skip_existing && (
        <p className="text-caption text-fg-muted">
          {t("music.agent.skipExisting", "Tracks already in the playlist will be skipped.")}
        </p>
      )}
      {action === "save_music_playlist" &&
        info?.ref_id &&
        threadId &&
        (block.state === "pending" || block.state === "failed") && (
          <MusicAgentResult refId={info.ref_id} threadId={threadId} />
        )}
      {block.state === "committed" && playlistId && (
        <Link
          className="w-fit text-body text-accent-text underline-offset-2 hover:underline"
          to={`/music/playlists/${playlistId}`}
        >
          {t("music.agent.openPlaylist", "Open playlist")}
        </Link>
      )}
      {block.state === "committed" && (
        <p className="flex items-start gap-2 text-caption text-fg" role="status">
          <Check className="mt-0.5 size-3.5 shrink-0 text-success" aria-hidden />
          <span>
            {block.receipt?.message ?? t("lumilio.chat.confirmation.committed", "Applied")}
          </span>
        </p>
      )}
      {block.state === "rejected" && (
        <p className="flex items-start gap-2 text-caption text-fg-muted" role="status">
          <X className="mt-0.5 size-3.5 shrink-0" aria-hidden />
          <span>
            {block.receipt?.message ?? t("lumilio.chat.confirmation.rejected", "Cancelled")}
          </span>
        </p>
      )}
      {block.state === "cancelled" && (
        <p className="text-caption text-fg-muted">{t("lumilio.messages.stopped", "Stopped")}</p>
      )}
      {submitting && (
        <p className="flex items-center gap-2 text-caption text-fg-muted" role="status">
          <Spinner size={12} label={null} />
          {block.state === "submitting_approval"
            ? t("lumilio.chat.confirmation.applying", "Applying after server confirmation…")
            : t("lumilio.chat.confirmation.rejecting", "Cancelling on the server…")}
        </p>
      )}
      {block.state === "failed" && (
        <Alert tone="danger">
          {block.error ??
            t("lumilio.chat.confirmation.failed", "The action was not confirmed. Retry safely.")}
        </Alert>
      )}

      {canRespond && (
        <div className="flex gap-2 pt-1">
          <Button variant="ink" onClick={() => void confirmInterrupt(rootCause.ID, true)}>
            {block.state === "failed"
              ? t("lumilio.chat.confirmation.retry", "Retry confirm")
              : t("lumilio.chat.confirmation.confirm")}
          </Button>
          <Button variant="outline" onClick={() => void confirmInterrupt(rootCause.ID, false)}>
            {t("common.cancel")}
          </Button>
        </div>
      )}
    </section>
  );
}
