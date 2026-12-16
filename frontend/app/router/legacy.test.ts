import { expect, test } from "nsh/test";
import { legacyRedirect } from "./legacy";

test("retired routes land where web/ sends them, keeping the query", () => {
  expect(legacyRedirect("/collections?x=1")).toBe("/collections/albums?x=1");
  expect(legacyRedirect("/lumilio")).toBe("/collections/pinboard");
  expect(legacyRedirect("/server-monitor?tab=ml&q=2")).toBe("/lumen?q=2");
  expect(legacyRedirect("/server-monitor?tab=jobs")).toBe("/settings/processing");
  expect(legacyRedirect("/bootstrap/register")).toBe("/");
  expect(legacyRedirect("/upload")).toBe("/");
  expect(legacyRedirect("/password-change-required")).toBe("/");
  expect(legacyRedirect("/collections/albums")).toBeNull();
  expect(legacyRedirect("/assets")).toBeNull();
});
