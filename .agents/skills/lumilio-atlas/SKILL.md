---
name: lumilio-atlas
description: Use when adding or moving a Go package, adding an import that may
  cross an Atlas group, editing code that an Atlas view anchors, writing or
  updating a sequence/data-flow/lifecycle/architecture view, or when
  task atlas:check fails in Lumilio Photos — package doc.go, group rules,
  anchored views, and re-verifying stale views.
---

# Keep The Atlas In Sync

The Atlas is the code map: derived group and package maps, every package's
`doc.go`/`doc.ts`, and anchored views under `docs/atlas/views/`. Contract,
anchor grammar, and view schema: [docs/atlas/README.md](../../../docs/atlas/README.md).

## Before changing code

1. Find the area: `docs/atlas/generated/modules.md` (package → group →
   purpose) and the views that mention it. In the site (`task atlas`) a module
   page lists "Appears in views".
2. Read the owning `doc.go` / `doc.ts`. Its invariants are the contract you
   must keep.
3. If the change will add an import into a group that is not in your group's
   `uses` in `docs/atlas/atlas.yaml`, stop and decide: either the dependency is
   right (it becomes an `atlas.yaml` change the reviewer sees) or the code
   belongs elsewhere. There are no per-package exceptions; the only import
   that may cross undeclared is a leaf a `leaf_imports` rule accepts.

## Adding a Go package

1. Create `doc.go` with the only package comment: what the package owns, its
   invariants, and its entry points as doc links (`[Name]`,
   `[Type.Method]`, `[server/internal/x.Name]`). Do not list importers or
   imports; they are derived.
2. Add the package path to the `match` list of its group in
   `docs/atlas/atlas.yaml` (a group on the same side: server/desktop). A
   moved or deleted package's old path must go too; a path that matches
   nothing fails.
3. `task atlas:check`.

## When a rule reports a finding

`[rule-id] …` means the code broke an architecture rule declared under
`rules:` in `atlas.yaml`. Read the rule's `why`, then fix the code. Never
weaken the rule or add a baseline entry to pass: baselines hold only the
violations that existed when a rule landed (`task atlas:baseline -- <id>`,
owner-approved in the PR) and only shrink. After fixing a baselined
violation, `task atlas:lock` drops its entry. A new rule needs a
`testdata/rules/<id>/violation` fixture (with `want.txt`) and a `pass`
fixture in `server/tools/atlas`; see the Rules section of the Atlas README.

- A `tx-purity` finding names the call chain from the transaction root. Move
  the I/O, hashing, sleep, or COUNT before the transaction opens or after it
  commits; an `allow` entry is only for a pure helper or a COUNT bounded by
  a key, with a comment saying which.
- A `package-size` finding means the package grew past its ceiling, which
  is its size when the rule landed. Generated files are not counted, so a
  new sqlc query never trips it. Move code out or split the package;
  never raise a ceiling.
- A `catalog-sql-sites` finding means a package gained hand-written SQL.
  Write a sqlc query, or keep the dynamic SQL in the package that owns the
  table; never raise a ceiling.
- A `catalog-sql-handles` or `catalog-engine-drivers` finding means code
  above `catalog` reached a `*sql.DB` or an engine driver. Take a
  `catalogtx.Reader` or `catalogtx.Writer` (`Reader.Statements()` for an
  unnamed read), or add the helper to `catalog` (`catalog.IsUniqueViolation`).
- An `invariant "…"` problem means a bullet under "Cross-cutting
  invariants" in `docs/architecture.md` and the `invariants:` registry in
  `atlas.yaml` disagree. Name the rule, test, or Task target that enforces a
  new invariant; if nothing does yet, write the test first.
- A `static-sql` finding means SQL reached an executor as a non-constant.
  Prefer a sqlc query or a constant; if the statement is chosen at run time,
  keep each candidate a constant in the same function so the table rules
  still see it.

## Errors versus notices

- **Errors fail the check**: a broken anchor, a rule finding, stale generated
  files, and an **arrow not in the code** — a sequence message or data-flow
  edge between Go participants whose call is gone.
