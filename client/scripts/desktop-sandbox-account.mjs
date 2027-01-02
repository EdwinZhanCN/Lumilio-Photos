/** The sandbox's administrator: the one of the E2E seed (e2e/support/seed.ts). */
export const account = { username: "e2e-admin", password: "Lumilio-E2E-2026!" };

/** Signs in to the server at `origin` as the sandbox's administrator. */
export async function signIn(origin) {
  let token;
  const request = async (path, init = {}) => {
    const response = await fetch(origin + path, { ...init, headers: { ...init.headers, ...(token && { authorization: `Bearer ${token}` }) } });
    if (!response.ok) throw new Error(`${path}: ${response.status} ${await response.text()}`);
    return response;
  };
  const post = async (path, body) => (await request(path, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();
  ({ token } = await post("/api/v1/auth/login", account));
  return { request, post };
}
