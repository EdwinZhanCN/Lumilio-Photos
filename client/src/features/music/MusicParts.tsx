// The small parts every music page shares, each web/'s of the same name:
// MusicArtwork, MusicPagination, MusicDetailStatus, useMusicFeedback (as
// musicFeedback and FeedbackLine), MusicFavoriteButton, MusicLikeButton and
// MusicRating.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, IconButton, Link } from "lumilio-ui";
import { CollectionState } from "../../components/collection";
import { LedgerPage, PageHeader, TablePage } from "../../components/page";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { setTrackLiked, setTrackRating, updateAlbum, updateArtist } from "./api";
import type { MusicTrack } from "./model";

export type ArtworkSize = "row" | "dock" | "cover" | "album" | "now";

const artworkBox: Record<ArtworkSize, Record<string, number | string>> = {
  row: { width: 32, height: 32 },
  dock: { width: 40, height: 40 },
  album: { width: 200, maxWidth: "100%", aspectRatio: 1 },
  cover: { width: "100%", aspectRatio: 1 },
  now: { width: "100%", aspectRatio: 1 },
};
const artworkThumbnail = { row: "small", dock: "small", cover: "medium", album: "large", now: "large" } as const;

/**
 * The person's own artwork at 4 px radius. Without artwork (or when it fails
 * to load) the tile is an empty `bg-sunken` square of the same size: no icon
 * stands in for a picture.
 */
export function MusicArtwork(props: { assetId?: string; alt: string; size: ArtworkSize; class?: string }) {
  const failed = signal<string | undefined>(undefined);
  return (
    <View
      role={props.alt ? "image" : undefined}
      accessibilityLabel={props.alt || undefined}
      accessibilityElementsHidden={!props.alt}
      class={`shrink-0 overflow-hidden rounded-sm ${props.class ?? "bg-bg-sunken"}`}
      style={artworkBox[props.size]}
    >
      <If when={props.assetId && failed() !== props.assetId}>
        <Image
          src={assetUrls.thumbnail(props.assetId!, artworkThumbnail[props.size])}
          accessibilityElementsHidden
          onError={() => failed.set(props.assetId)}
          style={{ width: "100%", height: "100%", objectFit: "cover" }}
        />
      </If>
    </View>
  );
}

/** Previous and Next for a list that pages by offset, with the range it shows between them. */
export function MusicPagination(props: { offset: number; pageSize: number; total: number; busy?: boolean; onPrevious: () => void; onNext: () => void }) {
  const start = () => Math.min(props.offset + 1, props.total);
  const end = () => Math.min(props.offset + props.pageSize, props.total);
  return (
    <View role="navigation" accessibilityLabel={t("music.pagination.label")} class="flex-row items-center justify-between gap-3 py-4">
      <Button size="sm" label={t("common.previous")} disabled={props.offset === 0 || props.busy} onPress={props.onPrevious} />
      <Text class="text-xs tabular-nums text-fg-muted">{t("music.pagination.range", { start: start(), end: end(), total: props.total })}</Text>
      <Button size="sm" label={t("common.next")} disabled={end() >= props.total || props.busy} onPress={props.onNext} />
    </View>
  );
}

/**
 * A detail page while it loads or after it failed: the page grammar with a
 * static title and the shared collection states, so nothing shifts when the
 * data arrives.
 */
export function MusicDetailStatus(props: { title: string; status: "loading" | "error"; onRetry?: () => void; grammar?: "table" | "ledger" }) {
  const body = () => (
    <CollectionState status={props.status} empty={null} error={{ message: t("music.detail.error"), onRetry: props.onRetry }}>
      {null}
    </CollectionState>
  );
  return (
    <If when={props.grammar === "ledger"} else={<TablePage header={<PageHeader named title={props.title} />}>{body()}</TablePage>}>
      <LedgerPage header={<PageHeader named title={props.title} />}>{body()}</LedgerPage>
    </If>
  );
}

export type MusicFeedback = ReturnType<typeof musicFeedback>;

