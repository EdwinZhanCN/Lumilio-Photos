import { Image, List, mount, signal, Text, UrlScheme, View } from "nsh";
import { Window } from "nsh/desktop";

// S3: the viewer overlay mounts in the same commit as its tile drops the key.
// ?mode=bounds uses sharedBounds instead of sharedElement.
const bounds = new URL(UrlScheme.url() ?? "http://localhost/").searchParams.get("mode") === "bounds";
const width = 1280;
const height = 760;
const tile = 200;
const rows = Array.from({ length: 40 }, (_, r) => r);
const src = (i: number) => `/img/${i % 5}.png?i=${i}`;
const key = (i: number) => (bounds ? { sharedBounds: `photo-${i}` } : { sharedElement: `photo-${i}` });

function App() {
  const open = signal<number | null>(null);
  return (
    <View style={{ width, height }}>
      <Text>{`Shared open=${open() ?? "none"} mode=${bounds ? "bounds" : "element"}`}</Text>
      <List each={rows} estimatedItemSize={tile + 8} keyExtractor={(r) => String(r)} testID="grid" style={{ flex: 1 }}>
        {(r) => (
          <View style={{ flexDirection: "row", gap: 8, height: tile + 8 }}>
            {[0, 1, 2, 3, 4].map((c) => {
              const i = r() * 5 + c;
              return (
                <View
                  role="button"
                  accessibilityLabel={`Tile ${i}`}
                  testID={`tile-${i}`}
                  onPress={() => open.set(i)}
                  style={{ width: tile, height: tile, overflow: "hidden", borderRadius: 4 }}
                  {...(open() === i ? {} : key(i))}
                >
                  <Image src={src(i)} style={{ width: tile, height: tile, objectFit: "cover" }} />
                </View>
              );
            })}
          </View>
        )}
      </List>
      {open() !== null ? (
        <View style={{ position: "absolute", left: 0, top: 0, width, height, backgroundColor: "#000" }}>
          <View
            testID="overlay-photo"
            role="button"
            accessibilityLabel="Close"
            onPress={() => open.set(null)}
            style={{ position: "absolute", left: 160, top: 20, width: 960, height: 720 }}
            {...key(open()!)}
          >
            <Image src={src(open()!)} style={{ width: 960, height: 720 }} />
          </View>
        </View>
      ) : null}
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
