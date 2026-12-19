import { expect, test } from "nsh/test";
import { localizeAPIProblem, localizeProblemType } from "./problem";

const instance = "urn:lumilio:problem:" + "a".repeat(32);

test("known Problems localize from the converted locales", () => {
  expect(localizeAPIProblem({ type: "https://lumilio.org/problems/auth/invalid-credentials", status: 401, instance }, "fallback"))
    .toBe("The username or password is incorrect.");
  expect(localizeProblemType("https://lumilio.org/problems/auth/session-expired", "fallback")).not.toBe("fallback");
});

test("rate limits pluralize the delay with tn()", () => {
  const problem = { type: "https://lumilio.org/problems/auth/rate-limited", status: 429, instance };
  expect(localizeAPIProblem({ ...problem, retry_after_seconds: 1 }, "fallback")).not.toContain("%{");
  expect(localizeAPIProblem({ ...problem, retry_after_seconds: 30 }, "fallback")).toContain("30");
});

test("unknown, malformed and network failures use the fallback", () => {
  expect(localizeAPIProblem({ type: "https://example.com/other", status: 400, instance }, "fallback")).toBe("fallback");
  expect(localizeAPIProblem({ type: "about:blank" }, "fallback")).toBe("fallback");
  expect(localizeAPIProblem(new TypeError("offline"), "fallback")).toBe("fallback");
});