/**
 * web/'s useMusicFeedback: runs one music action at a time. `status` lets a
 * dialog show the failure inside itself; FeedbackLine is the quiet sentence
 * for a page.
 */
export function musicFeedback() {
  const status = signal<"idle" | "pending" | "success" | "error">("idle");
  let busy = false;
  async function run(action: () => Promise<unknown>): Promise<boolean> {
    if (busy) return false;
    busy = true;
    status.set("pending");
    try {
      await action();
      status.set("success");
      return true;
    } catch {
      status.set("error");
      return false;
    } finally {
      busy = false;
    }
  }
  return {
    run,
    status,
    reset: () => status.set("idle"),
    pending: () => status() === "pending",
    message: () => (status() === "error" ? t("music.feedback.error") : status() === "success" ? t("music.feedback.success") : ""),
  };
}

export function FeedbackLine(props: { feedback: MusicFeedback }) {
  return (
    <>
      <If when={props.feedback.status() === "error"}>
        <Text role="alert" class="text-xs text-danger">
          {props.feedback.message()}
        </Text>
      </If>
      <If when={props.feedback.status() === "success"}>
        <Text accessibilityLiveRegion="polite" class="text-xs text-fg-muted">
          {props.feedback.message()}
        </Text>
      </If>
    </>
  );
}

/** Favourite toggle of a Music Album or an Artist, at its revision. */
export function FavoriteButton(props: { kind: "album" | "artist"; id?: string; favorite?: boolean; revision?: number; onChanged: () => void }) {
  const feedback = musicFeedback();
  const toggle = () =>
    void feedback
      .run(async () => {
        const body = { favorite: !props.favorite, revision: props.revision };
        if (props.kind === "album") await updateAlbum(props.id ?? "", body);
        else await updateArtist(props.id ?? "", body);
      })
      .then((ok) => ok && props.onChanged());
  return (
    <>
      <IconButton
        label={props.favorite ? t("music.actions.unfavorite") : t("music.actions.favorite")}
        pressed={Boolean(props.favorite)}
        pending={feedback.pending()}
        disabled={!props.id}
        icon={<Icon name="lucide/heart" />}
        onPress={toggle}
      />
      <FeedbackLine feedback={feedback} />
    </>
  );
}

// Likes confirmed in this session, by track: every like control (a row, the
// dock, the track page, a row's menu) reads and writes these, as web/'s
// shared query cache keeps them in step.
const confirmedLikes = signal<Record<string, boolean>>({});
const pendingLikes = signal<Record<string, boolean>>({});

/** Whether a track is liked: the last confirmed change, else the track's own fact. */
export const isLiked = (track?: MusicTrack) => {
  const id = track?.track_id;
  if (!id) return false;
  return confirmedLikes()[id] ?? Boolean(track?.liked);
};
export const likePending = (track?: MusicTrack) => Boolean(track?.track_id && pendingLikes()[track.track_id]);

/** Flips a track's like on the Server (web/'s useTrackLike toggle). */
export async function toggleLike(track: MusicTrack): Promise<void> {
  const id = track.track_id;
  if (!id || pendingLikes()[id]) return;
  const next = !isLiked(track);
  pendingLikes.update((all) => ({ ...all, [id]: true }));
  try {
    await setTrackLiked(id, next);
    confirmedLikes.update((all) => ({ ...all, [id]: next }));
  } finally {
    pendingLikes.update((all) => ({ ...all, [id]: false }));
  }
}

/**
 * The like toggle of one track (web/'s MusicLikeButton): a confirmed change
 * shows at once everywhere; a failure says so beside it and keeps the last
 * confirmed state.
 */