- **Notices do not**: `notice: N anchor(s) changed since their view was
  verified`. The drawn calls still exist, but the anchored code changed.
  Handle every notice in the same PR anyway; an unread notice is how a view
  rots.

## Editing code that a view anchors

1. For an arrow error, the message names the missing hop and, when there is
   one, the call chain the code has now. Redraw the step from the code: a
   renamed method is a new anchor, a call that now goes through a runtime is
   a `via:` list (each hop is checked), a call that moved behind a goroutine
   or a callback needs a wiring-site anchor. Never add `via:` hops the code
   does not have.
2. For a notice, open each listed view YAML and the code at each listed
   `file:line`. If behaviour changed, fix the view: labels, steps,
   transitions, notes.
3. Only then run `task atlas:lock`. Locking without reading defeats the gate;
   the lock diff is reviewed in the PR as "these views were re-verified".

## Writing or updating a view

1. Pick the kind by the question: *what talks to what over time* → sequence;
   *where data goes and lands* → dataflow; *which states and why it moves* →
   lifecycle (use `enum:` when the states are a typed Go const set or a TS
   string-literal union); *system boundaries* → architecture.
2. Copy the closest existing view. Anchor every node; prefer the narrowest
   anchor (`go:scan.Scanner.RunTurn` over `mod:...`). Use `ext:` only for
   things outside the repository. Every arrow between Go participants must be
   a call the code makes (README "Arrows are checked"): the step `anchor` on
   the callee names the method; a type anchored on neither end is a message
   both ends name; a function there is the wiring site.
3. Keep 6–14 nodes. Put the *why* in `notes`. Link `related` views.
4. `task atlas:generate`, open the view with `task atlas`
   (http://localhost:6690/atlas/; `task atlas:data` refreshes an open page),
   check the drawing — if ELK draws a cyclic state machine badly, try
   `layout: dagre` — then `task atlas:lock`.

## Verification

```sh
task atlas:check
cd server && go test ./tools/atlas/
```

`task atlas:check` must print "all views resolve, every drawn call is in the
code, and generated files are current", with no notice left. Commit
`docs/atlas/**` (views, lock, generated) with the code change.

## Moving code between packages

- Before a split: `task atlas:split-report -- <package dir> --clusters
  <file>` lists the edges, crossing unexported symbols, and cycles of the
  proposed cut. Resolve every cycle in the plan before moving a file.
- Every move PR: `task atlas:movecheck -- --base origin/dev` and paste the
  report into the PR. Each "changed body" line gets a one-line reason; a
  pure move has none.
- A move carries its ceilings. When a package's directory changes, rename its
  key under `ceilings` in `atlas.lock.json`. When code moves between
  packages, edit the lock by hand so the `package-size` lines and
  `catalog-sql-sites` call sites leave the source package and arrive in the
  destination; the total never rises, and movecheck showing pure moves is
  the evidence. `task atlas:lock` never raises a ceiling, and
  `task atlas:baseline` refuses a rule that already has ceilings.

## Known failure modes

- **Bare `vp fmt` or editor reflow of `doc.go`** is fine — `gofmt` keeps the
  directive last. Never put code in `doc.go`.
- **A Go doc comment with prose in brackets** like `[optional]` is read as a
  doc link and fails; rephrase it.
- **Ambiguous names**: `go:dto.X` fails because server and desktop both have a
  `dto` package; use the full import path. Same for `ts:` names exported by
  several modules — scope them as `ts:features/<name>#X`.
- **Stale Web facts**: the Go tool reads `.local/atlas/web-facts.json`; the
  Task targets regenerate it first. Run the Task targets, not the Go command.
- **Doc reference failures** come from handwritten docs (`docs:` in
  `atlas.yaml`) naming a path, symbol, Task target, or route that no longer
  exists. Fix the reference; never add the file to an ignore list. Do not
  write a new `docs/*.md` that describes how a package works — put that in
  its `doc.go` / `doc.ts` or an Atlas view.
- **Explorer UI changes** live in `site/docs/.vitepress/atlas/`; verify with
  `task site:build:atlas` (the public `task site:build` tree-shakes the Atlas
  away and would not catch a broken component).
