import { useState } from "react";
import { Link } from "react-router-dom";
import { EyeOff } from "lucide-react";
import { Button, SegmentedControl, Skeleton } from "@lumilio/ui";
import { PageHeader, TablePage } from "@/components/page";
import {
  CollectionState,
  EmptyState,
  LoadMore,
  PersonTile,
  TileGrid,
} from "@/components/collection";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { BrowseScopeSelect, useBrowseScope } from "@/features/repositories";
import { usePeople } from "@/features/people";
import { useCapabilities } from "@/lib/capabilities/useCapabilities";
import { assetUrls } from "@/lib/assets/assetUrls";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";

const PAGE_SIZE = 24;

function PeopleSkeleton() {
  return (
    <TileGrid minTile={120}>
      {Array.from({ length: 12 }, (_, index) => (
        <div key={index} className="flex flex-col items-center gap-2">
          <Skeleton className="aspect-square w-full rounded-full" />
          <Skeleton className="h-4 w-16" />
        </div>
      ))}
    </TileGrid>
  );
}

/**
 * People index: a Table page of circles, name and count below. Without Person
 * Recognition and with nobody recognized yet, the page says so in one sentence
 * and links to Processing; it is not an error.
 */
export default function PeopleFlow() {
  const { t } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const { capabilities } = useCapabilities();
  const [limit, setLimit] = useState(PAGE_SIZE);
  const [includeHidden, setIncludeHidden] = useState(false);
  const query = usePeople({ limit, repositoryId: scopedRepositoryId, includeHidden });
  useBreadcrumbs([{ label: t("collections.sections.people", "People") }]);

  const { people, total } = query;
  const status = query.isPending
    ? "loading"
    : query.isError && people.length === 0
      ? "error"
      : people.length === 0
        ? "empty"
        : "ready";
  const recognitionUnavailable = capabilities?.ml.tasks.faceDetectAndEmbed.available === false;

  return (
    <TablePage
      header={
        <PageHeader
          title={t("collections.sections.people", "People")}
          count={status === "ready" ? total : undefined}
          actions={
            <>
              <BrowseScopeSelect />
              <SegmentedControl
                size="sm"
                aria-label={t("people.hidden.filter", "People shown")}
                value={includeHidden ? "all" : "visible"}
                onValueChange={(next) => {
                  setIncludeHidden(next === "all");
                  setLimit(PAGE_SIZE);
                }}
                options={[
                  { value: "visible", label: t("people.hidden.visibleTab", "Visible") },
                  { value: "all", label: t("people.hidden.allTab", "All") },
                ]}
              />
            </>
          }
        />
      }
    >
      <CollectionState
        status={status}
        loading={<PeopleSkeleton />}
        empty={
          recognitionUnavailable ? (
            <EmptyState
              icon="person"
              title={t("people.unavailable.title", "People are not available")}
              sentence={t(
                "people.unavailable.sentence",
                "Person Recognition is not running, so no one has been recognized yet.",
              )}
              action={
                <Button render={<Link to="/settings/processing" />}>
                  {t("people.unavailable.link", "Open Processing")}
                </Button>
              }
            />
          ) : (
            <EmptyState
              icon="person"
              title={t("people.empty.title", "No people yet")}
              sentence={t(
                "people.empty.sentence",
                "People appear here as Person Recognition finds the same face in your assets.",
              )}
            />
          )
        }
        error={{
          message: localizeProblem(
            query.error,
            t,
            t("people.loadError", "People could not be loaded."),
          ),
          onRetry: () => void query.refetch(),
        }}
      >
        <TileGrid minTile={120} aria-label={t("collections.sections.people", "People")}>
          {people.map((person) => {
            const personId = person.person_id ?? 0;
            const name = person.name || t("people.unnamed", "Unnamed");
            return (
              <PersonTile
                key={personId}
                to={`/people/${personId}`}
                src={
                  person.has_cover
                    ? assetUrls.getPersonCoverUrl(personId, scopedRepositoryId)
                    : null
                }
                name={
                  person.is_hidden ? (
                    <span className="inline-flex max-w-full items-center gap-1">
                      <span className="truncate">{name}</span>
                      <EyeOff
                        className="size-3 shrink-0 text-fg-subtle"
                        aria-label={t("people.hidden.badge", "Hidden")}
                      />
                    </span>
                  ) : (
                    name
                  )
                }
                count={person.asset_count ?? 0}
              />
            );
          })}
        </TileGrid>
        {total > people.length ? (
          <LoadMore
            status={query.isFetching ? "pending" : "idle"}
            onLoadMore={() => setLimit((current) => current + PAGE_SIZE)}
          />
        ) : null}
      </CollectionState>
    </TablePage>
  );
}
