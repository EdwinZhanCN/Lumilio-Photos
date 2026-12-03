import { readFile, writeFile } from "node:fs/promises";
import { resolve } from "node:path";
import openapiTS, { astToString } from "openapi-typescript";
import { parse } from "yaml";

// server/docs/swagger.yaml is the document Huma serves at /api/openapi.json,
// exported by `task server:openapi`; the types are generated from it as is.
const inputPath = resolve(process.cwd(), "../server/docs/swagger.yaml");
const outputPath = resolve(process.cwd(), "src/lib/http-commons/schema.d.ts");
const document = parse(await readFile(inputPath, "utf8"));

const nodes = await openapiTS(document);
await writeFile(outputPath, astToString(nodes));
console.log(`Generated ${outputPath}.`);
