import { useEffect } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { ApprovalCard } from "@lumilio/ui";
import { MusicAgentResult } from "@/features/music";
import { useI18n } from "@/lib/i18n.tsx";
import { useLumilioChatStore } from "../../../state/chatStore";
import type { ConfirmBlock as ConfirmBlockData } from "../../../model/chatTypes";
import { confirmationInfo, useConfirmationMessage } from "./confirmationCopy";

interface ConfirmBlockProps {
  block: ConfirmBlockData;
}

/** Inline confirmation for a paused consequential action. It does not claim
 * success until a durable effect receipt arrives from the server. Every action
 * the assistant can pause on (add to an album, create an album, save a
 * playlist, like, tag) is reversible, so the primary button is the ink
 * "Confirm"; an irreversible action would use a danger button naming its verb
 * and object. */
export function ConfirmBlock({ block }: ConfirmBlockProps) {
  const { t } = useI18n();
  const confirmInterrupt = useLumilioChatStore((state) => state.confirmInterrupt);
  const messageFor = useConfirmationMessage();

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

  const { rootCause, info, action } = confirmationInfo(block);
  if (!rootCause) return null;

  const outcome =
    block.state === "committed"
      ? (block.receipt?.message ?? t("lumilio.chat.confirmation.committed", "Applied"))
      : block.state === "rejected"
        ? (block.receipt?.message ?? t("lumilio.chat.confirmation.rejected", "Cancelled"))
        : block.state === "cancelled"
          ? t("lumilio.messages.stopped", "Stopped")
          : block.state === "submitting_approval"
            ? t("lumilio.chat.confirmation.applying", "Applying after server confirmation…")
            : block.state === "submitting_rejection"
              ? t("lumilio.chat.confirmation.rejecting", "Cancelling on the server…")
              : undefined;

  const waiting = block.state === "pending" || block.state === "failed";
  const extra =
    action === "save_music_playlist" ? (
      <div className="flex flex-col gap-2">
        {info?.skip_existing && (
          <p className="text-caption text-fg-muted">
            {t("music.agent.skipExisting", "Tracks already in the playlist will be skipped.")}
          </p>
        )}
        {info?.ref_id && threadId && waiting && (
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
      </div>
    ) : null;

  return (
    <ApprovalCard
      heading={t("lumilio.chat.confirmation.title")}
      message={messageFor(block) || undefined}
      state={block.state}
      outcome={outcome}
      error={
        block.error ??
        t("lumilio.chat.confirmation.failed", "The action was not confirmed. Retry safely.")
      }
      confirmLabel={
        block.state === "failed"
          ? t("lumilio.chat.confirmation.retry", "Retry confirm")
          : t("lumilio.chat.confirmation.confirm")
      }
      cancelLabel={t("common.cancel")}
      onConfirm={() => void confirmInterrupt(rootCause.ID, true)}
      onCancel={() => void confirmInterrupt(rootCause.ID, false)}
    >
      {extra}
    </ApprovalCard>
  );
}
