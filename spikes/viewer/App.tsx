import { Image, keymap, List, mount, Scroll, signal, Text, UrlScheme, View, type ListRef } from "nsh";
import { Window } from "nsh/desktop";

// 1280×720 stage; photos are 4000×3000, fitted to 960×720 at zoom 1.
const width = 1280;
const height = 720;
const count = 50;
const photos = Array.from({ length: count }, (_, i) => i);
const src = (i: number) => `/img/${i % 5}.png?i=${i}`;

const origin = new URL(UrlScheme.url() ?? "http://localhost/").origin;
// ?plain=1 drops the zoomable Scroll around each photo (touch paging isolation).
const plain = new URL(UrlScheme.url() ?? "http://localhost/").searchParams.get("plain") === "1";
// Which prefetches settle on this platform: relative or absolute, large or tiny.
const probes = signal<Record<string, string>>({});
for (const [name, url] of [["relBig", "/img/4.png?p=1"], ["absBig", origin + "/img/4.png?p=2"], ["absTiny", origin + "/img/tiny.png"], ["getSize", origin + "/img/4.png?p=3"]]) {
  const started = Date.now();
  const work = name === "getSize" ? Image.getSize(url) : Image.prefetch(url);
  work.then(
    () => probes.set({ ...probes(), [name]: `ok${Date.now() - started}` }),
    (e: { code?: string }) => probes.set({ ...probes(), [name]: `err${e.code ?? ""}` }),
  );
}

// Viewer keys live while the viewer is mounted: a binding made during render
// is removed with its component.
function Keys(props: { bindings: Record<string, () => void> }) {
  keymap.bind(Object.fromEntries(Object.entries(props.bindings).map(([key, run]) => [key, () => run()])));
  return null;
}

function App() {
  const index = signal(0);
  const zoom = signal(1);
  const open = signal(true);
  const prefetched = signal<number[]>([]);
  const failure = signal("");
  let list: ListRef | undefined;

  function prefetch(i: number) {
    for (const n of [i - 1, i + 1]) {
      if (n < 0 || n >= count || prefetched().includes(n)) continue;
      Image.prefetch(src(n)).then(
        () => prefetched.set([...prefetched(), n].sort((a, b) => a - b)),
        (error: { code?: string; message?: string }) => failure.set(`${error.code ?? ""}:${error.message ?? error}`.replaceAll(" ", "_")),
      );
    }
  }
  function go(i: number) {
    const next = Math.max(0, Math.min(count - 1, i));
    list?.scrollToIndex({ index: next, animated: true });
    index.set(next);
    prefetch(next);
  }
  // Started during render, a prefetch never settled (S2); start it after.
  setTimeout(() => prefetch(0), 0);

  return (
    <View style={{ width, height: height + 40, backgroundColor: "#000" }}>
      <Text style={{ color: "#fff", height: 40 }}>
        {`Viewer index=${index()} zoom=${zoom().toFixed(2)} open=${open()} prefetched=${prefetched().join(",")} failure=${failure()} probes=${Object.entries(probes()).map(([k, v]) => k + ":" + v).join(",")}`}
      </Text>
      {open() ? (
        <Keys bindings={{ left: () => go(index() - 1), right: () => go(index() + 1), escape: () => open.set(false) }} />
      ) : null}
      {open() ? (
        <View
          testID="viewer"
          onPanEnd={(e) => {
            if (zoom() > 1.01) return;
            const { x, y } = e.translation;
            if (y > 120 && Math.abs(x) < 80) open.set(false);
            // A zoomable page keeps touch pans from the pager (S2): page here.
            else if (Math.abs(x) > 80 && Math.abs(y) < 60) go(index() + (x < 0 ? 1 : -1));
          }}
          style={{ width, height }}
        >
          <List
            ref={(node) => { list = node; }}
            horizontal
            pagingEnabled
            each={photos}
            estimatedItemSize={width}
            keyExtractor={(i) => String(i)}
            style={{ width, height }}
            onScrollEnd={({ offset }) => {
              // The settled offset names the page; viewability lagged a page in S2.
              const settled = Math.round(offset.x / width);
              if (settled !== index()) {
                index.set(settled);
                prefetch(settled);
              }
            }}
          >
            {(i) => plain ? (
              <View testID={`page-${i()}`} style={{ width, height, alignItems: "center" }}>
                <Image src={src(i())} accessibilityLabel={`Photo ${i()}`} style={{ width: 960, height: 720 }} />
              </View>
            ) : (
              <Scroll
                testID={`page-${i()}`}
                centerContent
                minimumZoomScale={1}
                maximumZoomScale={8}
                onScroll={(e) => { if (i() === index()) zoom.set(e.zoomScale); }}
                style={{ width, height }}
              >
                <Image src={src(i())} accessibilityLabel={`Photo ${i()}`} style={{ width: 960, height: 720 }} />
              </Scroll>
            )}
          </List>
        </View>
      ) : (
        <View role="button" accessibilityLabel="Open" onPress={() => { zoom.set(1); open.set(true); }}>
          <Text style={{ color: "#fff" }}>Open</Text>
        </View>
      )}
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
