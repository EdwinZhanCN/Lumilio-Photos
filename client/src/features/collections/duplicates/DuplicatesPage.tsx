// web/'s Duplicates review (DuplicatesFlow, DuplicateSet): the Server's
// duplicate sets by status (pending, merged, dismissed) in the browse scope,
// a page at a time. Each set shows its candidates side by side at one height
// with the facts a person compares (a fact that is the same on every
// candidate is quiet). Keep this one moves the others to the Trash of their
// Repository after a confirmation, and can be undone from its message or later
// from the merged sets, as long as the Server can; Dismiss set leaves them all.
// The sentence says only what the API reports.
import { computed, effect, ErrorBoundary, Image, resource, Scroll, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { WorkbenchPage } from "../../../components/page";
import { DefinitionList } from "../../../components/ledger";
import { CollectionState, EmptyState, TileList, type CollectionStatus } from "../../../components/collection";
import { Alert, Badge, Button, Heading, Skeleton } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { assetUrls } from "../../../lib/assets";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { formatBytes } from "../../../lib/format";
import { tn } from "../../../lib/i18n";
import { browseRepositoryId, effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { galleryChanged } from "../../assets/lifecycle";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { loadRepositoryOptions, repositoryDisplayName, ScopeSelect } from "../../repositories";
import { candidateFacts, differingFacts, type CandidateFactKey, type CandidateFacts, type DuplicateMember } from "./candidateFacts";

type Status = "pending" | "merged" | "dismissed";
type Group = {
  group_id: string;
  method: "exact" | "phash" | "mixed";
  assets?: DuplicateMember[];
  asset_count: number;
  recoverable_bytes: number;
  status: Status;
  can_undo?: boolean;
  repository_id?: string;
};
type Summary = { pending_groups?: number; merged_groups?: number; dismissed_groups?: number; recoverable_bytes?: number; last_detected_at?: string | null };

/** web/'s page size for the review: the next is asked for as the end nears. */
const PAGE = 20;
/** Every candidate of a set is drawn at this height. */
const IMAGE_HEIGHT = 200;
/** A set of one row of candidates: its header, the pictures, names, facts and Keep this one (the list's estimate). */
const SET_HEIGHT = 440;

/** One candidate (web/'s Candidate): its picture at the set's height, its name, then its facts and Keep this one. */
function Candidate(props: { member: DuplicateMember; facts: CandidateFacts; differing: Set<CandidateFactKey>; status: Status; disabled: boolean; onKeep: (assetId: string) => void }) {
  const assetId = () => props.member.asset?.asset_id;
  const name = () => props.member.asset?.original_filename ?? assetId() ?? "";
  const aspect = () => {
    const asset = props.member.asset;
    return asset?.width && asset?.height ? asset.width / asset.height : 4 / 3;
  };
  const imageWidth = () => Math.round(IMAGE_HEIGHT * aspect());
  const columnWidth = () => Math.min(Math.max(imageWidth(), 192), 360);
  // Identical facts stay readable but quiet; nothing is highlighted by colour.
  const fact = (key: CandidateFactKey, value: string | null) => (value === null ? null : <Text class={`text-sm ${props.differing.has(key) ? "text-fg" : "text-fg-subtle"}`}>{value}</Text>);
  const date = () => (props.facts.date ? new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium" }).format(props.facts.date) : null);
  return (
    <View testID={`duplicate-candidate-${assetId() ?? ""}`} role="group" accessibilityLabel={name()} class="shrink-0 gap-3" style={{ width: columnWidth() }}>
      <View class="bg-bg-sunken" style={{ width: imageWidth(), height: IMAGE_HEIGHT }}>
        <If when={assetId()}>
          <Image src={assetUrls.thumbnail(assetId()!, "medium")} accessibilityElementsHidden style={{ width: "100%", height: "100%", objectFit: "cover" }} />
        </If>
      </View>
      <View class="min-w-0 gap-1">
        <Text class="truncate text-sm font-medium text-fg">{name()}</Text>
        <If when={props.status === "merged" && props.member.role === "keeper"}>
          <Badge>{t("duplicates.candidate.kept")}</Badge>
        </If>
        <If when={props.status === "merged" && props.member.role === "duplicate"}>
          <Badge>{t("duplicates.candidate.trashed")}</Badge>
        </If>
      </View>
      <DefinitionList
        labelWidth={80}
        items={[
          { label: t("duplicates.fact.resolution"), value: fact("resolution", props.facts.resolution) },
          { label: t("duplicates.fact.size"), value: fact("size", props.facts.size) },
          {
            label: t("duplicates.fact.format"),
            value: props.facts.format ? (
              <View class="flex-row">
                <Badge>{props.facts.format}</Badge>
              </View>
            ) : null,
          },
          { label: t("duplicates.fact.date"), value: fact("date", date()) },
          { label: t("duplicates.fact.repository"), value: fact("repository", props.facts.repository) },
          { label: t("duplicates.fact.path"), value: fact("path", props.facts.path) },
        ]}
      />
      <If when={props.status === "pending"}>
        <Button size="sm" fullWidth label={t("duplicates.keepThis")} disabled={props.disabled || !assetId()} onPress={() => assetId() && props.onKeep(assetId()!)} />
      </If>
    </View>
  );
}

/**
 * Counts the undone merges. The Undo of a merge's message may be pressed when
 * another visit of the page shows, whose lists load again with it.
 */
const undone = signal(0);

/** What a set is doing while the Server works on it. */
type Work = "merge" | "undo" | "dismiss";

/**
 * One set (web/'s DuplicateSet): its method and size, its candidates side by
 * side, then keep one or dismiss the set, or undo its merge. It is a recycled cell of the sets'
 * list, so it keeps no state: what it is doing (`work`) and the confirmation
 * of Keep this one are the page's, keyed by the set's id.
 */
function DuplicateSet(props: {
  group: Group;
  status: Status;
  first: boolean;
  repositoryName: string | null;
  work: Work | undefined;
  onKeep: (assetId: string) => void;
  onUndo: () => void;
  onDismiss: () => void;
}) {
  const busy = () => props.work !== undefined;
  const members = () => props.group.assets ?? [];
  const facts = computed(() => members().map((member) => candidateFacts(member, props.repositoryName)));
  const differing = computed(() => differingFacts(facts()));
  const method = () => (props.group.method === "exact" ? t("duplicates.method.exact") : props.group.method === "mixed" ? t("duplicates.method.mixed") : t("duplicates.method.phash"));
  return (
    <View web={{ element: "article" }} testID={`duplicate-set-${props.group.group_id}`} class={`gap-3 ${props.first ? "" : "border-t border-border pt-5"}`}>
      <View web={{ element: "header" }} class="min-h-7 flex-row items-center gap-3">
        <Badge>{method()}</Badge>
        <Text class="text-xs text-fg-subtle">{tn("duplicates.set.assets", members().length)}</Text>
        <If when={props.status === "pending"}>
          <View class="ml-auto">
            <Button variant="ghost" size="sm" label={t("duplicates.dismiss.action")} pending={props.work === "dismiss"} disabled={busy()} onPress={props.onDismiss} />
          </View>
        </If>
        <If when={props.status === "merged" && props.group.can_undo}>
          <View class="ml-auto">
            <Button variant="ghost" size="sm" label={t("duplicates.undo.action")} pending={props.work === "undo"} disabled={busy()} onPress={props.onUndo} />
          </View>
        </If>
      </View>
      {/* web/ scrolls a wide set sideways; here it wraps, as a sideways Scroll
          has no height of its own to take from its content. */}
      <View class="flex-row flex-wrap gap-4 pb-1">
        <Each of={members()} key={(member) => member.asset?.asset_id ?? ""}>
          {(member, index) => (
            <Candidate
              member={member()}
              facts={facts()[index()] ?? candidateFacts(member(), props.repositoryName)}
              differing={differing()}
              status={props.status}
              disabled={busy()}
              onKeep={props.onKeep}
            />
          )}
        </Each>
      </View>
    </View>
  );
}

function DuplicatesContent() {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: t("duplicates.pageTitle") }]);
  const status = signal<Status>("pending");
  const summary = signal<Summary | null>(null);
  const summaryFailure = signal<unknown>(null);
  const groups = signal<Group[] | null>(null);
  const total = signal<number | null>(null);
  const failure = signal("");
  const moreFailed = signal(false);
  const loadingMore = signal(false);
  const repositories = resource(() => loadRepositoryOptions().catch(() => []));
  const repositoryName = (id?: string) => {
    if (!id) return null;
    const repository = (repositories() ?? []).find((option) => option.id === id);
    return repository ? repositoryDisplayName(repository) : null;
  };
  const unknown = () => t("home.errors.unknown");
  const scope = () => browseRepositoryId() ?? undefined;

  // What each set is doing, by its id: the sets are recycled cells of a List,
  // so no set keeps state of its own.
  const work = signal<ReadonlyMap<string, Work>>(new Map());
  const setWork = (groupId: string, kind: Work | null) => {
    const next = new Map(work());
    if (kind) next.set(groupId, kind);
    else next.delete(groupId);
    work.set(next);
  };
  // The candidate Keep this one chose, and its set: one confirmation for the page.
  const keeping = signal<{ group: Group; assetId: string } | null>(null);
  const mergeFailure = signal("");
  const trashCount = () => Math.max((keeping()?.group.assets?.length ?? 0) - 1, 0);
  const keepName = () => {
    const target = keeping();
    return target?.group.assets?.find((member) => member.asset?.asset_id === target.assetId)?.asset?.original_filename ?? "";
  };

  let summaryGeneration = 0;
  async function loadSummary() {
    const mine = ++summaryGeneration;
    try {
      const { data, error } = await api.GET("/api/v1/duplicates/summary", { params: { query: scope() ? { repository_id: scope() } : {} } } as never);
      if (!data) throw error;
      if (mine !== summaryGeneration) return;
      summary.set(data as Summary);
      summaryFailure.set(null);
    } catch (error) {
      if (mine === summaryGeneration) summaryFailure.set(error ?? new Error("summary failed"));
    }
  }
  // Only the latest list counts: a new status or scope supersedes a page in flight.
  let generation = 0;
  async function loadGroups(offset: number) {
    const mine = offset === 0 ? ++generation : generation;
    if (offset > 0) loadingMore.set(true);
    try {
      const { data, error } = await api.GET("/api/v1/duplicates/groups", { params: { query: { repository_id: scope(), status: status(), limit: PAGE, offset } } } as never);
      if (!data) throw error;
      if (mine !== generation) return;
      const page = data as { groups?: Group[]; total?: number };
      const seen = new Set(offset === 0 ? [] : (groups() ?? []).map((group) => group.group_id));
      const fresh = (page.groups ?? []).filter((group) => group.group_id && !seen.has(group.group_id));
      groups.set(offset === 0 ? fresh : [...(groups() ?? []), ...fresh]);
      total.set(typeof page.total === "number" && (page.groups?.length ?? 0) > 0 ? page.total : null);
      failure.set("");
      moreFailed.set(false);
    } catch (error) {
      if (mine !== generation) return;
      if (offset > 0) moreFailed.set(true);
      else failure.set(localizeAPIProblem(error, unknown()));
    } finally {
      if (mine === generation) loadingMore.set(false);
    }
  }
  const reload = () => {
    void loadSummary();
    void loadGroups(0);
  };
  async function keep() {
    const target = keeping();
    if (!target) return;
    const trashed = trashCount();
    setWork(target.group.group_id, "merge");
    mergeFailure.set("");
    try {
      const { data, error, response } = await api.POST("/api/v1/duplicates/groups/{id}/merge", { params: { path: { id: target.group.group_id } }, body: { keeper_asset_id: target.assetId } as never });
      if (!response.ok) throw error;
      galleryChanged();
      toast(tn("duplicates.keep.done", trashed, { size: formatBytes((data as { recovered_bytes?: number } | undefined)?.recovered_bytes ?? 0, 1) }), {
        tone: "success",
        action: { label: t("common.undo"), onPress: () => void undo(target.group.group_id) },
      });
      reload();
    } catch (problem) {
      // web/: the failure shows inside the dialog, which stays open for a retry.
      mergeFailure.set(t("duplicates.keep.failed", { message: localizeAPIProblem(problem, unknown()) }));
      throw problem;
    } finally {
      setWork(target.group.group_id, null);
    }
  }
  async function undo(groupId: string) {
    let fallback = unknown();
    setWork(groupId, "undo");
    try {
      const { error, response } = await api.POST("/api/v1/duplicates/groups/{id}/undo", { params: { path: { id: groupId } } });
      // The set or its photos changed since the list was read.
      if (response.status === 409) fallback = t("duplicates.undo.changed");
      if (!response.ok) throw error;
      galleryChanged();
      toast(t("duplicates.undo.done"), { tone: "success" });
    } catch (problem) {
      toast(t("duplicates.undo.failed", { message: localizeAPIProblem(problem, fallback) }), { tone: "danger" });
    } finally {
      setWork(groupId, null);
      // Also after a refusal: the set may have changed, and its Undo with it.
      undone.set(undone() + 1);
    }
  }
  async function dismiss(group: Group) {
    setWork(group.group_id, "dismiss");
    try {
      const { error, response } = await api.POST("/api/v1/duplicates/groups/{id}/dismiss", { params: { path: { id: group.group_id } } });
      if (!response.ok) throw error;
      toast(t("duplicates.dismiss.done"), { tone: "success" });
      reload();
    } catch (problem) {
      toast(t("duplicates.dismiss.failed", { message: localizeAPIProblem(problem, unknown()) }), { tone: "danger" });
    } finally {
      setWork(group.group_id, null);
    }
  }
  // web/'s queries key on the browse scope: a new scope loads both again, and so
  // does an undone merge.
  effect(() => {
    browseRepositoryId();
    undone();
    untracked(reload);
  });

  // Only numbers the API provides: what was found, and what it could free only while the Server reports a size.
  const sentence = () => {
    const s = summary();
    if (!s) return "";
    if (status() === "merged") return s.merged_groups ? tn("duplicates.sentence.merged", s.merged_groups) : "";
    if (status() === "dismissed") return s.dismissed_groups ? tn("duplicates.sentence.dismissed", s.dismissed_groups) : "";
    const sets = s.pending_groups ?? 0;
    if (sets === 0) return "";
    return s.recoverable_bytes ? tn("duplicates.sentence.free", sets, { size: formatBytes(s.recoverable_bytes, 1) }) : tn("duplicates.sentence.found", sets);
  };
  const collection = (): CollectionStatus => (failure() ? "error" : groups() === null ? "loading" : groups()!.length === 0 ? "empty" : "ready");
  const hasMore = () => total() !== null && (groups()?.length ?? 0) < total()!;
  return (
    <WorkbenchPage
      surround="page"
      bar={
        <View class="min-h-12 flex-row flex-wrap items-center gap-x-3 gap-y-2 border-b border-border px-4 py-2">
          <View class="shrink-0">
            <Heading level={1}>{t("duplicates.pageTitle")}</Heading>
          </View>
          <View class="ml-auto flex-row items-center gap-1.5">
            <ScopeSelect />
            <SegmentedControl
              size="sm"
              label={t("duplicates.filters.status")}
              value={status()}
              onChange={(value) => {
                status.set(value as Status);
                groups.set(null);
                void loadGroups(0);
              }}
              options={[
                { value: "pending", title: t("duplicates.filters.pending") },
                { value: "merged", title: t("duplicates.filters.merged") },
                { value: "dismissed", title: t("duplicates.filters.dismissed") },
              ]}
            />
          </View>
        </View>
      }
    >
      <>
        <Scroll class="min-h-0 flex-1">
          <View class="gap-6 px-6 py-6">
            <If
              when={summaryFailure()}
              else={
                <If when={summary()} else={<Skeleton width={256} height={20} />}>
                  <If when={sentence()}>
                    <Text role="status" class="text-sm text-fg-muted">
                      {sentence()}
                    </Text>
                  </If>
                </If>
              }
            >
              <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={() => void loadSummary()} />}>
                {t("duplicates.summaryLoadError", { message: localizeAPIProblem(summaryFailure(), unknown()) })}
              </Alert>
            </If>
            <CollectionState
              status={collection()}
              loading={
                <View class="flex-row gap-4">
                  <Skeleton width={256} height={200} />
                  <Skeleton width={256} height={200} />
                  <Skeleton width={256} height={200} />
                </View>
              }
              empty={
                <EmptyState
                  icon="duplicates"
                  title={t("duplicates.emptyTitle")}
                  sentence={status() === "pending" && summary() && summary()!.last_detected_at == null ? t("duplicates.noScanYet") : t("duplicates.emptyDescription")}
                />
              }
              error={{ message: failure(), onRetry: () => void loadGroups(0) }}
            >
              {/* One set to a row, the next page loading as the end nears. */}
              <TileList
                rows
                testID="duplicate-sets"
                itemHeight={() => SET_HEIGHT}
                each={groups() ?? []}
                keyOf={(group) => group.group_id}
                hasMore={hasMore()}
                moreStatus={loadingMore() ? "pending" : moreFailed() ? "error" : "idle"}
                onLoadMore={() => void loadGroups(groups()?.length ?? 0)}
              >
                {(group, index) => (
                  <DuplicateSet
                    group={group()}
                    status={status()}
                    first={index() === 0}
                    repositoryName={repositoryName(group().repository_id)}
                    work={work().get(group().group_id)}
                    onKeep={(assetId) => {
                      mergeFailure.set("");
                      keeping.set({ group: group(), assetId });
                    }}
                    onUndo={() => void undo(group().group_id)}
                    onDismiss={() => void dismiss(group())}
                  />
                )}
              </TileList>
            </CollectionState>
          </View>
        </Scroll>
        <ConfirmDialog
          open={keeping() !== null}
          destructive
          title={tn("duplicates.keep.title", trashCount())}
          description={t("duplicates.keep.description", { name: keepName() })}
          confirmLabel={tn("duplicates.keep.confirm", trashCount())}
          cancelLabel={t("common.cancel")}
          error={mergeFailure() || undefined}
          onConfirm={keep}
          onClose={() => {
            keeping.set(null);
            mergeFailure.set("");
          }}
        />
      </>
    </WorkbenchPage>
  );
}

/** web/'s Duplicates route: the review, or a note when it cannot be shown. */
export function DuplicatesPage() {
  return (
    <ErrorBoundary
      fallback={
        <View class="px-6 py-6">
          <Alert tone="danger" title={t("assets.errorFallback.something_went_wrong")}>
            {t("duplicates.crash")}
          </Alert>
        </View>
      }
    >
      <DuplicatesContent />
    </ErrorBoundary>
  );
}
