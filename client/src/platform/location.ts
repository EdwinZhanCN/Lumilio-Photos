import { host, platform } from "nsh";

/** "none": a desktop app, which asks for no location. */
type Availability = "available" | "insecure" | "unsupported" | "none";

export async function locationAvailability(): Promise<Availability> {
  if (platform.os !== "web") return "none";
  if (!host.available()) return "unsupported";
  return host.call<Availability>("location.availability").catch(() => "unsupported" as const);
}

// Only invoked by an explicit press, never on opening the filter.
export function currentPosition() {
  return host.call<{ lat: number; lon: number }>("location.current", null, { timeout: 15000 });
}
