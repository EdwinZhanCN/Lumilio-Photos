// Keep the controls part out of the entry chunk to exercise nsh#6182.
import { mount, signal, View } from "nsh";
import { Window } from "nsh/desktop";
import { Button } from "lumilio-ui";

function App() {
  const loaded = signal<typeof import("./Picker") | null>(null);
  return (
    <View class="flex-1 gap-4 bg-bg p-6">
      <Button label="Open tags" onPress={async () => { loaded.set(await import("./Picker")); }} />
      <If when={loaded()}>
        {(module) => {
          const Picker = module().Picker;
          return <Picker />;
        }}
      </If>
    </View>
  );
}

mount(() => <Window id="probe">{App}</Window>);
