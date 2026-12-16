// web/'s People index: the recognised people as avatar tiles, each opening its
// page, with Visible / All and the Repository scope, 24 at a time with Load
// more, and the total beside the title. With nobody yet and Person Recognition unavailable
// (`/capabilities`' face_recognition task), the page says so and links to
// Processing; it is not an error.
import { effect, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Empty, Heading, Spinner } from "lumilio-ui";
import { Avatar, SegmentedControl, Select } from "lumilio-ui/controls";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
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
  void loadRepositoryOptions().then((options) => repositories.set(options), () => null);
  // web/ asks again for the first `limit` (a growing window), so a page
  // added or hidden meanwhile cannot leave a gap.
  const load = () =>
    void listPeoplePage({ includeHidden: includeHidden(), limit: limit(), repositoryId: browseRepositoryId() }).then(
      (page) => {
        people.set(page.people);
        total.set(page.total);
        failure.set("");
        loadingMore.set(false);
      },
      (error) => {
        failure.set(localizeAPIProblem(error, t("people.loadError")));
        loadingMore.set(false);
      },
    );
  const restart = () => {
    limit.set(PAGE_SIZE);
    load();
  };
  effect(() => {
    browseRepositoryId();
    untracked(restart);
  });
  // web/'s useCapabilities: only an explicit `available: false` says it is off.
  const recognitionOff = signal(false);
  void api.GET("/api/v1/capabilities" as never, {} as never).then(
    ({ data }: { data?: unknown }) => recognitionOff.set((data as { ml?: { tasks?: { face_recognition?: { available?: boolean } } } } | undefined)?.ml?.tasks?.face_recognition?.available === false),
    () => null,
  );
  return (
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-2">
        <View class="flex-1 flex-row items-baseline gap-2">
          <Heading level={1}>{t("collections.sections.people")}</Heading>
          {people()?.length ? <Text class="text-sm text-fg-muted">{String(total())}</Text> : null}
        </View>
        {repositories().length > 1 ? (
          <Select
            label={t("collections.scope.label")}
            value={browseRepositoryId() ?? "all"}
            options={[{ value: "all", title: t("navbar.repository.all") }, ...repositories().map((r) => ({ value: r.id, title: repositoryDisplayName(r) }))]}
            onChange={(value) => void setBrowseRepositoryId(value === "all" ? null : value)}
          />
        ) : null}
        <SegmentedControl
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
      </View>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{failure()}</Alert>
      ) : people() === null ? (
        <Spinner label={t("common.loading")} />
      ) : people()!.length === 0 ? (
        recognitionOff() ? (
          <Empty
            icon="people"
            title={t("people.unavailable.title")}
            description={t("people.unavailable.sentence")}
            action={
              // A link, as web/'s (Button rendering a Link).
              <View role="link" accessibilityLabel={t("people.unavailable.link")} onPress={() => props.navigate("/settings/processing")} class="rounded-md border border-border px-3 py-1.5">
                <Text class="text-sm font-medium text-fg">{t("people.unavailable.link")}</Text>
              </View>
            }
          />
        ) : (
          <Empty icon="people" title={t("people.empty.title")} description={t("people.empty.sentence")} />
        )
      ) : (
        <View accessibilityLabel={t("collections.sections.people")} class="flex-row flex-wrap gap-4">
          {people()!.map((person) => {
            const name = person.name || t("people.unnamed");
            return (
              <View role="link" accessibilityLabel={name} onPress={() => props.navigate(`/people/${person.person_id}`)} class="w-28 items-center gap-1.5">
                <Avatar name={person.name ?? ""} src={person.has_cover ? assetUrls.personCover(person.person_id) : undefined} size={96} />
                <View class="flex-row items-center gap-1">
                  <Text class="text-sm font-medium text-fg">{name}</Text>
                  {person.is_hidden ? <Badge>{t("people.hidden.badge")}</Badge> : null}
                </View>
                <Text class="text-xs text-fg-muted">{tn("people.photosCount", person.asset_count ?? 0)}</Text>
              </View>
            );
          })}
        </View>
      )}
      {people() && people()!.length < total() ? (
        <Button
          variant="ghost"
          size="sm"
          label={t("collectionState.loadMore")}
          disabled={loadingMore()}
          onPress={() => {
            loadingMore.set(true);
            limit.set(limit() + PAGE_SIZE);
            load();
          }}
        />
      ) : null}
    </View>
  );
}
