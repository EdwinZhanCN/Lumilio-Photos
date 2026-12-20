// The downloads a public share offers, cell by cell of its two switches.
import { expect, test } from "nsh/test";
import { archiveVersion, shareDownloads } from "./downloads";

for (const [allow, originals, want] of [
  [false, false, "none"],
  [false, true, "none"],
  [true, false, "web"],
  [true, true, "originals"],
] as const) {
  test(`allow_download ${allow}, include_originals ${originals}: ${want}`, () =>
    expect(shareDownloads({ allow_download: allow, include_originals: originals })).toBe(want));
}
test("the archive asks for the version the link offers", () => {
  expect(archiveVersion("web")).toBe("web");
  expect(archiveVersion("originals")).toBe("original");
});
