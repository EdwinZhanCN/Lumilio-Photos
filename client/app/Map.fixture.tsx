// Test fixture for the native map (NativeMap.test.tsx): MapView as the Map
// page uses it, with what it reports written out.
import { mount, platform, signal, Text, View } from "nsh";
import { Button } from "lumilio-ui";
import { region } from "../src/lib/preferences";
import { MapView, type MapPhoto, type MapRef, type MapSelection, type MapViewport } from "../src/platform/map";

const photo = (id: string, lat: number, lng: number): MapPhoto => ({ id, lat, lng, title: `${id}.jpg`, thumb: "" });
// Two a few metres apart, one across town.
const kyoto = [photo("gate", 35.0116, 135.7681), photo("garden", 35.0117, 135.7682), photo("tower", 34.9876, 135.7593)];

function App() {
  const viewport = signal<MapViewport | null>(null);
  const selection = signal<MapSelection | null>(null);
  const opened = signal("");
  const selectable = signal(true);
  let map: MapRef | null = null;
  return (
    <View class="flex-1 flex-row bg-bg">
      {/* A web test has no host page, and so no map to mount. */}
      <If when={platform.os !== "web"}>
        <MapView
          testID="map"
          class="h-150 w-200"
          ref={(node) => (map = node)}
          photos={kyoto}
          view={{ lat: 35, lng: 135.76, zoom: 12 }}
          selectable={selectable()}
          selection={selection()}
          onViewport={(next) => viewport.set(next)}
          onSelect={(next) => selection.set(next)}
          onOpen={(id) => opened.set(id)}
        />
      </If>
      {/* Beside the map: a window of the desktop is no taller than its screen. */}
      <View class="flex-1">
        <Text class="text-fg">{`os=${JSON.stringify(platform.os)}`}</Text>
        <Text class="text-fg">{`viewport=${JSON.stringify(viewport())}`}</Text>
        <Text class="text-fg">{`selection=${JSON.stringify(selection())}`}</Text>
        <Text class="text-fg">{`opened=${JSON.stringify(opened())}`}</Text>
        <Button label="In" onPress={() => map?.zoomBy(1)} />
        <Button label="Fit" onPress={() => map?.fitBounds({ south: 34.9876, west: 135.7593, north: 35.0117, east: 135.7682 })} />
        <Button label="Fiji" onPress={() => map?.setView(-17, 179.9, 8)} />
        <Button label="Open" onPress={() => selectable.set(false)} />
        <Button label="China" onPress={() => region.set("china")} />
      </View>
    </View>
  );
}

// No <Window>: nsh.json grants none to a desktop app yet.
mount(() => <App />);
