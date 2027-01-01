// The Lumilio Servers in the local network, which ext/lumilio-mdns finds with
// the system's own mDNS. That crate is linked on the desktops only.
import type { NearbyServer } from "lumilio-mdns";
import { desktop } from "./desktop";

export type { NearbyServer };

/** Between two looks that found nothing new. The search holds such an answer for much longer itself. */
const LOOK_AGAIN_MS = 250;

/** Tells `heard` the Servers that announce themselves, now and whenever they change, until the returned function is called. */
export function watchNearbyServers(heard: (servers: NearbyServer[]) => void): () => void {
  let ended = false;
  let stop = async () => {};
  const watch = async () => {
    const { Nearby } = await import("lumilio-mdns");
    if (ended) return;
    const search = (await Nearby.start()) ?? null;
    if (search === null) return;
    stop = () => Nearby.stop(search);
    if (ended) return stop();
    let seen: number | undefined;
    for (;;) {
      const found = await Nearby.servers(search, seen);
      if (!found || ended) return;
      if (found.version !== seen) heard(found.servers);
      else await new Promise((resolve) => setTimeout(resolve, LOOK_AGAIN_MS));
      seen = found.version;
    }
  };
  // Without it the address can still be typed.
  if (desktop) void watch().catch((error: unknown) => console.info(String(error)));
  return () => {
    ended = true;
    void stop().catch(() => {});
  };
}
