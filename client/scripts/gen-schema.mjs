// Generates packages/api/src/schema.d.ts (with openapi-typescript) and
// contractVersion.ts from the Server's API contract,
// server/internal/httpapi/openapi.json.
//
//   node client/scripts/gen-schema.mjs          # write
//   node client/scripts/gen-schema.mjs --check  # fail if out of date
import { readFile, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import openapiTS, { astToString } from "openapi-typescript";

const client = join(dirname(fileURLToPath(import.meta.url)), "..");
const source = join(client, "..", "server", "internal", "httpapi", "openapi.json");
const out = join(client, "packages", "api", "src");
const check = process.argv.includes("--check");

const contract = JSON.parse(await readFile(source, "utf8"));
const files = {
  "schema.d.ts": astToString(await openapiTS(contract)),
  "contractVersion.ts": `/** The version of the API contract this client is generated from, as major.minor. */
export const CONTRACT_VERSION = ${JSON.stringify(contract.info.version)};
`,
};

for (const [name, text] of Object.entries(files)) {
  const target = join(out, name);
  if (!check) {
    await writeFile(target, text);
    console.log(`wrote packages/api/src/${name}`);
  } else if ((await readFile(target, "utf8").catch(() => "")) === text) {
    console.log(`${name} up to date`);
  } else {
    console.error(`client/packages/api/src/${name} is out of date: run node client/scripts/gen-schema.mjs`);
    process.exitCode = 1;
  }
}
