// web/'s People index on the Table grammar: the recognised people as
// PersonTiles in a TileList, each opening its
// page, with Visible / All and the Repository scope, 24 more at a time as the
// end nears, and the total beside the title. With nobody yet and Person Recognition unavailable
// (`/capabilities`' face_recognition task), the page says so and links to
// Processing; it is not an error.
import { effect, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { PageHeader, TablePage } from "../../components/page";
import { CollectionState, EmptyState, PersonTile, TileList, type CollectionStatus } from "../../components/collection";
import { Link } from "lumilio-ui";
import { SegmentedControl, Select } from "lumilio-ui/controls";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { onLibraryChange } from "../../lib/libraryVersion";
import { browseRepositoryId, setBrowseRepositoryId } from "../../lib/preferences";
import { loadRepositoryOptions, repositoryDisplayName, type RepositoryOption } from "../repositories";
import { listPeoplePage, type Person } from "./api";

const PAGE_SIZE = 24;

export function PeoplePage(props: { navigate: (path: string) => void }) {
  const people = signal<Person[] | null>(null);
  const failure = signal("");
  const includeHidden = signal(false);
  const total = signal(0);
  const limit = signal(PAGE_SIZE);
  const loadingMore = signal(false);
  const repositories = signal<RepositoryOption[]>([]);
  const loadScopes = () =>
    void loadRepositoryOptions().then(
      (options) => repositories.set(options),
      () => null,
    );
  loadScopes();
  // web/ asks again for the first `limit` (a growing window), so a page
  // added or hidden meanwhile cannot leave a gap.
  let loadSeq = 0;
  const load = () => {
    const seq = ++loadSeq;
    void listPeoplePage({ includeHidden: includeHidden(), limit: limit(), repositoryId: browseRepositoryId() }).then(
      (page) => {
        if (seq !== loadSeq) return;
        people.set(page.people);
        total.set(page.total);
        failure.set("");
        loadingMore.set(false);
      },
      (error) => {
        if (seq !== loadSeq) return;
        failure.set(localizeAPIProblem(error, t("people.loadError")));
        loadingMore.set(false);
      },
    );
  };
  const restart = () => {
    limit.set(PAGE_SIZE);
    load();
  };
  effect(() => {
    browseRepositoryId();
    untracked(restart);
  });
  onLibraryChange(() => {
    loadScopes();
    load();
  });
  // web/'s useCapabilities: only an explicit `available: false` says it is off.
  const recognitionOff = signal(false);
  void api.GET("/api/v1/capabilities" as never, {} as never).then(
    ({ data }: { data?: unknown }) => recognitionOff.set((data as { ml?: { tasks?: { face_recognition?: { available?: boolean } } } } | undefined)?.ml?.tasks?.face_recognition?.available === false),
    () => null,
  );
  const status = (): CollectionStatus => (failure() && !people()?.length ? "error" : people() === null ? "loading" : people()!.length === 0 ? "empty" : "ready");
  return (
    <TablePage
      header={
        <PageHeader
          title={t("collections.sections.people")}
          count={people()?.length ? total() : undefined}
          actions={
            <>
              <If when={repositories().length > 1}>
                <View class="w-48">
                  <Select
                    size="sm"
                    label={t("collections.scope.label")}
                    value={browseRepositoryId() ?? "all"}
                    options={[{ value: "all", title: t("navbar.repository.all") }, ...repositories().map((r) => ({ value: r.id, title: repositoryDisplayName(r) }))]}
                    onChange={(value) => void setBrowseRepositoryId(value === "all" ? null : value)}
                  />
                </View>
              </If>
              <SegmentedControl
                size="sm"
                label={t("people.hidden.filter")}
                value={includeHidden() ? "all" : "visible"}
                onChange={(value) => {
                  includeHidden.set(value === "all");
                  restart();
                }}
                options={[
                  { value: "visible", title: t("people.hidden.visibleTab") },
                  { value: "all", title: t("people.hidden.allTab") },
                ]}
              />
            </>
          }
        />
      }
    >
      <CollectionState
        status={status()}
        empty={
          <If when={recognitionOff()} else={<EmptyState icon="people" part="explore" title={t("people.empty.title")} sentence={t("people.empty.sentence")} />}>
            <EmptyState
              icon="people"
              title={t("people.unavailable.title")}
              sentence={t("people.unavailable.sentence")}
              action={
                // A link, as web/'s (Button rendering a Link).
                <Link label={t("people.unavailable.link")} onPress={() => props.navigate("/settings/processing")} class="self-start rounded-md border border-border-strong px-3 py-1.5">
                  <Text class="text-sm font-medium text-fg">{t("people.unavailable.link")}</Text>
                </Link>
              }
            />
          </If>
        }
        error={{ message: failure(), onRetry: load }}
      >
        <TileList
          label={t("collections.sections.people")}
          testID="people-grid"
          minTile={120}
          each={people() ?? []}
          keyOf={(person) => String(person.person_id)}
          hasMore={(people()?.length ?? 0) < total()}
          moreStatus={loadingMore() ? "pending" : "idle"}
          onLoadMore={() => {
            loadingMore.set(true);
            limit.set(limit() + PAGE_SIZE);
            load();
          }}
        >
          {(person) => (
            <PersonTile
              onPress={() => props.navigate(`/people/${person().person_id}`)}
              src={person().has_cover ? assetUrls.personCover(person().person_id) : null}
              name={person().name || t("people.unnamed")}
              countLabel={tn("people.photosCount", person().asset_count ?? 0)}
              state={person().is_hidden ? t("people.hidden.badge") : undefined}
            />
          )}
        </TileList>
      </CollectionState>
    </TablePage>
  );
}
