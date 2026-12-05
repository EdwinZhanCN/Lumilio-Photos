import { useCallback } from "react";
import { useI18n } from "@/lib/i18n.tsx";
import type { ConfirmationInfo, ConfirmBlock } from "../../../model/chatTypes";

const getAction = (info: ConfirmationInfo | undefined) => info?.action ?? info?.Action;
const getCount = (info: ConfirmationInfo | undefined) => info?.count ?? info?.Count;
const getLegacyMessage = (info: ConfirmationInfo | undefined) => info?.message ?? info?.Message;
const getTitle = (info: ConfirmationInfo | undefined) => info?.title ?? info?.Title;

export function confirmationInfo(block: ConfirmBlock) {
  const rootCause = block.interrupt.InterruptContexts.find((context) => context.IsRootCause);
  const info = rootCause?.Info;
  return { rootCause, info, action: getAction(info) };
}

/**
 * The question a paused action asks, naming its object and count: the
 * same words on the panel's card and in the island. Empty when the action
 * carries nothing to say beyond the card's heading.
 */
export function useConfirmationMessage(): (block: ConfirmBlock) => string {
  const { t } = useI18n();
  return useCallback(
    (block: ConfirmBlock) => {
      const { info, action } = confirmationInfo(block);
      const count = getCount(info);
      const title = getTitle(info);
      if (action === "save_music_playlist" && title && typeof count === "number") {
        return info?.playlist_id
          ? t("music.agent.confirmAppend", "Append {{count}} tracks to “{{title}}”?", {
              count,
              title,
            })
          : t("music.agent.confirmCreate", "Create “{{title}}” with {{count}} tracks?", {
              count,
              title,
            });
      }
      if (action === "create_album" && title && typeof count === "number") {
        return t("lumilio.chat.confirmation.createAlbum", { count, title });
      }
      if (action === "add_to_album" && typeof count === "number") {
        return t("lumilio.chat.confirmation.addToAlbum", "Add {{count}} assets to this album?", {
          count,
        });
      }
      return getLegacyMessage(info) ?? "";
    },
    [t],
  );
}