export function LikeButton(props: { track?: MusicTrack; onMedia?: boolean; onChanged?: () => void }) {
  const failed = signal(false);
  const toggle = () => {
    if (!props.track) return;
    failed.set(false);
    void toggleLike(props.track).then(
      () => props.onChanged?.(),
      () => failed.set(true),
    );
  };
  return (
    <View class="shrink-0 flex-row items-center gap-1">
      <IconButton
        size="sm"
        onMedia={props.onMedia}
        label={isLiked(props.track) ? t("music.actions.unlike") : t("music.actions.like")}
        pressed={isLiked(props.track)}
        disabled={!props.track?.track_id || likePending(props.track)}
        icon={<Icon name="lucide/heart" />}
        onPress={toggle}
      />
      <If when={failed()}>
        <Text role="alert" class={`text-xs ${props.onMedia ? "text-on-media" : "text-danger"}`}>
          {t("music.likeError")}
        </Text>
      </If>
    </View>
  );
}

/**
 * Zero to five stars, shared with the Asset (web/'s MusicRating). The chosen
 * star is pressed; the stars up to it are drawn in the accent colour.
 */
export function MusicRating(props: { track: MusicTrack; onMedia?: boolean }) {
  // A rating saved here shows at once; the track given may be an older copy.
  const local = signal<{ id: string; rating: number } | null>(null);
  const rating = () => {
    const own = local();
    if (own && own.id === props.track.track_id) return own.rating;
    return props.track.rating ?? 0;
  };
  const feedback = musicFeedback();
  const save = (value: number) => {
    const id = props.track.track_id;
    if (!id) return;
    void feedback.run(async () => {
      await setTrackRating(id, value);
      local.set({ id, rating: value });
    });
  };
  return (
    <View class="gap-1">
      <View role="group" accessibilityLabel={t("music.rating.title")} class="flex-row flex-wrap items-center gap-1">
        <Each of={[1, 2, 3, 4, 5]} key={(value) => value}>
          {(value) => (
            <IconButton
              size="sm"
              onMedia={props.onMedia}
              disabled={feedback.pending() || !props.track.track_id}
              label={tn("music.rating.stars", value())}
              pressed={rating() === value()}
              icon={<Icon name="lucide/star" class={value() <= rating() ? (props.onMedia ? "text-on-media" : "text-accent-text") : undefined} />}
              onPress={() => save(value())}
            />
          )}
        </Each>
        <Button size="sm" variant="ghost" label={t("music.rating.clear")} disabled={feedback.pending() || rating() === 0} onPress={() => save(0)} />
      </View>
      <FeedbackLine feedback={feedback} />
    </View>
  );
}

/** Credits as web/'s comma-separated artist links: quiet words, each a link when the artist is known. */
export function Credits(props: { names: { id?: string; name: string }[]; fallback: string; onOpen: (id: string) => void; size?: "xs" | "sm" }) {
  const text = () => (props.size === "sm" ? "text-sm" : "text-xs");
  return (
    <View class="min-w-0 flex-row flex-wrap items-center">
      <If when={props.names.length > 0} else={<Text class={`truncate ${text()} text-fg-muted`}>{props.fallback}</Text>}>
        <Each of={props.names} key={(credit, index) => credit.id ?? `${credit.name}:${index}`}>
          {(credit, index) => (
            <View class="flex-row items-center">
              <If when={index() > 0}>
                <Text class={`${text()} text-fg-muted`}>{", "}</Text>
              </If>
              <If when={credit().id} else={<Text class={`${text()} text-fg-muted`}>{credit().name}</Text>}>
                <TextLinkMuted size={props.size} label={credit().name} onPress={() => props.onOpen(credit().id!)} />
              </If>
            </View>
          )}
        </Each>
      </If>
    </View>
  );
}

/**
 * web/'s quiet music link: muted words. It takes presses inside a pressable
 * table row's cell (which lets presses through to the row).
 */
export function TextLinkMuted(props: { label: string; onPress: () => void; size?: "xs" | "sm" }) {
  return (
    <Link label={props.label} onPress={props.onPress} class="min-w-0 self-start" style={{ pointerEvents: "auto" }}>
      <Text class={`truncate ${props.size === "sm" ? "text-sm" : "text-xs"} text-fg-muted`}>{props.label}</Text>
    </Link>
  );
}
