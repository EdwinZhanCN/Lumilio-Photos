// web/'s TagPickerMenu: a query, the tags chosen (checked, first), then the
// Server's matches for the query (`/api/v1/assets/tags?q=`, 20), and with
// `createLabel` a row that adds the query itself as a new tag. Not nsh/base's
// Combobox: imported into the lazily loaded shell chunk, its part trapped
// the split web runtime ("null function", plan Phase 3).
import { Scroll, signal, Text, View } from "nsh";
import { Button, Field } from "lumilio-ui";
import { Checkbox } from "lumilio-ui/controls";
import { api } from "../../../lib/session";

export function TagPicker(props: {
  label: string;
  noResults: string;
  selected: string[];
  onChange: (value: string[]) => void;
  locked?: boolean;
  /** "Create "x"" for the query; without it only existing tags are offered. */
  createLabel?: (name: string) => string;
}) {
  const query = signal("");
  const matches = signal<string[]>([]);
  let asked = 0;
  async function search(value: string) {
    query.set(value);
    const mine = ++asked;
    const { data } = await api.GET("/api/v1/assets/tags", { params: { query: { q: value, limit: 20 } } } as never);
    if (mine === asked) matches.set(((data as { tags?: { tag_name?: string }[] } | undefined)?.tags ?? []).map((tag) => tag.tag_name ?? "").filter(Boolean));
  }
  void search("");
  const suggestions = () => matches().filter((name) => !props.selected.includes(name));
  const trimmed = () => query().trim();
  const canCreate = () => Boolean(props.createLabel && trimmed() && !props.selected.includes(trimmed()) && !matches().includes(trimmed()));
  const add = (name: string) => {
    props.onChange([...props.selected, name]);
    void search("");
  };
  return (
    <View class="gap-1.5">
      <Field
        label={props.label}
        placeholder={props.label}
        disabled={props.locked}
        value={query()}
        onChange={(value) => void search(value)}
        onSubmit={() => {
          if (canCreate()) add(trimmed());
          else if (suggestions()[0]) add(suggestions()[0]);
        }}
      />
      <Scroll class="max-h-40">
        <View class="gap-1">
          {props.selected.map((name) => (
            <Checkbox label={name} checked disabled={props.locked} onChange={() => props.onChange(props.selected.filter((tag) => tag !== name))} />
          ))}
          {props.locked ? null : suggestions().map((name) => <Checkbox label={name} checked={false} onChange={() => add(name)} />)}
          {canCreate() ? <Button variant="ghost" size="sm" leadingIcon="lucide/plus" label={props.createLabel!(trimmed())} onPress={() => add(trimmed())} /> : null}
          {!props.locked && props.selected.length === 0 && suggestions().length === 0 && !canCreate() ? (
            <Text class="text-xs text-fg-muted">{props.noResults}</Text>
          ) : null}
        </View>
      </Scroll>
    </View>
  );
}
