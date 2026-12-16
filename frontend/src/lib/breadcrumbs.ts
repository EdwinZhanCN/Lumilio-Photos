// web/'s useBreadcrumbs: a page publishes its trail while it is shown, and the
// shell's top bar draws it (a `nav` named Breadcrumb). Without a trail the top
// bar shows the section's name.
import { cleanup, effect, signal } from "nsh";

export type Crumb = { label: string; to?: string };
export const breadcrumbs = signal<Crumb[]>([]);
let owner: object | null = null;

/** Publishes `trail`, following its signals (an album's title), until the calling component goes away. */
export function useBreadcrumbs(trail: () => Crumb[]) {
  const token = {};
  owner = token;
  effect(() => {
    const next = trail();
    if (owner === token) breadcrumbs.set(next);
  });
  cleanup(() => {
    if (owner !== token) return;
    owner = null;
    breadcrumbs.set([]);
  });
}
