// web/'s legacy redirects (app/router/routes.tsx and legacyRedirects.tsx):
// retired routes that a bookmark may still hold land on today's page, keeping
// their query. `/upload` also opens the upload dialog (web/'s Manage), and
// `/password-change-required` without its sign-in challenge goes home: here
// the change is a step of signing in, so a signed-in visit has nothing to do.
// The Shell asks this only once signed in after setup, so `/bootstrap` (and
// web/'s `/bootstrap/register` alias of it) go home too; before setup App
// shows the bootstrap screen for any `/bootstrap` path.

/** Where a retired route now lives, or null when the path is current. */
export function legacyRedirect(path: string): string | null {
  const [pathname, query = ""] = path.split("#")[0].split("?");
  const params = new URLSearchParams(query);
  const keep = (to: string, drop: string[] = []) => {
    for (const key of drop) params.delete(key);
    const rest = params.toString();
    return `${to}${rest ? `?${rest}` : ""}`;
  };
  switch (pathname.replace(/\/+$/, "") || "/") {
    case "/collections":
      return keep("/collections/albums");
    case "/lumilio":
      return keep("/collections/pinboard");
    case "/server-monitor": {
      const tab = params.get("tab");
      return keep(tab === "ml" || tab === "capabilities" ? "/lumen" : "/settings/processing", ["tab"]);
    }
    case "/bootstrap":
    case "/bootstrap/register":
    // web/'s registration sends a signed-in visitor on.
    case "/register":
    case "/upload":
    case "/password-change-required":
      return "/";
    default:
      return null;
  }
}
