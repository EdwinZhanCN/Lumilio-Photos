/** Whether the top-bar search is aimed at music: inside `/music` it searches tracks, elsewhere assets. */
export function isMusicPath(pathname: string): boolean {
  return pathname === "/music" || pathname.startsWith("/music/");
}

/**
 * Where submitting the top-bar search goes. Both browsers read the query from
 * the `q` URL parameter. Music keeps its tab (`view`) when the person is
 * already on the Music page; everything else starts a fresh Assets search.
 */
export function searchTarget(pathname: string, currentSearch: string, query: string): string {
  const q = query.trim();
  if (isMusicPath(pathname)) {
    const params = new URLSearchParams(pathname === "/music" ? currentSearch : "");
    params.delete("offset");
    if (q) params.set("q", q);
    else params.delete("q");
    const search = params.toString();
    return search ? `/music?${search}` : "/music";
  }
  return q ? `/?${new URLSearchParams({ q }).toString()}` : "/";
}
