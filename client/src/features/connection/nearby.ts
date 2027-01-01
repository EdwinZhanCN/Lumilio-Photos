// The Servers in the local network that the app can name: each has answered
// that it is a Lumilio Server. Whether this app can work with one is for the
// choice of it to say.
import { cleanup, signal } from "nsh";
import { watchNearbyServers } from "../../platform/nearby";
import { identify } from "./identity";

export interface Nearby {
  name: string;
  origin: string;
}

/** The Servers found while the component that calls this is on screen, by name. */
export function useNearby(): () => Nearby[] {
  const found = signal<Nearby[]>([]);
  let asked = 0;
  cleanup(
    watchNearbyServers((servers) => {
      const round = ++asked;
      void Promise.all(
        servers.map(async ({ name, address }): Promise<Nearby | null> => {
          const answer = await identify(`http://${address}`);
          if ("kind" in answer && (answer.kind === "unreachable" || answer.kind === "notServer")) return null;
          return { name, origin: answer.origin };
        }),
      ).then((known) => {
        if (round === asked) found.set(known.filter((server) => server !== null));
      });
    }),
  );
  return found;
}
