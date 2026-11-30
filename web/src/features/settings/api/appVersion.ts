/**
 * The running build's version, or `null` while the Server does not report one.
 * The web build can be stamped with `VITE_APP_VERSION`; the Server's runtime
 * information does not carry a version yet.
 */
export function getAppVersion(): string | null {
  const stamped = import.meta.env?.VITE_APP_VERSION?.trim();
  return stamped ? stamped : null;
}
