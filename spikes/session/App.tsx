import { Image, mount, signal, Text, UrlScheme, View } from "nsh";
import { Window } from "nsh/desktop";
import { createSession } from "./session";

const url = new URL(UrlScheme.url() ?? "http://localhost/");
const query = url.searchParams;
const session = createSession({
  origin: query.get("server") ?? url.origin,
  lock: query.get("lock") !== "0",
  mediaBufferMs: Number(query.get("buffer") ?? 60000),
});

function App() {
  const state = signal("");
  const burst = signal("Burst idle");
  const latest = signal("No events");
  const src = signal<string | undefined>(undefined);
  const images = { urls: new Set<string>(), loads: 0, errors: 0 };
  let stop: AbortController | undefined;

  setInterval(() => {
    const c = session.counters;
    state.set(
      `State signedIn=${session.signedIn()} requests=${c.requests} unauthorized=${c.unauthorized} ` +
        `refreshes=${c.refreshes} failedRefreshes=${c.failedRefreshes} expired=${c.expired} ` +
        `events=${c.events} reconnects=${c.reconnects} mediaTokens=${c.mediaTokens} ` +
        `urls=${images.urls.size} loads=${images.loads} errors=${images.errors}`,
    );
  }, 100);

  const asset = query.get("asset");
  async function showMedia() {
    if (!asset || !session.signedIn()) return;
    const token = await session.mediaToken();
    if (!token) return;
    const next = `${url.origin}/api/v1/assets/${asset}/thumbnail?size=small&mt=${encodeURIComponent(token)}`;
    if (next !== src()) {
      images.urls.add(next);
      src.set(next);
    }
  }
  setInterval(() => void showMedia(), 500);

  const actions: Record<string, () => Promise<unknown>> = {
    "Sign in": () => session.signIn(query.get("user") ?? "", query.get("pass") ?? ""),
    Restore: () => session.refresh(),
    Burst: async () => {
      burst.set("Burst running");
      const replies = await Promise.all(
        Array.from({ length: 5 }, () => session.request("/api/v1/auth/me").then((r) => r.status)),
      );
      burst.set(`Burst ${replies.join(",")}`);
    },
    Stream: async () => {
      stop?.abort();
      stop = new AbortController();
      const receipt = query.get("receipt") ?? "00000000-0000-4000-8000-000000000000";
      await session.stream(
        `/api/v1/assets/batch/operations/stream?receipt_ids=${receipt}`,
        (event) => latest.set(`Event ${event.event}`),
        stop.signal,
      );
    },
    Stop: async () => stop?.abort(),
  };

  return (
    <View style={{ flex: 1, gap: 8, padding: 16 }}>
      <Text role="header" accessibilityLevel={1}>Session probe</Text>
      <View style={{ flexDirection: "row", gap: 8 }}>
        {Object.entries(actions).map(([name, run]) => (
          <View role="button" accessibilityLabel={name} onPress={() => void run()}>
            <Text>{name}</Text>
          </View>
        ))}
      </View>
      <Text>{state()}</Text>
      <Text>{burst()}</Text>
      <Text>{latest()}</Text>
      {src() ? (
        <Image
          src={src()}
          accessibilityLabel="Thumbnail"
          style={{ width: 64, height: 64 }}
          onLoad={() => images.loads++}
          onError={() => images.errors++}
        />
      ) : null}
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
