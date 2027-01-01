import { expect, test } from "nsh/test";
import { judge } from "./identity";

const server = (contract_version: string, oldest_compatible_contract_version: string) => ({
  product: "lumilio-photos",
  product_version: "26.1.0",
  contract_version,
  oldest_compatible_contract_version,
});

test("contract versions decide whether this app and a Server fit", () => {
  for (const [identity, verdict] of [
    [server("2.3", "2.0"), { older: false }],
    [server("2.10", "2.0"), { older: false }],
    // Newer, and says it still serves this client.
    [server("3.0", "2.1"), { older: false }],
    [server("2.2", "2.0"), { older: true }],
    [server("3.0", "3.0"), "updateApp"],
    [server("2.9", "2.4"), "updateApp"],
    [server("1.9", "1.0"), "updateServer"],
    [{ ...server("2.3", "2.0"), product: "other" }, "notServer"],
    [server("2", "2.0"), "notServer"],
    [{ product: "lumilio-photos" }, "notServer"],
    ["ok", "notServer"],
    [null, "notServer"],
  ] as const)
    expect(judge(identity, "2.3")).toEqual(verdict);
});
