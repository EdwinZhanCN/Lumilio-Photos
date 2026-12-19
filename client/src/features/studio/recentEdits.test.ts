import { expect, test } from "nsh/test";
import { parseRecentEdits, withRecentEdit } from "./recentEdits";

const edit = (assetId: string, editedAt: string) => ({ assetId, name: `${assetId}.jpg`, width: 3, height: 2, editedAt });

test("the stored list reads newest first, dropping what is not a record", () => {
  const raw = JSON.stringify([edit("a", "2025-01-01T00:00:00Z"), { name: "no id" }, edit("b", "2025-02-01T00:00:00Z"), 7]);
  expect(parseRecentEdits(raw).map((item) => item.assetId)).toEqual(["b", "a"]);
  expect(parseRecentEdits("not json")).toEqual([]);
  expect(parseRecentEdits(null)).toEqual([]);
});

test("an edit moves its asset to the front, once, and the list keeps twelve", () => {
  const existing = Array.from({ length: 12 }, (_, i) => edit(`a${i}`, `2025-01-${String(20 - i).padStart(2, "0")}T00:00:00Z`));
  const next = withRecentEdit(existing, { assetId: "a5", name: "a5.jpg", width: 3, height: 2 }, new Date("2025-03-01T00:00:00Z"));
  expect(next.length).toBe(12);
  expect(next[0]).toEqual(edit("a5", "2025-03-01T00:00:00.000Z"));
  expect(next.filter((item) => item.assetId === "a5").length).toBe(1);
  const added = withRecentEdit(existing, { assetId: "new", name: "new.jpg", width: null, height: null });
  expect(added.length).toBe(12);
  expect(added.map((item) => item.assetId)).not.toContain("a11");
});
