import { expect, test } from "nsh/test";
import { lumiNode } from "./localSettings";

test("a typed Lumi address gets Lumi's port unless it has one", () => {
  expect(lumiNode(" 192.168.1.20 ")).toBe("192.168.1.20:50051");
  expect(lumiNode("jetson.local:50052")).toBe("jetson.local:50052");
  expect(lumiNode("jetson.local:80")).toBe("jetson.local:80");
  expect(lumiNode("[fd00::1]")).toBe("[fd00::1]:50051");
});

test("what is no Lumi address is refused", () => {
  for (const text of ["", "  ", "http://jetson", "jetson/", "a b", "jetson:port"]) expect(lumiNode(text)).toBe(null);
});
