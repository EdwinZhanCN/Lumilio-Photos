import { expect, test } from "nsh/test";
import { passwordProblem, usernameProblem } from "./policy";

// The cases are those of the Server's own policy (server/internal/auth/policy.go).
test("a password the Server takes has no problem, and each thing it lacks is said", () => {
  expect(passwordProblem("Abcdefgh12")).toBe("");
  expect(passwordProblem("Ünïcodé-pass-9")).toBe("");
  expect(passwordProblem("Abcdefgh1")).toBe("Use at least 10 characters.");
  expect(passwordProblem("abcdefghij1")).toBe("Add an uppercase letter.");
  expect(passwordProblem("ABCDEFGHIJ")).toBe("Add a lowercase letter. Add a number.");
  // 72 bytes, not characters: 25 Chinese ones are 75.
  expect(passwordProblem("Aa1" + "a".repeat(69))).toBe("");
  expect(passwordProblem("Aa1" + "a".repeat(70))).toBe("Use a shorter password. Accented letters and Chinese characters count more than once.");
  expect(passwordProblem("Aa1" + "照".repeat(24))).toBe("Use a shorter password. Accented letters and Chinese characters count more than once.");
});

test("a username's form is checked as the Server checks it", () => {
  for (const name of ["ana", "a.b_c-d", "a".repeat(32), "ana2"]) expect(usernameProblem(name)).toBe("");
  for (const name of ["an", "a".repeat(33), "1ana", "ana maria", "aná", "ana.", "a..b", "a._b"]) expect(usernameProblem(name)).not.toBe("");
  expect(usernameProblem("éric")).toContain("Use only lowercase letters");
});
