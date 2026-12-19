# Feature docs (`doc.ts`)

Each client feature documents itself in `client/src/features/<name>/doc.ts`,
the TypeScript counterpart of a Go package comment, built so that the prose
cannot name code that no longer exists. `client/scripts/docs.mjs` checks every
`doc.ts` and renders the sibling `doc.md`; `task client:check` runs it with
`--check`, and `task verify:generated` re-renders them.

## The shape

- The whole file is one `/** … @module */` comment, the `import type`s that
  back it, and `export {}`. It exports nothing.
- The comment is plain Markdown in a fixed order: `# Feature`, an unheaded
  ownership paragraph, then exactly `## State`, `## Flows` and `## Data`.
- `## Flows` holds exactly one Mermaid diagram of ownership-level nodes, not a
  component inventory.
- Code is referenced with `{@link Symbol}`.
- `doc.md` is generated: never edit it by hand.

## Why the imports matter

Every `{@link X}`, and every Mermaid label that reads like an identifier
(`useX`, camelCase, PascalCase with an inner capital), needs an `import type`
of `X` in the same file; `docs.mjs` refuses one without it. `nsh check` then
proves each imported symbol exists, so renaming or deleting it fails the type
check. Plain-language labels stay free prose.

In the rendered `doc.md`, each link points at the file the symbol comes from.
