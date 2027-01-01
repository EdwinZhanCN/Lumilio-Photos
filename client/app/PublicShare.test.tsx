// The public share page against stubbed facts: who shared it, the password of a
// locked link, and the words of a link that opens nothing any more.
import { expect, open, test } from "nsh/test";

const shares = "*/api/v1/public/shares";
const facts = { title: "Lake week", owner_name: "Edith", asset_count: 1, allow_download: false, include_originals: false, expires_at: "2099-01-01T00:00:00Z", created_at: "2026-01-01T00:00:00Z" };
const problem = (code: string, status: number) => ({
  status,
  headers: { "content-type": "application/problem+json" },
  body: { type: `https://lumilio.org/problems/share/${code}`, title: code, status, instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef" },
});
const page = { body: { items: [{ asset_id: "a1", type: "PHOTO", width: 3, height: 2 }], total: 1, limit: 60, offset: 0 } };
const picture = { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' };
type Network = NonNullable<Parameters<typeof open>[1]>["network"];
const openShare = (network: Network) => open("./PublicShare.fixture.tsx", { platform: "web", width: 1000, height: 800, network });

test("a locked link asks for its password, then shows what was shared and by whom", async () => {
  const given: string[] = [];
  const app = await openShare({
    [`GET ${shares}/tok`]: problem("password-required", 401),
    [`POST ${shares}/tok/unlock`]: (request: { body?: string | null }) => {
      const { password } = JSON.parse(request.body ?? "{}") as { password: string };
      given.push(password);
      return password === "sesame" ? { body: { token: "tok.1.2", expires_at: "2099-01-01T00:00:00Z" } } : problem("password-incorrect", 401);
    },
    [`GET ${shares}/tok.1.2`]: { body: facts },
    [`POST ${shares}/tok.1.2/assets/list`]: page,
    [`GET ${shares}/tok.1.2/assets/a1/thumbnail*`]: picture,
  });
  await app.waitFor("text:This link asks for a password.");
  expect(app.enabled("label:Open")).toBe(false);
  await app.type("label:Password", "guess");
  await app.press("label:Open");
  await app.waitFor("text:That is not the password.");
  await app.type("label:Password", "sesame");
  await app.press("label:Open");
  await app.waitFor("text:Lake week");
  await app.waitFor("text:Shared by Edith");
  await app.waitFor("label:Open asset 1");
  expect(given).toEqual(["guess", "sesame"]);
});

test("a page whose password has to be given again asks for it, and shows each asset once after", async () => {
  let day = 0;
  let over = false;
  const shared = { ...facts, allow_download: true };
  const network: Network = {
    [`GET ${shares}/tok`]: problem("password-required", 401),
    [`POST ${shares}/tok/unlock`]: () => ({ body: { token: `tok.${++day}.x`, expires_at: "2099-01-01T00:00:00Z" } }),
    [`GET ${shares}/tok.1.x`]: () => (over ? problem("password-required", 401) : { body: shared }),
    [`GET ${shares}/tok.2.x`]: { body: shared },
    [`POST ${shares}/tok.*.x/assets/list`]: page,
    [`GET ${shares}/tok.*.x/assets/a1/thumbnail*`]: picture,
  };
  let app: Awaited<ReturnType<typeof open>>;
  try {
    app = await open("./PublicShare.fixture.tsx", {
      platform: "web",
      width: 1000,
      height: 800,
      network,
      host: {
        handlers: {
          "download.fetch": () => {
            over = true;
            throw new Error("download failed: 401");
          },
        },
      },
    });
  } catch (error) {
    // Where the page's own host runs, no test can fail its download.
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return;
    throw error;
  }
  for (const expected of [1, 2]) {
    await app.waitFor("text:This link asks for a password.");
    await app.type("label:Password", "sesame");
    await app.press("label:Open");
    await app.waitFor("label:Open asset 1");
    expect(day).toBe(expected);
    if (expected === 1) await app.press("label:Download web versions");
  }
  expect(app.count("label:Open asset 2")).toBe(0);
});

test("an expired, a revoked and an unknown link each say what they are", async () => {
  for (const [answer, title, sentence] of [
    [problem("link-expired", 410), "This link has expired.", "Ask whoever shared it to extend it."],
    [problem("link-revoked", 410), "This link was revoked.", "Ask whoever shared it for a new one."],
    [{ status: 404, body: { type: "about:blank" } }, "This link is no longer available.", ""],
  ] as const) {
    const app = await openShare({ [`GET ${shares}/tok`]: answer });
    await app.waitFor(`text:${title}`);
    if (sentence) await app.waitFor(`text:${sentence}`);
    expect(app.count("label:Retry")).toBe(0);
  }
});

test("a share that could not be read offers Retry and does not call the link gone", async () => {
  let down = true;
  const app = await openShare({
    [`GET ${shares}/tok`]: () => (down ? { status: 500, body: {} } : { body: { ...facts, owner_name: undefined } }),
    [`POST ${shares}/tok/assets/list`]: page,
    [`GET ${shares}/tok/assets/a1/thumbnail*`]: picture,
  });
  await app.waitFor("text:The share could not be loaded.");
  down = false;
  await app.press("label:Retry");
  await app.waitFor("text:Lake week");
  expect(app.count("text:Shared by Edith")).toBe(0);
});
