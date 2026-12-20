// web/'s mention sources: each kind matches by label, typed, capped.
import { expect, test } from "nsh/test";
import { createMentionSources } from "./mentionSources";

const sources = createMentionSources({
  people: [
    { person_id: 1, name: "Ada" },
    { person_id: 2, name: null },
    { person_id: 3, name: "Adam" },
  ],
  albums: [{ album_id: 9, album_name: "Kyoto" }],
  pins: [{ pin_id: "p1", title: null, summary: "filter(x) → 2" }],
  cameras: ["X100V"],
  lenses: ["XF 23mm"],
});
const search = (type: string, query: string, limit?: number) => sources.find((source) => source.type === type)!.search(query, limit);

test("people match by name, skip the unnamed, and cap the list", () => {
  expect(search("person", "ad").map((entity) => entity.label)).toEqual(["Ada", "Adam"]);
  expect(search("person", "", 1)).toEqual([{ id: "1", label: "Ada", type: "person" }]);
});
test("a pin without a title is named by its summary; cameras and lenses are their names", () => {
  expect(search("pin", "filter")).toEqual([{ id: "p1", label: "filter(x) → 2", type: "pin" }]);
  expect(search("camera", "x1")).toEqual([{ id: "X100V", label: "X100V", type: "camera" }]);
  expect(search("lens", "23")).toEqual([{ id: "XF 23mm", label: "XF 23mm", type: "lens" }]);
  expect(search("album", "kyo")).toEqual([{ id: "9", label: "Kyoto", type: "album" }]);
});
