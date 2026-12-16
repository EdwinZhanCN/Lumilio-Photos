import { describe, expect, test as it } from "nsh/test";
import { isMusicPath, searchTarget } from "./searchTarget";

describe("searchTarget", () => {
  it("opens Assets with the query in q", () => {
    expect(searchTarget("/collections/albums", "", " red door ")).toBe("/?q=red+door");
  });

  it("returns to plain Assets for an empty query", () => {
    expect(searchTarget("/", "?q=old", "  ")).toBe("/");
  });

  it("searches music inside Music and keeps the tab", () => {
    expect(searchTarget("/music", "?view=albums&offset=40", "jazz")).toBe(
      "/music?view=albums&q=jazz",
    );
  });

  it("starts a plain music search from a music detail page", () => {
    expect(searchTarget("/music/albums/3", "?view=albums", "jazz")).toBe("/music?q=jazz");
  });

  it("recognises music paths", () => {
    expect(isMusicPath("/music")).toBe(true);
    expect(isMusicPath("/music/tracks/1")).toBe(true);
    expect(isMusicPath("/musical")).toBe(false);
  });
});
