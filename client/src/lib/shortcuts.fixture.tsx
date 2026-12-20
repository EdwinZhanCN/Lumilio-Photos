// Test fixture for the shortcut registry.
import { mount, signal, Text, View } from "nsh";
import { registerShortcuts, shortcuts } from "./shortcuts";

function Panel(props: { onRun: () => void }) {
  registerShortcuts([{ id: "panel.run", keys: "mod+k", label: () => "Run", run: props.onRun }]);
  return <Text>Panel</Text>;
}

function App() {
  const runs = signal(0);
  const open = signal(true);
  return (
    <View>
      <Text>{`Runs ${runs()} bound ${
        shortcuts()
          .map((s) => s.id)
          .join(",") || "none"
      }`}</Text>
      {open() ? <Panel onRun={() => runs.set(runs() + 1)} /> : null}
      <View role="button" accessibilityLabel="Close panel" onPress={() => open.set(false)}>
        <Text>Close panel</Text>
      </View>
    </View>
  );
}

mount(() => <App />);
