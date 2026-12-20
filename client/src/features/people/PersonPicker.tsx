// web/'s PersonPicker: the people, searched by name, with one or several
// chosen. Shared by Merge people and Move faces so both read the same.
import { computed, Scroll, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, SearchField, Spinner } from "lumilio-ui";
import { Checkbox, RadioList } from "lumilio-ui/controls";
import { tn } from "../../lib/i18n";
import { listPeople, type Person } from "./api";

export function PersonPicker(props: { excludeId: number; multi: boolean; selected: number[]; onChange: (ids: number[]) => void }) {
  const people = signal<Person[] | null>(null);
  const failed = signal(false);
  const search = signal("");
  void listPeople().then(
    (list) => people.set(list),
    () => failed.set(true),
  );
  const options = computed(() => {
    const needle = search().trim().toLowerCase();
    return (people() ?? []).filter((person) => person.person_id !== props.excludeId && (!needle || (person.name ?? "").toLowerCase().includes(needle)));
  });
  return (
    <View class="gap-3">
      <SearchField label={t("people.picker.searchPlaceholder")} value={search()} onChange={(value) => search.set(value)} onSubmit={() => undefined} />
      {failed() ? (
        <Alert tone="danger">{t("people.loadError")}</Alert>
      ) : people() === null ? (
        <Spinner label={t("common.loading")} />
      ) : options().length === 0 ? (
        <Text class="py-4 text-sm text-fg-muted">{t("people.picker.empty")}</Text>
      ) : props.multi ? (
        <Scroll class="max-h-72">
          <View role="group" accessibilityLabel={t("collections.sections.people")} class="gap-3">
            {options().map((person) => (
              <View class="gap-0.5">
                <Checkbox
                  label={person.name || t("people.unnamed")}
                  checked={props.selected.includes(person.person_id)}
                  onChange={(checked) => props.onChange(checked ? [...props.selected, person.person_id] : props.selected.filter((id) => id !== person.person_id))}
                />
                <Text class="pl-6 text-xs text-fg-muted">{tn("people.photosCount", person.asset_count ?? 0)}</Text>
              </View>
            ))}
          </View>
        </Scroll>
      ) : (
        <RadioList
          label={t("collections.sections.people")}
          value={props.selected[0] ? String(props.selected[0]) : ""}
          onChange={(value) => props.onChange([Number(value)])}
          options={options().map((person) => ({ value: String(person.person_id), title: person.name || t("people.unnamed") }))}
        />
      )}
    </View>
  );
}
