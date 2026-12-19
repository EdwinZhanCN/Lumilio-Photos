import { expect, test } from "nsh/test";
import { paths } from "./paths";
import { parse, urlOf } from "./router";

test("every frozen path retains encoded segments, search and hash", () => {
  for (const pattern of paths) {
    const url = pattern.replace(/:[^/]+/g, "%E4%BA%91%2F%3F") + "?q=a+b&q=%23#details";
    const route = parse(url);
    expect(route?.pattern).toBe(pattern);
    if (route) expect(urlOf(route)).toBe(url);
  }
});

test("static paths win over parameterized album and classifier routes", () => {
  expect(parse("/collections/utilities/edited")?.pattern).toBe("/collections/utilities/edited");
  expect(parse("/collections/places/a%2Fb/42")?.params).toEqual({ placeKey: "a/b", assetId: "42" });
  expect(parse("/s/abc/a%252Fb")?.params.assetId).toBe("a%2Fb");
  expect(parse("/assets/42/")?.pattern).toBe("/assets/:assetId");
  expect(parse("/not/a/route")).toBeUndefined();
  expect(parse("/s/%zz")).toBeUndefined();
});
