# rc.1 sequence: the order of every session before the tag

Status: active, created 2026-10-28. The owner asked for one recorded order
across all open plans after the fix-before-release rule moved the storage
plans and server-structure Phase B in front of rc.1. Q0 done 2026-10-29
(#267). A1 done 2026-11-14 (#270). A2 done 2026-11-14 (#271). A3 done 2026-11-14 (#272). A4 done 2026-11-14 (#273). Section-A full run done 2026-11-14 on the Radxa
(Server gate and Docker E2E slices; the gate fix it needed is #274). B1 done
2026-11-14 (#275). B2 done 2026-11-14 (#276). Section-B2 full run done
2026-11-14 on the Radxa (Server gate and Docker E2E slices); two music
specs were flaky there, and the owner made fixing them row F1 (2026-11-15).
F1 did not reproduce in 23 `music.spec` and 18 `music-agent.spec` runs on
the Radxa (2026-11-16), and the owner set it aside for now; RL0 went ahead
of it. RL0 done 2026-11-16 (#278). RL1 done 2026-11-16 (#279). RL2 done 2026-11-16 (#280). RL3 done 2026-11-16 (#281). RL4 done 2026-11-16 (#282) and completed the
repository layout plan. Section-RL4 full run done 2026-11-16 on the Radxa
(Server gate, Docker E2E slices, and Desktop tests). RA0 done 2026-11-28
(#286). RA1 done 2026-11-28 (#287). RA2 done 2026-11-28 (#288). RA3 done 2026-11-29 (#289). RA4 done 2026-11-29 (#290) and completed the
repository-access plan
([decision record](../../../.agents/decisions/2026-11-29-repository-access-barrier.md)).
Section-RA4 full run done 2026-11-29 on the Radxa at `bcdae5b4` (Server gate,
all 9 Docker E2E slices with no flaky result, and Desktop tests). SC0 done
2026-11-29 (#292). SC1 done 2026-11-29 (#293). SC2 done 2026-11-29 (#294); it changed
the catalog baseline, so the owner rebuilds `.local/dev` before using it.
SC3 done 2026-11-29 (#295); it also fixed OCR index scheduling and changed the
catalog baseline again, so `.local/dev` needs another rebuild.
SC4 done 2026-11-29 (#296) and completed the portable asset sidecars plan
([decision record](../../../.agents/decisions/2026-11-29-portable-asset-sidecars.md));
it changed the catalog baseline again, so `.local/dev` needs another rebuild.
Section-SC4 full run done 2026-11-29 on the Radxa at `e292aec1` (Server gate,
all 9 Docker E2E slices including the extended `storage-recovery` slice with
no flaky result, and Desktop tests). B3 done 2026-11-29 (#298). B3a done
2026-11-30 (#299). B4 done 2026-11-30 (#300). B5 done 2026-11-30
(#301). B6 done 2026-11-30 (#302). B7 done 2026-11-30 (#303). B8 done
2026-11-30 (#305) and deleted `internal/service`. Section-B8 full run done
2026-12-01 at `d4c0a1aa` plus its fixes (#309), **on this Mac through
OrbStack instead of the Radxa**, which was offline (owner instruction
2026-12-01): the Server gate's `ci` and `concurrency` steps, the volume tests
on vfat, exFAT and ext4 (OrbStack's kernel has no ext4 `casefold`, so that
image is left to CI's `server-volumes-linux` job), all 9 Docker E2E slices,
and Desktop tests. Its failures and their origin: `server/config` read a file
B5 (#301) moved; 13 E2E tests and `task atlas:check` were stale against the
light-table rebuild (#304, #307). B9 done 2026-12-01 (#310). B10 done 2026-12-03 (#312). B11a done 2026-12-03 (#314). B11b done 2026-12-03 (#315). B11c done 2026-12-03 (#316). B11d done 2026-12-03 (#318). B11e done 2026-12-03 (#319). B11f done 2026-12-03 (#320). B11g done 2026-12-03 (#322). B11h done 2026-12-03 (#323). B12 done 2026-12-03 (#324). B13a done 2026-12-03 (#325). B13b done 2026-12-03 (#326). B13c done 2026-12-03 (#327). B13d done 2026-12-03 (#328). B13e done 2026-12-03 (#329). B13f done 2026-12-03 (#330). B13g done 2026-12-03 (#332). B13h done 2026-12-03 (#333). B13j done 2026-12-03 (#334). B13i done 2026-12-03 (#335). B13k done 2026-12-03 (#336). B13l done 2026-12-03 (#337). B13m done 2026-12-03 (#338). B14 done 2026-12-03 (#339): server-structure and atlas-rules completed and deleted, their decisions in `.agents/decisions/2026-12-03-*`. Section-B14 full run done 2026-12-03 on OrbStack (Radxa offline): the Server gate's `ci` and `concurrency` steps, the volume tests on vfat, exFAT and ext4 (casefold left to CI's `server-volumes-linux` job), all 9 Docker E2E slices (31 passed, with the unmerged fixes #313, #317, #321 and #331 applied locally), and Desktop tests; no failures. Next step: **S13** (promotion; Edwin merges).
Update the row of each step in the PR that lands it.

Goal: every open plan lands on `dev` in the order below, then the
release-hardening promotion sessions S13–S15 tag rc.1. This plan owns the
order and only the order. Each step's scope, contracts, and evidence stay in
the plan it names.

## Non-goals

- Changing the scope of any plan. A step that finds missing work adds it to
  the plan that owns it, or adds a new row here with the owner's agreement.
- Parallel work. No two steps run at the same time (see Fixed contracts).

## Fixed contracts

- **Strictly serial.** Each step is one session and one PR into `dev`,
  unless its row says otherwise. Each step branches from the latest `dev`
  after the previous step has merged. Phase B moves import paths of the same
  packages the storage plans edit, so any overlap is a conflict.
- **Rules before the code they guard.**
  - The Atlas rule kinds from A2 exist before the storage plans need their
    guardrails. A storage guardrail is never written as a text snippet
    check; it is an Atlas rule or a test.
  - The database boundary from B2 is in force before the storage plans add
    SQL. That covers rule 1 and the rule 4 ceilings.
- **Plans name packages by their paths before B1.** After B1, a session reads
  those names through the B1 move table in
  [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md). For example, `internal/queue`
  becomes `internal/ingest/queue`, `internal/artifact` becomes
  `internal/storage/artifact`, and `internal/db` becomes `internal/catalog`.
- **Status travels with the work.** The PR that lands a step marks its row
  here "Done YYYY-MM-DD (#PR)" and updates the owning plan's `Status:`.
- **Release notes travel with the work.** A step with a user-visible change
  appends its lines to `docs/releases/v26.1.0-rc.1.md` and `.zh-cn.md`, using
  registry terms.
- **Found problems are fixed, not deferred.**
  ([rc-release.md](rc-release.md), owner rule 2026-10-28.) A problem a step
  finds is fixed in that step, or it becomes a new row here with the owner's
  agreement. It is never pushed past the tag.
- **Local evidence per step; PR CI once, at the end** (owner decision
  2026-11-14). PR CI is too slow to gate every step, and so is the full
  suite.
  - *Per step:* the narrowest checks for the diff
    ([lumilio-select-checks](../../../.agents/skills/lumilio-select-checks/SKILL.md))
    and `task atlas:check` on the Mac, plus every test the step adds or
    changes, run on the Linux test host when the Mac cannot run it.
  - *Per section:* the full Server gate (`server/app` and the Linux
    volume-semantics tests included) and the Docker E2E slices on the
    owner's amd64 Linux test host through a Docker context, with images
    built there (section B8 ran on OrbStack on the Mac while that host was
    offline; see Status). Sections end at A4, B2, RL4, RA4, SC4, B8, and B14. A
    failure is bisected over that section's squash commits and fixed on top
    before the next section starts.
  - A red PR check does not block a merge.
  After B14, PR CI runs once on the final head, and S13 fixes everything it
  finds, including what only CI can see (Windows Desktop, the macOS
  volume-semantics job, runner timeouts such as `server/app` on Windows,
  480 s of Go's 600 s default on 2026-11-14). A step whose local gate
  cannot run a package says so in its PR.
- **The order changes only with the owner.** A session that finds a
  dependency this order misses stops and asks.
- **No data migration.** No production install exists. Dev and demo
  environments are rebuilt (`.local/dev`, then `task web:demo:seed`) after
  RL3 and again whenever a later step changes the baseline or the private
  tree.

## Order

| Step | Session | Plan | Waits for | Why here |
| --- | --- | --- | --- | --- |
| Q0 | **Done 2026-10-29 (#267).** Merge #267: lease mitigation, postmortem 0004, the storage and sequence plans, and the owner's server-structure revision | — | — | Every later step reads these plans from `dev` |
| A1 | **Done 2026-11-14 (#270).** Typed facts and path-based groups | [Atlas gate decision](../../../.agents/decisions/2026-12-03-atlas-only-architecture-gate.md) | Q0 | Tools only; starts the rule engine |
| A2 | **Done 2026-11-14 (#271).** Static rules: `calls`, `constructs`, `forbid-types`, `forbid-imports`, `tables`, `tx-purity`, `budgets` | [Atlas gate decision](../../../.agents/decisions/2026-12-03-atlas-only-architecture-gate.md) | A1 | `tx-purity` and `calls`/`constructs` are the guardrails RA and RL need |
| A3 | **Done 2026-11-14 (#272).** Behaviour tests, relocated lints, switch; `architecturecheck` deleted | [Atlas gate decision](../../../.agents/decisions/2026-12-03-atlas-only-architecture-gate.md) | A2 | Leaves one gate before any code moves |
| A4 | **Done 2026-11-14 (#273).** Views that verify arrows; `movecheck` and `split-report` | [Atlas gate decision](../../../.agents/decisions/2026-12-03-atlas-only-architecture-gate.md) | A3 | Every B session's evidence |
| B1 | **Done 2026-11-14 (#275).** Infrastructure moves, `server/platform` gone | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | A4 | Storage code is then written once, at its final path (`catalog`, `storage/artifact`, `ingest`, `work`) |
| B2 | **Done 2026-11-14 (#276).** Typed catalog handles; `catalog` builds the River driver; database boundary rule 1; rule 4 ceilings recorded | [database boundary decision](../../../.agents/decisions/2026-12-03-catalog-database-boundary.md) | B1 | New storage SQL obeys the boundary from its first line |
| F1 | **Set aside by the owner 2026-11-16; open.** No reproduction in 23 `music.spec` and 18 `music-agent.spec` runs on the Radxa: on a fresh stack, under concurrent `@smoke` load, and while the Mac's audio device list changed. Probes ruled out a buffering stall (the whole track was buffered every time) and a slow refine (0.4–0.9 s). Lead: the Playwright browser on the Mac plays through the real audio device, which CI runners do not have. Music E2E flakes from the section-B2 run, both on the first Radxa stack, both passing on retry and clean on a fresh stack: (1) `web/e2e/specs/music.spec.ts:136` (`@smoke`, slice `browser`): after the SPA link back to `/music` the `<audio>` `src` is kept but `currentTime` stays exactly at the pre-navigation position (0.02322 s) for the whole 5 s poll, which is the stalled-playback symptom of [postmortem 0003](../../../.agents/postmortems/0003-web-media-url-switched-representation.md); (2) `web/e2e/specs/music-agent.spec.ts:135` (`@agent-runtime`): after Refine, the second "Music selection" region does not render within 5 s. Find each cause before touching a timeout: a product race is fixed in the product with a failing-first test, and a test that waits on the wrong signal waits on the right one. Evidence: both slices run repeatedly on the Radxa (`--repeat-each`) with no flaky result | — | B2 | A section-end failure is fixed before the next section starts; owner decision 2026-11-15: fixed before rc.1 |
| RL0 | **Done 2026-11-16 (#278).** Layout Phase 0: session-leak test, single-owner rule (Atlas `calls`/`constructs`, report mode), private-path inventory | [decision record](../../../.agents/decisions/2026-10-28-repository-private-layout.md) | F1 | Locks the failures first |
| RL1 | **Done 2026-11-16 (#279).** Layout Phase 1: the `storage/layout` package | [decision record](../../../.agents/decisions/2026-10-28-repository-private-layout.md) | RL0 | |
| RL2 | **Done 2026-11-16 (#280).** Layout Phase 2: every caller moved; single-owner rule fails on violations | [decision record](../../../.agents/decisions/2026-10-28-repository-private-layout.md) | RL1 | |
| RL3 | **Done 2026-11-16 (#281).** Layout Phase 3: catalog stores artifact identities; face crops published as artifacts; rebuild `.local/dev` | [decision record](../../../.agents/decisions/2026-10-28-repository-private-layout.md) | RL2 | RA3 and SC need `cache/artifacts/` and `user/` |
| RL4 | **Done 2026-11-16 (#282).** Layout Phases 4–5: policies (rotation, cleaner, `work/` sweep, validation) and docs | [decision record](../../../.agents/decisions/2026-10-28-repository-private-layout.md) | RL3 | Two small phases, one PR |
| RA0 | **Done 2026-11-28 (#286).** Access Phase 0: a failing test per audited path, plus the stress test | [decision record](../../../.agents/decisions/2026-11-29-repository-access-barrier.md) | RL4 | The mitigation still ships until here |
| RA1 | **Done 2026-11-28 (#287).** Access Phase 1: lock order in `architecture.md`; context-free acquisition removed; Atlas rule against unbounded waits | [decision record](../../../.agents/decisions/2026-11-29-repository-access-barrier.md) | RA0 | |
| RA2 | **Done 2026-11-28 (#288).** Access Phase 2: busy maps to retry; fail-fast handles; maintenance barrier | [decision record](../../../.agents/decisions/2026-11-29-repository-access-barrier.md) | RA1 | SC's drain is written against fail-fast handles |
| RA3 | **Done 2026-11-29 (#289).** Access Phase 3: nothing waits inside the catalog transaction; `tx-purity` clean for face apply | [decision record](../../../.agents/decisions/2026-11-29-repository-access-barrier.md) | RA2, RL3 | Face code is fixed before B6 moves it |
| RA4 | **Done 2026-11-29 (#290).** Access Phases 4–5: short handle lifetimes; startup requeue of orphaned River jobs | [decision record](../../../.agents/decisions/2026-11-29-repository-access-barrier.md) | RA3 | |
| SC0 | **Done 2026-11-29 (#292).** Sidecars Phase 0: fresh-catalog loss test; path-limit rule | [decision](../../../.agents/decisions/2026-11-29-portable-asset-sidecars.md) | RA4 | |
| SC1 | **Done 2026-11-29 (#293).** Sidecars Phase 1: format, writer, reader | [decision](../../../.agents/decisions/2026-11-29-portable-asset-sidecars.md) | SC0 | |
| SC2 | **Done 2026-11-29 (#294).** Sidecars Phase 2: outbox triggers in the baseline, commit-woken drain under `work/` | [decision](../../../.agents/decisions/2026-11-29-portable-asset-sidecars.md) | SC1 | Rebuild `.local/dev` (baseline changed) |
| SC3 | **Done 2026-11-29 (#295).** Sidecars Phase 3: read when an asset is created; the Phase 0 test is inverted. Also fixed OCR index scheduling: later Assets' text was not indexed after the first pass (postmortem 0006) | [decision](../../../.agents/decisions/2026-11-29-portable-asset-sidecars.md) | SC2 | Rebuild `.local/dev` (baseline changed); release note: OCR fix under Fixed |
| SC4 | **Done 2026-11-29 (#296).** Sidecars Phases 4–5: lifecycle integration; copy, docs, and the superseding decision | [decision](../../../.agents/decisions/2026-11-29-portable-asset-sidecars.md) | SC3 | User-visible: release notes and adopt/open disclosures |
| B3 | **Done 2026-11-29 (#298).** `music`, `species` | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | SC4 | Capability moves start once the storage code is settled |
| B3a | **Done 2026-11-30 (#299).** BioCLIP Species Recognition only for photos in a bio album; species predictions cleared when a photo leaves its last bio album | — | B3 | Owner's BioCLIP/bio-album fix, reviewed and landed with the owner's agreement 2026-11-30 |
| B4 | **Done 2026-11-30 (#300).** `auth` | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | B3a | |
| B5 | **Done 2026-11-30 (#301).** `system`, `lumen` | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | B4 | |
| B6 | **Done 2026-11-30 (#302).** `places`, `people` | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | B5 | Moves the face code RA3 fixed |
| B7 | **Done 2026-11-30 (#303).** `search/indexing` | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | B6 | |
| B8 | **Done 2026-11-30 (#305).** `duplicates`, `stacks`, `sharing`; the rest becomes `assets`; `internal/service` deleted | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | B7 | Moves the rating and tag writers after SC2 put triggers on them |
| B9 | **Done 2026-12-01 (#310).** OpenAPI schema names; `tools/openapi` | [HTTP contract decision](../../../.agents/decisions/2026-12-03-http-contract-from-go-types.md) | B8 | The contract settles before rc.1 freezes it |
| B10 | **Done 2026-12-03 (#312).** Huma foundation; pilot of 15 operations (the 11 planned, with the three health probes and Lumen diagnostics counted separately) | [HTTP contract decision](../../../.agents/decisions/2026-12-03-http-contract-from-go-types.md) | B9 | |
| B11a–g | One transport package per capability, one PR each. **B11a done 2026-12-03 (#314)** (`api/auth`, 28 operations); **B11b done 2026-12-03 (#315)** (`api/music`, `api/sharing`, 40 operations); **B11c done 2026-12-03 (#316)** (`api/people`, `api/stacks`, `api/duplicates`, `api/search`, 28 operations); **B11d done 2026-12-03 (#318)** (`api/assets` JSON, 42 operations); **B11e done 2026-12-03 (#319)** (`api/assetbrowse`, `api/assetmedia`, `api/uploads`, 31 operations); **B11f done 2026-12-03 (#320)** (`api/storage`, backup into `api/system`, 38 operations); **B11g done 2026-12-03 (#322)** (`api/cloud`, `api/events`, `api/agent`, queue into `api/system`, 50 operations; `api/handler` and `api/dto` deleted) | [HTTP contract decision](../../../.agents/decisions/2026-12-03-http-contract-from-go-types.md) | B10 | B11e and B11f carry RA2's busy mapping and RA4's upload streaming into Huma |
| B11h | **Done 2026-12-03 (#323).** swag deleted; boundary rule 2 for all of `api/` (Huma serves `/api/openapi.json` and `/api/docs`; Atlas rule `transport-sql`) | [HTTP contract decision](../../../.agents/decisions/2026-12-03-http-contract-from-go-types.md) | B11g | |
| B12 | **Done 2026-12-03 (#324)**: host filesystem facts split into `storage/hostfs`. Storage root split, cut chosen from `split-report` on the post-plan code | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | B11h | `storage/layout` is already the cleanest leaf |
| B13 | **B13a done 2026-12-03 (#325)** (`dbtypes` split; Atlas rules `catalog-repo-leaves` and `capability-rows`, 165 mentions; order B13b–m in server-structure "B13 sessions"). **B13b done 2026-12-03 (#326)** (`sharing`). **B13c done 2026-12-03 (#327)** (`agent`). **B13d done 2026-12-03 (#328)** (`assets`). **B13e done 2026-12-03 (#329)** (`search`). **B13f done 2026-12-03 (#330)** (`people`). **B13g done 2026-12-03 (#332)** (`species`). **B13h done 2026-12-03 (#333)** (`stacks`). **B13j done 2026-12-03 (#334)** (`system`). **B13i done 2026-12-03 (#335)** (`duplicates`). **B13k done 2026-12-03 (#336)** (`auth`). **B13l done 2026-12-03 (#337)** (`storage`). **B13m done 2026-12-03 (#338)** (`transport-rows`). Generated rows leave capability APIs, one PR per capability; the first PR splits `dbtypes`; `storage` goes after B12 | [database boundary decision](../../../.agents/decisions/2026-12-03-catalog-database-boundary.md) | B12 | |
| B14 | **Done 2026-12-03 (#339).** Size ceilings; decisions extracted; server-structure and atlas-rules completed | [capability layers decision](../../../.agents/decisions/2026-12-03-server-capability-layers.md) | B13 | |
| S13 | Promote: blocker gate, smoke checklist, #210 body, CI green on the final head; **Edwin merges** | [release-hardening.md](release-hardening.md), [rc-release.md](rc-release.md) Phase 2 | B14 | Everything above is on `dev` |
| S14 | Tag `v26.1.0-rc.1` after Edwin confirms in writing | [rc-release.md](rc-release.md) Phase 3 | S13 | |
| S15 | Post-tag smoke and compatibility fixture; release plans and this plan completed | [rc-release.md](rc-release.md) Phases 3–4 | S14 | |

## Why this order (decided 2026-10-28)

- **Atlas Phase A comes first.** It touches only tools, and it supplies three
  of the rule kinds the storage plans rely on:
  - `tx-purity` would have caught the face-crop open inside the writer
    transaction;
  - `calls` and `constructs` make `storage/layout` the only builder of
    private paths;
  - `calls` also limits who may wait on a lease.

  Writing these as `architecturecheck` snippets first would be throwaway
  work.
- **B1 and B2 come before the storage plans; B3–B14 come after them.**
  - B1 and B2 are mechanical: import paths and typed handles. Once they
    land, the storage plans put new code in its final packages and under the
    database boundary.
  - The capability moves (B3–B8) and the transport rewrite (B9–B11) move code
    that the storage plans are still changing, so they wait until it settles.
  - B12 was designed to cut the post-plan storage root, and B13 for
    `storage` needs B12.
- **Repository access comes before sidecars.** This reverses the earlier
  layout-plan note. RA2 makes handles fail fast, so the sidecar drain is
  written once against the final handle model. The deadlock mitigation from
  #267 covers the gap until RA lands.
- **Phase B still lands before rc.1.** B9–B11 change OpenAPI schema names and
  tighten request and response schemas. rc.1 freezes the public contract, so
  those changes belong before it.

## Validation boundaries

- Every row from Q0 to B14 is marked Done with its PR, in order.
- The validation boundaries of each named plan hold on `dev` at B14. Each
  plan except `rc-release.md`, `release-hardening.md`, and
  `rc-smoke-checklist.md` has been completed: its decisions are extracted and
  its file is deleted.
- S13–S15 run per their plans. This plan is deleted at S15.
