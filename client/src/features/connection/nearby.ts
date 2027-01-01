// The Servers in the local network that the app can name: each has answered
// that it is a Lumilio Server. Whether this app can work with one is for the
// choice of it to say.
import { cleanup, signal } from "nsh";
import { watchNearbyServers, type NearbyServer } from "../../platform/nearby";
import { identify } from "./identity";

export interface Nearby {
  name: string;
  origin: string;
}

/** Before an announced Server that did not answer is asked again: it may still be starting. */
const ASK_AGAIN_MS = 5000;

/** The Servers found while the component that calls this is on screen, by name. */
export function useNearby(): () => Nearby[] {
  const found = signal<Nearby[]>([]);
  let announced: NearbyServer[] = [];
  /** By address; none while it has not answered, or is something else. */
  const asked = new Map<string, { origin: string | null }>();
  // One Server can be announced twice: a while under what it was called before it restarted.
  const show = () => {
    const servers = new Map<string, Nearby>();
    for (const { name, address } of announced) {
      const origin = asked.get(address)?.origin;
      if (origin && !servers.has(origin)) servers.set(origin, { name, origin });
    }
    found.set([...servers.values()]);
  };
  const ask = async (address: string) => {
    const entry: { origin: string | null } = { origin: null };
    asked.set(address, entry);
    while (asked.get(address) === entry) {
      const answer = await identify(`http://${address}`);
      const mismatch = "kind" in answer ? answer.kind : null;
      if (mismatch !== "unreachable") {
        if (mismatch !== "notServer") entry.origin = answer.origin;
        return show();
      }
      await new Promise((resolve) => setTimeout(resolve, ASK_AGAIN_MS));
    }
  };
  const stop = watchNearbyServers((servers) => {
    announced = servers;
    const there = new Set(servers.map((server) => server.address));
    for (const address of asked.keys()) if (!there.has(address)) asked.delete(address);
    for (const address of there) if (!asked.has(address)) void ask(address);
    show();
  });
  cleanup(() => {
    stop();
    asked.clear();
  });
  return found;
}
