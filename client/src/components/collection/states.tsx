// The states every collection renders through (mirrors
// web/src/components/collection/states.tsx): loading, empty, filtered-empty,
// error and ready are each designed once. `CollectionStatus` is a
// discriminated union, so a page that forgets a state fails type-checking.
import { Image, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Alert, Button, Heading, headingFace, Icon, isLumi, partClass, printsArt, Skeleton, Spinner, type IconName, type TilePart } from "lumilio-ui";

export interface EmptyStateProps {
  /** One tier-one icon at 32 px in `fg-faint`. It replaces illustration and is never boxed. */
  icon?: IconName;
  title: string;
  /** One sentence. */
  sentence?: string;
  /** At most one action. */
  action?: JSX.Element;
  /** The part whose collection holds nothing yet: Lumi draws it as that part's tile. */
  part?: TilePart;
}

/** The one empty state: an optional icon, a title, one sentence, at most one action, left-aligned. */
export function EmptyState(props: EmptyStateProps) {
  return (
    <If when={isLumi() && props.part} else={<PlainEmptyState {...props} />}>
      <EmptyTile {...props} part={props.part!} />
    </If>
  );
}

const TILE_WIDTH = 480;
const TILE_ART_HEIGHT = 168;

/** Lumi's empty collection: the words on the part's tile, above blank prints and Lumi. The action sits under it, on the page. */
function EmptyTile(props: EmptyStateProps & { part: TilePart }) {
  const width = signal(TILE_WIDTH);
  return (
    <View testID="empty-tile" class="w-full items-start gap-4 py-2" style={{ maxWidth: TILE_WIDTH }}>
      <View
        class={`w-full overflow-hidden rounded-lg ${partClass[props.part].ground}`}
        onLayout={(e) => {
          if (e.bounds.size.width > 0) width.set(Math.round(e.bounds.size.width));
        }}
      >
        <View class="gap-1.5 px-6 pt-5">
          <Text role="header" accessibilityLevel={2} class={`text-2xl ${headingFace()} ${partClass[props.part].ink}`}>
            {props.title}
          </Text>
          <If when={props.sentence}>
            <Text class={`text-sm ${partClass[props.part].ink}`}>{props.sentence!}</Text>
          </If>
        </View>
        <Image src={printsArt(props.part, "curious", width(), TILE_ART_HEIGHT)} accessibilityElementsHidden fadeDuration={0} style={{ width: width(), height: TILE_ART_HEIGHT }} />
      </View>
      {props.action}
    </View>
  );
}

function PlainEmptyState(props: EmptyStateProps) {
  return (
    <View class="max-w-md items-start gap-2 py-10">
      <If when={props.icon}>
        <View class="mb-1 text-fg-faint">
          <Icon name={props.icon!} size={32} />
        </View>
      </If>
      <Heading level={2}>{props.title}</Heading>
      <If when={props.sentence}>
        <Text class="text-sm text-fg-muted">{props.sentence!}</Text>
      </If>
      <If when={props.action}>
        <View class="pt-2">{props.action}</View>
      </If>
    </View>
  );
}

export type CollectionStatus = "loading" | "empty" | "filtered-empty" | "error" | "ready";

export interface CollectionStateProps {
  status: CollectionStatus;
  /** Shown while loading. Defaults to static skeleton rows. */
  loading?: JSX.Element;
  /** An `EmptyState`: the collection holds nothing. */
  empty: JSX.Element;
  /** Filters hide everything: says so and offers a way to clear them. */
  filteredEmpty?: { onClear: () => void; title?: string; sentence?: string };
  /** The load failed: a localized message and a retry path. */
  error: { message?: string; onRetry?: () => void };
  /** The collection, when ready. */
  children?: JSX.Element;
}

/** Every collection renders through this. */
export function CollectionState(props: CollectionStateProps) {
  return (
    <>
      <If when={props.status === "ready"}>{props.children}</If>
      <If when={props.status === "loading"}>
        <View accessibilityState={{ busy: true }} accessibilityLabel={t("common.loading")}>
          {props.loading ?? (
            <View class="gap-2 py-2">
              <Skeleton width={160} height={16} />
              <Skeleton height={112} />
              <Skeleton height={112} />
            </View>
          )}
        </View>
      </If>
      <If when={props.status === "empty"}>{props.empty}</If>
      <If when={props.status === "filtered-empty"}>
        <EmptyState
          title={props.filteredEmpty?.title ?? t("collectionState.filteredEmpty.title")}
          sentence={props.filteredEmpty?.sentence ?? t("collectionState.filteredEmpty.sentence")}
          action={props.filteredEmpty ? <Button label={t("collectionState.filteredEmpty.clear")} onPress={props.filteredEmpty.onClear} /> : undefined}
        />
      </If>
      <If when={props.status === "error"}>
        <Alert tone="danger" title={t("collectionState.error.title")} action={props.error.onRetry ? <Button size="sm" label={t("common.retry")} onPress={props.error.onRetry} /> : undefined}>
          {props.error.message ?? null}
        </Alert>
      </If>
    </>
  );
}

export interface LoadMoreProps {
  /** `idle` more can be loaded; `pending` loading; `error` the last page failed. */
  status: "idle" | "pending" | "error";
  onLoadMore: () => void;
  errorMessage?: string;
}

/** The end of a paginated collection: load more, pending, or failed with a retry (a side panel's, Map's). */
export function LoadMore(props: LoadMoreProps) {
  return (
    <View class="flex-row items-center gap-3 py-4">
      <If when={props.status === "pending"} else={<Button label={props.status === "error" ? t("common.retry") : t("collectionState.loadMore")} onPress={props.onLoadMore} />}>
        <View class="flex-row items-center gap-2">
          <Spinner label={t("common.loading")} />
          <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
        </View>
      </If>
      <If when={props.status === "error"}>
        <Text role="alert" class="text-xs text-danger">
          {props.errorMessage ?? t("collectionState.loadMoreFailed")}
        </Text>
      </If>
    </View>
  );
}

/** The end of a collection that loads its next page by itself (`TileList`); `LoadMore`'s statuses. */
export interface LoadMoreFooterProps {
  /** `idle`: nothing to show (the list loads the next page as its end nears); `pending`: loading; `error`: the last page failed. */
  status: LoadMoreProps["status"];
  /** Loads the failed page again. */
  onRetry: () => void;
  errorMessage?: string;
}

/**
 * `LoadMore` without the button, at one fixed height (64 px, the band
 * `LoadMore` takes), so the grid above never moves as loading starts and
 * stops: a spinner while the next page loads, Retry with the reason when it
 * failed, an empty band otherwise.
 */
export function LoadMoreFooter(props: LoadMoreFooterProps) {
  return (
    <View class="h-16 flex-row items-center gap-3 overflow-hidden">
      <If when={props.status === "pending"}>
        <View class="flex-row items-center gap-2">
          <Spinner label={t("common.loading")} />
          <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
        </View>
      </If>
      <If when={props.status === "error"}>
        <>
          <Button label={t("common.retry")} onPress={props.onRetry} />
          <Text role="alert" class="min-w-0 flex-1 truncate text-xs text-danger">
            {props.errorMessage ?? t("collectionState.loadMoreFailed")}
          </Text>
        </>
      </If>
    </View>
  );
}
