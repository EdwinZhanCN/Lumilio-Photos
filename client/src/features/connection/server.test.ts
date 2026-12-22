import { expect, test } from "nsh/test";
import { originOf } from "./server";

test("a typed address becomes an origin", () => {
  expect(originOf("192.168.1.10:6680")).toBe("http://192.168.1.10:6680");
  expect(originOf("  nas.local:6680/albums ")).toBe("http://nas.local:6680");
  expect(originOf("https://photos.example.com/")).toBe("https://photos.example.com");
  expect(originOf("localhost")).toBe("http://localhost");
});

test("what is no web address is refused", () => {
  for (const text of ["", "   ", "ftp://nas", "http://", "a b"]) expect(originOf(text)).toBe(null);
});
