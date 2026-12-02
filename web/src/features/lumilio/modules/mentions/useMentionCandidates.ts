import { useMemo } from "react";
import type { IslandMention } from "@lumilio/ui";
import { useAssetFilterOptions } from "@/features/assets";
import { useAlbumOptions } from "@/lib/albums/useAlbumOptions";
import { useCapabilities } from "@/lib/capabilities/useCapabilities";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n.tsx";
import { createMentionSources, type MentionPayload, type MentionType } from "./mentionSources";

const MENTION_TYPES: MentionType[] = ["person", "album", "pin", "camera", "lens"];

/** The picker's identity for a mention; the payload keeps type and id apart. */
export function mentionKey(type: string, id: string): string {
  return `${type}:${id}`;
}

/** The typed payload a picked candidate sends; labels are never parsed back into identity. */
export function toMentionPayload(item: IslandMention): MentionPayload {
  const separator = item.id.indexOf(":");
  return {
    type: item.kind as MentionType,
    id: separator >= 0 ? item.id.slice(separator + 1) : item.id,
    label: item.label,
  };
}

/**
 * Every `@` candidate, flat and typed: people, albums, pins, cameras, and
 * lenses. The queries run only while `enabled`, so a closed picker costs
 * nothing; `failed` says when one source is missing.
 */
export function useMentionCandidates(enabled: boolean): {
  candidates: IslandMention[];
  failed: boolean;
} {
  const { t } = useI18n();
  const peopleQuery = $api.useQuery(
    "get",
    "/api/v1/people",
    { params: { query: { limit: 200, offset: 0 } } },
    { enabled },
  );
  const albumsQuery = useAlbumOptions(enabled);
  // Pins live behind the assistant gate; when it is off the endpoint answers
  // 404, which must not start React Query's retry loop.
  const capabilitiesQuery = useCapabilities();
  const agentEnabled = capabilitiesQuery.capabilities?.llm?.agentEnabled ?? false;
  const pinsQuery = $api.useQuery(
    "get",
    "/api/v1/agent/pins",
    {},
    { enabled: enabled && agentEnabled, retry: false },
  );
  const filterOptionsQuery = useAssetFilterOptions(enabled);

  const candidates = useMemo(() => {
    const kindLabel: Record<MentionType, string> = {
      person: t("lumilio.mention.person", "Person"),
      album: t("lumilio.mention.album", "Album"),
      pin: t("lumilio.mention.pin", "Pin"),
      camera: t("lumilio.mention.camera", "Camera"),
      lens: t("lumilio.mention.lens", "Lens"),
    };
    const sources = createMentionSources({
      people: peopleQuery.data?.people ?? [],
      albums: albumsQuery.data?.albums ?? [],
      pins: pinsQuery.data ?? [],
      cameras: filterOptionsQuery.data?.camera_models ?? [],
      lenses: filterOptionsQuery.data?.lenses ?? [],
    });
    return MENTION_TYPES.flatMap((type) =>
      (
        sources.find((source) => source.type === type)?.search("", Number.POSITIVE_INFINITY) ?? []
      ).map((entity) => ({
        id: mentionKey(entity.type, entity.id),
        kind: entity.type,
        kindLabel: kindLabel[entity.type],
        label: entity.label,
      })),
    );
  }, [t, peopleQuery.data, albumsQuery.data, pinsQuery.data, filterOptionsQuery.data]);

  const failed =
    enabled &&
    (peopleQuery.isError ||
      albumsQuery.isError ||
      pinsQuery.isError ||
      filterOptionsQuery.isError ||
      capabilitiesQuery.isError);

  return { candidates, failed };
}
