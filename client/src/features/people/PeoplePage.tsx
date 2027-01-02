// web/'s People index on the Table grammar: the recognised people as
// PersonTiles in a TileList, each opening its
// page, with Visible / All and the Repository scope, 24 more at a time as the
// end nears, and the total beside the title. With nobody yet and Person Recognition unavailable
// (`/capabilities`' face_recognition task), the page says so and links to
// Processing; it is not an error.
import { effect, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { PageHeader, TablePage } from "../../components/page";
import { CollectionState, EmptyState, PersonTile, TileList } from "../../components/collection";
import { Link } from "lumilio-ui";
import { SegmentedControl, Select } from "lumilio-ui/controls";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { byOffset, createPagedList } from "../../lib/pagedList";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { onLibraryChange } from "../../lib/libraryVersion";
import { browseRepositoryId, setBrowseRepositoryId } from "../../lib/preferences";
import { loadRepositoryOptions, repositoryDisplayName, type RepositoryOption } from "../repositories";
import { listPeoplePage, type Person } from "./api";

const PAGE_SIZE = 24;

export function PeoplePage(props: { navigate: (path: string) => void }) {
  const includeHidden = signal(false);
  const people = createPagedList({
    size: PAGE_SIZE,
    read: byOffset((offset, limit) =>
      listPeoplePage({ includeHidden: includeHidden(), limit, offset, repositoryId: browseRepositoryId() }).then((page) => ({ items: page.people, total: page.total })),
    ),
    key: (person: Person) => person.person_id,
    failed: (error) => localizeAPIProblem(error, t("people.loadError")),
  });
  const repositories = signal<RepositoryOption[]>([]);
  const loadScopes = () =>
    void loadRepositoryOptions().then(
      (options) => repositories.set(options),
      () => null,
    );
  loadScopes();
  effect(() => {
    browseRepositoryId();
    untracked(() => void people.start());
  });
  onLibraryChange(() => {
    loadScopes();
    void people.again();
  });
  // web/'s useCapabilities: only an explicit `available: false` says it is off.
  const recognitionOff = signal(false);
  void api.GET("/api/v1/capabilities" as never, {} as never).then(
    ({ data }: { data?: unknown }) => recognitionOff.set((data as { ml?: { tasks?: { face_recognition?: { available?: boolean } } } } | undefined)?.ml?.tasks?.face_recognition?.available === false),
    () => null,
  );
  return (
    <TablePage
      header={
        <PageHeader
          title={t("collections.sections.people")}
          count={people.status() === "ready" ? people.total() : undefined}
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
                  void people.start();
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
        status={people.status()}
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
        error={{ message: people.failure(), onRetry: () => void people.start() }}
      >
        <TileList
          label={t("collections.sections.people")}
          testID="people-grid"
          minTile={120}
          each={people.items() ?? []}
          keyOf={(person) => String(person.person_id)}
          hasMore={people.hasMore()}
          moreStatus={people.moreStatus()}
          onLoadMore={() => void people.more()}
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
