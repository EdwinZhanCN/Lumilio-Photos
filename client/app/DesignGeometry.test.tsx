// DESIGN.md geometry, held headless (design-parity plan, Guardrails B1/B2):
// the Settings rail and Ledger columns at 1280 px, hairline Groups without
// shadow, nothing wider than a 390 px window, and a settled page doing no work.
// layoutTree, viewStyle and workCounts are headless-only: under --target web
// the tests skip. GroupGeometry.test.tsx holds the Groups' columns.
import { expect, open, test } from "nsh/test";

const base = "*";
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;
type App = Awaited<ReturnType<typeof open>>;

async function openApp(options: Options): Promise<{ app: App; headless: boolean }> {
  try {
    return { app: await open("./App.tsx", { ...options, host: locks }), headless: true };
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return { app: await open("./App.tsx", options), headless: false };
  }
}

const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const network = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
  [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
};

const near = (value: number | undefined, expected: number) => Math.abs((value ?? Number.NaN) - expected) <= 0.5;

type Node = ReturnType<App["layoutTree"]>[number];
/** Every visible view whose right edge passes `width` (a horizontal overflow). */
function overflowing(nodes: Node[], width: number, out: string[] = []): string[] {
  for (const node of nodes) {
    const { x, width: w } = node.frame;
    if (!node.hidden && !node.clipped && w > 0 && x > -1000 && x + w > width + 0.5) out.push(`${node.type}${node.testID ? `#${node.testID}` : ""} ${x}+${w}`);
    overflowing(node.children, width, out);
  }
  return out;
}

test("Settings at 1280 px: a 224 px rail under the top bar, 240 px Section leads, 14 px hairline Groups without shadow", async () => {
  const { app, headless } = await openApp({ platform: "web", width: 1280, height: 900, network });
  if (!headless) return;
  await app.press("label:Settings");
  await app.press("label:Appearance");
  await app.waitFor("id:ledger-group");
  const rail = app.layout("id:area-nav-rail")!;
  expect(near(rail.width, 224)).toBe(true);
  // The rail starts where the 48 px top bar (and its hairline) ends.
  expect(rail.y >= 47 && rail.y <= 50).toBe(true);
  expect(near(app.layout("id:ledger-section-lead")!.width, 240)).toBe(true);
  const group = app.viewStyle("id:ledger-group")!;
  expect(group.cornerRadii).toEqual([14, 14, 14, 14]);
  expect(group.borderWidths).toEqual([1, 1, 1, 1]);
  expect(group.boxShadow ?? null).toBe(null);
  // Light Table's theme takes the place of Lumi's: the corners are its 10 px.
  await app.press("label:Light Table");
  expect(app.viewStyle("id:ledger-group")!.cornerRadii).toEqual([10, 10, 10, 10]);
});

test("at 390 px nothing is wider than the window: Assets, the Settings list, a Settings section", async () => {
  const { app, headless } = await openApp({ platform: "web", width: 390, height: 844, network });
  if (!headless) return;
  await app.waitFor("text:Assets");
  expect(overflowing(app.layoutTree(), 390)).toEqual([]);
  await app.press("label:Open menu");
  await app.press("label:Settings");
  // A phone's Settings root is the list of sections (web/'s drill-down).
  await app.waitFor("label:Appearance");
  expect(overflowing(app.layoutTree(), 390)).toEqual([]);
  await app.press("label:Appearance");
  await app.waitFor("id:ledger-group");
  expect(overflowing(app.layoutTree(), 390)).toEqual([]);
  // The section leads back to the list through the breadcrumb.
  await app.waitFor("role:navigation >> label:Settings");
});

test("a settled Ledger page does no work", async () => {
  const { app, headless } = await openApp({ platform: "web", width: 1280, height: 900, network });
  if (!headless) return;
  await app.press("label:Settings");
  await app.press("label:About");
  await app.waitFor("id:ledger-group");
  await app.wait(1500);
  const before = app.workCounts();
  await app.wait(1000);
  const after = app.workCounts();
  expect(after.commits - before.commits).toBe(0);
  expect(after.layouts - before.layouts).toBe(0);
});
