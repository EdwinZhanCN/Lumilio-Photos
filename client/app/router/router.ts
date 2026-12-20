import { paths } from "./paths";

export type Route = {
  pattern: (typeof paths)[number];
  params: Record<string, string>;
  suffix: string;
};

// At equal depth, prefer the route with more literal segments.
const candidates = paths
  .map((pattern) => {
    const parts = pattern.split("/");
    return { pattern, parts, parameters: parts.filter((p) => p.startsWith(":")).length };
  })
  .sort((a, b) => a.parameters - b.parameters);

export function parse(input: string): Route | undefined {
  if (!input.startsWith("/")) return;
  const split = input.search(/[?#]/);
  const pathname = split < 0 ? input : input.slice(0, split);
  const suffix = split < 0 ? "" : input.slice(split);
  let segments: string[];
  try {
    // Decode after splitting. Folder and place keys can contain slashes.
    segments = (pathname.replace(/\/+$/, "") || "/").split("/").map(decodeURIComponent);
  } catch {
    return;
  }
  for (const { pattern, parts } of candidates) {
    if (parts.length !== segments.length) continue;
    const params: Record<string, string> = {};
    const matches = parts.every((part, i) => {
      if (!part.startsWith(":")) return part === segments[i].toLowerCase();
      if (!segments[i]) return false;
      params[part.slice(1)] = segments[i];
      return true;
    });
    if (matches) return { pattern, params, suffix };
  }
}

export function urlOf(route: Route) {
  return (
    route.pattern.replace(/:([^/]+)/g, (_, key) => {
      const value = route.params[key];
      if (!value) throw new Error("Missing route parameter " + key);
      return encodeURIComponent(value);
    }) + route.suffix
  );
}
