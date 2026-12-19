// The keys match web/'s btoa(unescape(encodeURIComponent(json))) base64url
// (values computed with Node's Buffer, which web/'s output equals).
import { expect, test } from "nsh/test";
import { decodeFolderKey, decodeTagKey, encodeFolderKey, encodeTagKey, fromBase64Url, toBase64Url } from "./keys";

test("tag keys are web/'s base64url of the JSON, any script, any length", () => {
  expect(encodeTagKey({ tagName: "beach", source: "user" })).toBe("eyJuIjoiYmVhY2giLCJzIjoidXNlciJ9");
  expect(encodeTagKey({ tagName: "海滩 / 夏", source: "zeroshot" })).toBe("eyJuIjoi5rW35rupIC8g5aSPIiwicyI6Inplcm9zaG90In0");
  expect(decodeTagKey("eyJuIjoi5rW35rupIC8g5aSPIiwicyI6Inplcm9zaG90In0")).toEqual({ tagName: "海滩 / 夏", source: "zeroshot" });
  for (const text of ["", "a", "ab", "abc", "abcd", "😀 emoji", "é"]) expect(fromBase64Url(toBase64Url(text))).toBe(text);
});

test("folder keys round-trip; a broken or empty key is null", () => {
  const key = encodeFolderKey({ repositoryId: "repo-1", folderPath: "2025/Trip ✈" });
  expect(decodeFolderKey(key)).toEqual({ repositoryId: "repo-1", folderPath: "2025/Trip ✈" });
  expect(decodeFolderKey("%%%")).toBe(null);
  expect(decodeTagKey(undefined)).toBe(null);
  expect(decodeTagKey(toBase64Url(JSON.stringify({ s: "user" })))).toBe(null);
});
