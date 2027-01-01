import { host, platform } from "nsh";

type Availability = "available" | "insecure" | "unsupported";

/** Whether the app offers the current location at all: a desktop app does not. */
export const offersLocation = platform.os === "web";

export async function locationAvailability(): Promise<Availability> {
  if (!host.available()) return "unsupported";
  return host.call<Availability>("location.availability").catch(() => "unsupported" as const);
}

// Only invoked by an explicit press, never on opening the filter.
export function currentPosition() {
  return host.call<{ lat: number; lon: number }>("location.current", null, { timeout: 15000 });
}
