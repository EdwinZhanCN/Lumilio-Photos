// Ledger Groups keep their columns aligned and their names readable, whatever
// draws them: headless, in a browser and in a desktop window.
import { expect, open, test } from "nsh/test";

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
