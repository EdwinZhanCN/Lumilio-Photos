import { mount, signal, Text, UrlScheme, View } from "nsh";
import { Window } from "nsh/desktop";

// S12 with a split bundle: the first screen names no rich component. The
// transcript and composer (TextView, RichEditor) load with import() on press,
// so their nsh/base parts can go to side modules (nsh PRs #3081, #3122, #3146).
// A type-only reference: it adds nothing to the entry chunk.
type Screen = { C: typeof import("./Transcript").Transcript };

// ?prefetch=1 imports the chunk a second after the first screen and mounts
// its hidden Warm view, so the parts' side modules arrive while the user looks
// at the shell. import() alone fetched only the chunk's JS.
const prefetch = new URL(UrlScheme.url() ?? "http://localhost/").searchParams.get("prefetch") === "1";
const warm = signal<{ C: typeof import("./Transcript").Warm } | null>(null);
if (prefetch) setTimeout(() => void import("./Transcript").then((m) => warm.set({ C: m.Warm })), 1000);

function App() {
  const screen = signal<Screen | null>(null);
  const state = signal("closed");
  function open() {
    const started = Date.now();
    state.set("loading");
    import("./Transcript").then(
      (m) => {
        screen.set({ C: m.Transcript });
        state.set(`open ${Date.now() - started}ms`);
      },
      (e: unknown) => state.set(`error ${String(e)}`),
    );
  }
  return (
    <View style={{ width: 1280, height: 760 }}>
      <Text>{`Shell ${state()}`}</Text>
      {warm() && !screen() ? (() => { const W = warm()!.C; return <W />; })() : null}
      {screen() ? (
        (() => {
          const C = screen()!.C;
          return <C />;
        })()
      ) : (
        <View role="button" accessibilityLabel="Open agent" onPress={open}><Text>Open agent</Text></View>
      )}
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
