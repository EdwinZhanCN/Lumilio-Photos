// A stand-in for ext/lumilio-auth in tests of the desktop app: it answers the
// requests under /api/v1/auth/ from the same routes as the network's.
import { CONTRACT_VERSION } from "lumilio-api";
import type { StubRequest, StubResponse } from "nsh/test";

type Route = StubResponse | ((request: StubRequest) => StubResponse | Promise<StubResponse>);
export type Routes = Record<string, Route>;

/** A Server that says it serves `contract_version`, as every one of the desktop app's must. */
export const identity = (origin: string, contract_version: string = CONTRACT_VERSION, oldest_compatible_contract_version = "1.0"): Routes => ({
  [`GET ${origin}/api/server`]: { body: { product: "lumilio-photos", product_version: "test", contract_version, oldest_compatible_contract_version } },
});

/** Splits routes between the network and the crate, whose calls go to `calls`. */
export function nativeAuth(routes: Routes, calls: string[] = []) {
  const ours = (route: string) => route.includes("/api/v1/auth/");
  let server = "";
  return {
    network: Object.fromEntries(Object.entries(routes).filter(([route]) => !ours(route))),
    module: {
      "Auth.open": (origin: string, account: string) => {
        server = origin;
        calls.push(`open ${origin} as ${account}`);
      },
      "Auth.unlock": async (): Promise<string | null> => null,
      "Auth.storing": () => false,
      "Auth.send": async (method: string, path: string, headers: Record<string, string>, body?: string) => {
        calls.push(`${method} ${path}`);
        const route = routes[`${method} ${server}${path}`];
        if (!route) throw new Error(`no route for ${method} ${server}${path}`);
        const answer = typeof route === "function" ? await route({ method, url: server + path, headers, body: body ?? null }) : route;
        const type = { "content-type": "application/json" };
        return { status: answer.status ?? 200, headers: { ...type, ...answer.headers }, body: typeof answer.body === "string" ? answer.body : JSON.stringify(answer.body ?? {}) };
      },
      "Auth.forget": async () => void calls.push("forget"),
    },
  };
}
