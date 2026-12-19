# Agent harness

What a coding agent (or a new contributor) reads and runs in this repository,
and where each kind of knowledge lives.

## Entry points

- [AGENTS.md](../AGENTS.md) (`CLAUDE.md` links to it): the repository map,
  what to read before a change, the narrowest gate per change, and the rules
  every change follows.
- [CONTRIBUTING.md](../CONTRIBUTING.md): setup, commands, releases,
  generated files and commit conventions, for people.

## Where knowledge lives

| Kind | Place |
| --- | --- |
| System shape and cross-module rules | [architecture.md](architecture.md) |
| One server package | its package comment; [server/README.md](../server/README.md) for the module |
| The client | [client/ARCHITECTURE.md](../client/ARCHITECTURE.md); each feature's `doc.ts` ([feature docs](feature-docs.md)) |
| Product and UI design | [DESIGN.md](DESIGN.md), [core-beliefs.md](core-beliefs.md) |
| Test media, the Lumi pin | [test-assets.md](test-assets.md), [lumen-catalog.md](lumen-catalog.md) |
| Unfinished multi-PR work | [exec-plans/active/](exec-plans/active/README.md) |
| Known debt | [exec-plans/tech-debt-tracker.md](exec-plans/tech-debt-tracker.md) |
| Skills and decision records | `.agents/skills/`, `.agents/decisions/`, added by the owner as needed |

Everything here describes the current state. A document that stops being true
is fixed in the change that made it false; history is in git.

## Gates

The gates are Task targets, the same locally and in CI:

- `task test`: terminology, the tools module, the server, the client.
- `task ci:repository`: terminology, the tools module, Compose, the two
  cross-repository pins.
- `task verify:generated`: every generated file is fresh.
- `task server:test:contract`: the router serves exactly the API contract.
- The pre-commit hook (`task hooks:install`): gofmt on staged Go files and the
  client's source gate.

`.github/workflows/ci.yml` runs them by path as the fast merge gate, whose
`CI required` job aggregates the rest; `e2e.yml` runs the browser suite and
the client's slow layers after a merge, and `release.yml` runs on a tag.
