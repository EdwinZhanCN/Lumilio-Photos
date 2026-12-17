import { signal, Text, View } from "nsh";
import { Combobox } from "lumilio-ui/controls";

export function Picker() {
  const selection = signal<string[]>([]);
  return (
    <View class="gap-2">
      <Combobox
        label="Tags"
        options={[{ value: "kyoto", title: "Kyoto" }, { value: "osaka", title: "Osaka" }]}
        value={selection()}
        onChange={(values) => selection.set(values)}
      />
      <Text class="text-fg">{`Selected ${selection().join(", ")}`}</Text>
    </View>
  );
}
