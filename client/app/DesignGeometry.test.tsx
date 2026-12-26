// DESIGN.md geometry, held headless (design-parity plan, Guardrails B1/B2):
// the Settings rail and Ledger columns at 1280 px, hairline Groups without
// shadow, nothing wider than a 390 px window, a settled page doing no work, and
// Ledger Groups keeping their columns aligned and their names readable.
// layoutTree, viewStyle and workCounts are headless-only: under --target web
// the tests skip.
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

// web/'s Group lays its rows on one grid (subgrid): a state badge or an action
// in one row must not move that row's cells. nsh has no subgrid, so Group
// keeps the state, action and `auto` column tracks itself (Group.tsx).
test("a Group keeps its columns aligned when one row has a state badge and an action and its siblings do not", async () => {
  const app = await open("./Group.fixture.tsx", { platform: "web", width: 900, height: 400 });
  await app.waitFor("id:row-b >> text:Offline");
  // The tracks are measured after the first layout.
  await app.wait(200);
  const frame = (id: string) => {
    const box = app.layout(`id:${id}`);
    return box ? `${Math.round(box.x)}+${Math.round(box.width)}` : `no ${id}`;
  };
  for (const column of [0, 1, 2]) {
    const head = frame(`ledger-group-head-${column}`);
    for (const row of ["row-a", "row-b", "row-c"]) expect(`${row} ${frame(`${row}-cell-${column}`)}`).toBe(`${row} ${head}`);
  }
  // The auto column fits its widest cell whole (web/'s `auto` track), whatever the font measures.
  const widest = app.layout("id:row-b-cell-1 >> text:Read-only mirror")!;
  expect(widest.width <= app.layout("id:row-b-cell-1")!.width + 0.5).toBe(true);
  expect(widest.clipped).toBe(false);
  // Row B's badge and action sit in tracks every row keeps, so its cells did not move.
  expect(app.layout("id:row-b-state")!.width > 0).toBe(true);
  // The names keep their column: nothing squeezes the first track away.
  expect(app.layout("id:row-a >> text:Family")!.width > 40).toBe(true);
});

// A name column squeezed to a letter or two is no table: a Group with a least
// name width stacks its rows when it cannot give the name that beside its cells.
test("a Group too narrow for its name column's least width stacks its rows, and the name shows whole", async () => {
  const app = await open("./GroupFit.fixture.tsx", { platform: "web", width: 900, height: 600 });
  await app.waitFor("id:narrow-row >> text:Snapshot");
  // The tracks and the group's width are measured after the first layout.
  await app.wait(200);
  // At 720 px the name column has its 160 px: a header row over the cells.
  expect(app.count("id:wide >> id:ledger-group-header")).toBe(1);
  expect(app.layout("id:wide-row >> text:Snapshot")!.width > 40).toBe(true);
  // At 480 px it would not: no header, the cells under the name.
  expect(app.count("id:narrow >> id:ledger-group-header")).toBe(0);
  const name = app.layout("id:narrow-row >> text:20261220T005348.994155Z-library.sqlite3")!;
  expect(name.clipped).toBe(false);
  expect(name.width < app.layout("id:narrow-row")!.width).toBe(true);
});
