// Whether what answers at an address is a Lumilio Server this app can work
// with. The Server says which contracts it serves; the path is the same in
// every one.
import { CONTRACT_VERSION, type components } from "lumilio-api";

const TIMEOUT_MS = 10_000;

/** A Server the app can use, at the origin its address leads to. */
export interface Match {
  origin: string;
  /** Its contract lacks what this app's added since. */
  older: boolean;
}

export interface Mismatch {
  /** No answer; something else answers; the app is too old; the Server is too old. */
  kind: "unreachable" | "notServer" | "updateApp" | "updateServer";
  origin: string;
}

/** Asks what answers at an origin. */
export async function identify(origin: string): Promise<Match | Mismatch> {
  let response: Response;
  try {
    response = await fetch(`${origin}/api/server`, { signal: AbortSignal.timeout(TIMEOUT_MS) });
  } catch {
    return { kind: "unreachable", origin };
  }
  // A proxy in front of a Server that is away.
  if (response.status >= 500) return { kind: "unreachable", origin };
  const identity: unknown = response.ok ? await response.json().catch(() => null) : null;
  const verdict = judge(identity);
  // http:// that leads to https://: requests go where the answer came from.
  return typeof verdict === "string" ? { kind: verdict, origin } : { origin: response.redirected ? new URL(response.url).origin : origin, ...verdict };
}

/** Whether a client of contract `client` can work with the Server that says it is `identity`. */
export function judge(identity: unknown, client = CONTRACT_VERSION): Mismatch["kind"] | { older: boolean } {
  const { product, contract_version, oldest_compatible_contract_version } = (identity ?? {}) as Partial<components["schemas"]["ServerIdentity"]>;
  const mine = version(client)!;
  const current = version(contract_version);
  const oldest = version(oldest_compatible_contract_version);
  if (product !== "lumilio-photos" || !current || !oldest) return "notServer";
  if (compare(mine, oldest) < 0) return "updateApp";
  if (current[0] < mine[0]) return "updateServer";
  return { older: compare(current, mine) < 0 };
}

type Version = [major: number, minor: number];

function version(text: unknown): Version | null {
  const parts = typeof text === "string" ? /^(\d+)\.(\d+)$/.exec(text) : null;
  return parts && [Number(parts[1]), Number(parts[2])];
}

const compare = (a: Version, b: Version) => a[0] - b[0] || a[1] - b[1];
