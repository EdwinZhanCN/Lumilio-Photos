import { mount, signal, Text, View, WebView } from "nsh";
import { Window } from "nsh/desktop";
import { MAP_HTML } from "./map-html";

function App() {
  const state = signal<Record<string, unknown>>({});
  const opened = signal("none");
  return (
    <View style={{ width: 1280, height: 760 }}>
      <Text>{`Places ${Object.entries(state()).map(([k, v]) => `${k}=${v}`).join(" ")} opened=${opened()}`}</Text>
      <WebView
        testID="map"
        html={MAP_HTML}
        style={{ flex: 1 }}
        onMessage={({ data }) => {
          const message = JSON.parse(data);
          if ("open" in message) opened.set(String(message.open));
          else state.set(message);
        }}
        onError={(e) => opened.set(`error:${e.code ?? e.message}`)}
      />
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
