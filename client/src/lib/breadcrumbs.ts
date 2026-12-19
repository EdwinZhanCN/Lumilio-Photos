// web/'s useBreadcrumbs: a page publishes its trail while it is shown, and the
// shell's top bar draws it (a `nav` named Breadcrumb). Without a trail the top
// bar shows the section's name. The Shell keeps recent pages mounted and
// hidden (PageActive): the trail drawn is the newest of a page shown.
import { cleanup, signal, untracked } from "nsh";
import { PageActive } from "./pageActive";

export type Crumb = { label: string; to?: string };
type Publisher = { shown: () => boolean; trail: () => Crumb[] };
const publishers = signal<Publisher[]>([]);

export const breadcrumbs = () => {
  const list = publishers();
  for (let i = list.length - 1; i >= 0; i--) if (list[i].shown()) return list[i].trail();
  return [];
};

/** Publishes `trail`, following its signals (an album's title), until the calling component goes away. */
export function useBreadcrumbs(trail: () => Crumb[]) {
  const publisher: Publisher = { shown: PageActive(), trail };
  // Publish the accessor once. Its consumer follows title and locale changes.
  untracked(() => publishers.set([...publishers(), publisher]));
  cleanup(() => untracked(() => publishers.set(publishers().filter((other) => other !== publisher))));
}
