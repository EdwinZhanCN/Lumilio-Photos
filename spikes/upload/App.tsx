import { host, mount, signal, Text, View } from "nsh";
import { Window } from "nsh/desktop";

function App() {
  const status = signal("Ready");
  host.on<string>("upload.status", (message) => status.set(message));
  return (
    <View style={{ flex: 1, gap: 16 }}>
      {["File", "Folder"].map((name) => (
        <View
          role="button"
          accessibilityLabel={name}
          onPress={() => {
            host.call("upload.pick", name).catch((error) => status.set(String(error)));
          }}
        >
          <Text>{name}</Text>
        </View>
      ))}
      <Text>{status()}</Text>
    </View>
  );
}
mount(() => <Window id="main">{App}</Window>);
