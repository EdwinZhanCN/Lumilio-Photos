// web/'s repositorySetup.test.ts on nsh/test (no it.each: loops).
import { expect, test } from "nsh/test";
import { validateRepositoryDirectoryName, validateRepositoryName } from "./model";

for (const value of ["家庭媒体", "Family Media 2026", "Family.Media (2026)!"]) {
  test(`accepts display name ${value}`, () => expect(validateRepositoryName(value)).toBe(null));
}
for (const [value, error] of [
  ["", "required"],
  [" Family", "leadingOrTrailingSpace"],
  ["Family ", "leadingOrTrailingSpace"],
  ["Family\nMedia", "controlCharacter"],
  ["a".repeat(81), "tooManyCharacters"],
  ["𐐀".repeat(61), "tooManyBytes"],
] as const) {
  test(`rejects ${JSON.stringify(value)} as ${error}`, () => expect(validateRepositoryName(value)).toBe(error));
}
for (const value of ["家庭媒体", "Family Media 2026", "Media_2026-Archive"]) {
  test(`accepts portable storage folder ${value}`, () => expect(validateRepositoryDirectoryName(value)).toBe(null));
}
for (const [value, error] of [
  ["", "required"],
  [" Family", "leadingOrTrailingSpace"],
  ["Family/Media", "unsupportedCharacter"],
  [String.raw`Family\Media`, "unsupportedCharacter"],
  ["Family.Media", "unsupportedCharacter"],
  ["Family (Media)", "unsupportedCharacter"],
] as const) {
  test(`rejects folder ${JSON.stringify(value)} as ${error}`, () => expect(validateRepositoryDirectoryName(value)).toBe(error));
}
