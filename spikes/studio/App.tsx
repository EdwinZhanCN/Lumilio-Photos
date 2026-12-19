import { mount, signal, Text, UrlScheme, View } from "nsh";
import { Window } from "nsh/desktop";

// S9 with a split bundle: the shell names no shader or slider. Develop
// (ShaderEffect, Slider) loads with import(); ?prefetch=1 mounts its hidden
// Warm view a second after the first screen so the parts arrive early.
type Lazy<T> = { C: T } | null;
const query = new URL(UrlScheme.url() ?? "http://localhost/").searchParams;
const warm = signal<Lazy<typeof import("./Develop").Warm>>(null);
if (query.get("prefetch") === "1") setTimeout(() => void import("./Develop").then((m) => warm.set({ C: m.Warm })), 1000);

function App() {
  const screen = signal<Lazy<typeof import("./Develop").Develop>>(null);
  const state = signal("closed");
  function open() {
    const started = Date.now();
    state.set("loading");
    import("./Develop").then(
      (m) => { screen.set({ C: m.Develop }); state.set(`open ${Date.now() - started}ms`); },
      (e: unknown) => state.set(`error ${String(e)}`),
    );
  }
  return (
    <View style={{ width: 1000, height: 640 }}>
      <Text>{`Shell ${state()}`}</Text>
      {warm() && !screen() ? (() => { const W = warm()!.C; return <W />; })() : null}
      {screen() ? (() => { const C = screen()!.C; return <C />; })() : (
        <View role="button" accessibilityLabel="Open studio" onPress={open}><Text>Open studio</Text></View>
      )}
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
