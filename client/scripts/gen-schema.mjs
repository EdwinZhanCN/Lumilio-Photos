// Generates packages/api/src/schema.d.ts from the Server's API contract,
// server/internal/httpapi/openapi.json, with openapi-typescript.
//
//   node client/scripts/gen-schema.mjs          # write
//   node client/scripts/gen-schema.mjs --check  # fail if out of date
import { readFile, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import openapiTS, { astToString } from "openapi-typescript";

const client = join(dirname(fileURLToPath(import.meta.url)), "..");
const source = join(client, "..", "server", "internal", "httpapi", "openapi.json");
const target = join(client, "packages", "api", "src", "schema.d.ts");
const check = process.argv.includes("--check");

const text = astToString(await openapiTS(JSON.parse(await readFile(source, "utf8"))));

if (check) {
  if ((await readFile(target, "utf8").catch(() => "")) !== text) {
    console.error("client/packages/api/src/schema.d.ts is out of date: run node client/scripts/gen-schema.mjs");
    process.exit(1);
  }
  console.log("schema.d.ts up to date");
} else {
  await writeFile(target, text);
  console.log("wrote packages/api/src/schema.d.ts");
}
