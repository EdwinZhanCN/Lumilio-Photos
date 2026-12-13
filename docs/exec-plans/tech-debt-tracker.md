# Tech Debt Tracker

Keep this list short. Each item must describe current behavior, name a concrete
owner path, and explain the user or release impact. Completed history belongs in
the relevant exec plan, not in this file.

Last aligned with the codebase: 2026-12-13. `server/` and `web/` are frozen
references for their rewrites
([decision](../../.agents/decisions/2026-12-13-rc1-deferred-for-the-rewrites.md)).

The 2026-12-13 alignment removed these items:

- **The specs had not run against the light-table interface.** They have since
  run in every rc.1 section run up to B14.
- **Structure debt inside the frozen `server/`.** This covered the three Asset
  type copies, the `capability-rows` blind spot, the storage root size and the
  transport SQL ceilings. `lumilio-server-next` does not keep the old package
  structure.
- **Server test gaps** (the Linux bind-mount capacity test) and **naming debt**
  (`RiskConfirmation`).
- **Three `web/` defects.** They moved to the frontend rewrite plan as fixes
  instead of ports.

## Legacy Server behaviour (inputs for `lumilio-server-next`)

These describe what `server/` at `44d47d07` does, which is also what the
judge of `EdwinZhanCN/lumilio-server-next` records. Each item is fixed in
the new Server once it reaches parity, or recorded there as a deliberate
deviation. Nothing here is fixed in `server/`.

- **Music embedded covers are not materialized as thumbnails.** Owner:
  `server/internal/ingest/processors/audio_helpers.go`. Bandcamp audio retains
  embedded artwork, but the audio pipeline does not generate image thumbnails;
  assigning an audio asset as album cover produces a 404. Demo albums use the
  placeholder.
- **Event rebuild lacks a seven-media late-EXIF fixture and a legacy-data
  recovery run.** Owner: `server/internal/event`.
  - Targeted API and domain tests cover the observed production failures.
  - There is no fixture of seven logical media whose capture times arrive
    after first publish. A late EXIF update therefore has no end-to-end proof
    that one Event publishes seven projected members.
  - There is no one-shot recovery against stuck claims, redirect chains,
    manual covers and membership collisions.
- **Repository removal purges in one writer transaction.** Owner:
  `server/internal/storage/repo_manager.go` (`RemoveRepository`) and
  `lifecycle.PurgeRepositoryEntriesTx`. Removing a 100k-file repository holds
  the writer far past the 25 ms budget. Purging in pages of 256 under a
  maintenance state would bound it.
- **`DeleteStorageLocation` does not re-derive the Location action policy
  under its lease.** Owner: `server/internal/storage/repo_manager.go`.
  - Every Repository command and the Location reconnect re-derive the policy
    on the row they hold under the lease. This command does not; only its
    pre-refactor checks guard it.
  - A Location detached while a child registration or pending mutation
    appears in between is caught by those old checks, not by the policy.
- **The API reference page loads Swagger UI from a CDN.** Owner:
  `server/internal/api/httpx/api.go`. On an offline or air-gapped Server, or
  behind a strict CSP, `/api/docs` is blank; `/api/openapi.json` is
  unaffected.

## Browser E2E (moves to `frontend/e2e` at the frontend cutover)

- **Video semantic E2E does not prove reprocess completion or persisted
  per-video frame counts.** Owner: `web/e2e/specs/video-semantic-regression.spec.ts`.
  - Per-asset reprocess receipts have no read endpoint, so that step asserts
    acceptance only.
  - `queued_jobs` stays a global backlog even when filtered by repository, so
    a slice cannot read queue-idle as proof that its own video finished.
- **Two music specs flaked once and never reproduced.** Owner:
  `web/e2e/specs/music.spec.ts:136` and `music-agent.spec.ts:135`
  (rc.1 row F1, set aside by the owner 2026-11-16).
  - What failed: playback stuck at the position before navigation, and the
    second "Music selection" region did not render after Refine.
  - What was tried: 23 plus 18 runs on the Radxa without a reproduction.
  - Lead: only the Mac's Playwright browser plays through a real audio
    device.
  - A related one-off: a real `pause` at 0.067 s during the music-agent
    audition.
  - If either recurs, capture a trace before touching a timeout.
- **`LoginPage.signIn` waits only the default 5 s for the post-login URL.**
  Owner: `web/e2e/pages/login.page.ts`. It timed out under heavy CPU
  throttling, never yet in CI. Give it an explicit, commented budget if it
  appears in CI.
- **The Docker E2E stack exposes one filesystem.** Owner: `web/e2e/compose.yml`.
  A removable or non-default Storage Location on its own volume cannot be
  mounted into the stack. That journey stays a Web flow spec plus Server
  injected-fact tests, and the native picker pass has never run.

## Desktop

The two items of the 2026-10-26 Desktop correctness review are closed by the
MyGo migration
([decision](../../.agents/decisions/2026-11-12-desktop-mygo-native-host.md)).

- **Four Server storage tests fail on the Windows runner.** Owner:
  `server/internal/storage/repository_barrier_test.go`,
  `repository_access_stress_test.go` and
  `server/internal/storage/assetsidecar/drain_test.go`. The
  `desktop windows` job runs `server:test:ci`, and these four have failed
  there on `dev` since at least 2026-12-05 (`44d47d07`):
  - The two reconnect-drain tests and the access stress test move a
    repository directory while the test holds a handle inside it. Windows
    refuses that rename ("being used by another process"), so the scenario
    the tests build cannot occur there.
  - `TestDrainKeepsTheAssetQueuedWhileItsRepositoryIsUnavailable/not_writable`
    makes the directory unwritable with POSIX permissions, which Windows
    ignores.

  Making them pass would mean skipping them per platform, which the rules
  forbid, or writing Windows fixtures for the frozen `server/`. The new
  Server's tests cover Windows on their own terms. Until then, the job is red
  on every PR that runs it.
- **The Windows package and installer have never run.** Owner:
  `desktop/cmd/devtool` and `.github/workflows/release.yml`.
  - The DLL staging keeps the proven `ntldd` closure but now runs before the
    link.
  - The installer is MyGo's NSIS one instead of Inno Setup.
  - CI compiles and tests on Windows; nothing has yet installed and launched
    the result.
- **Updates are built off.** Owner: `desktop/mygo.config.ts`. A build has an
  update feed only once the update public key is committed (the Updates
  section of `desktop/README.md` says where) and the release workflow holds
  its secret half. The released-build updater proof is #240.
- **A refused update signature is recognized by its message.** Owner:
  `desktop/internal/host/updates.go`. MyGo exposes no typed error for an
  artifact signed with another key. If the message changes, the refusal is
  reported as an ordinary failed download: it is retried and still never
  installed. Ask upstream for a typed error.
- **The JSON codec falls back under Go 1.27.** Owner: the Server's `gin` and
  `eino` dependencies as Desktop builds them. `bytedance/sonic` supports Go up
  to 1.26, so a Desktop build (MyGo holds Go 1.27) logs a warning and uses
  `encoding/json`. Behaviour is the same; the cost is unmeasured.
- **The tray menu and input-method composition are unproven by automation.**
  Owner: `desktop/internal/host`.
  - Automation read the menu's structure and labels from the accessibility
    tree, and drove the window's text input through it.
  - It never really clicked the tray icon or composed Chinese with an input
    method.

## Lumi

- **Lumi's CUDA path is unverified on NVIDIA hardware.** Owner:
  `deploy/compose/compose.yml` (`lumi`, `gpus: all`) and Desktop's
  `lumen.Runtimes` on `windows/amd64`.
  - Vulkan (Intel N100), Metal and CPU ran against real Lumi.
  - No NVIDIA host was available, so the CUDA choice is proven only up to the
    CPU fallback.
- **The bundled Lumi node holds its models while idle.** Owner: Lumi
  (`lumid`), consumed by `deploy/compose/compose.yml` (`ml` profile) and
  Desktop.
  - SigLIP, faces and OCR keep about 2.5 GB resident with no tasks queued,
    which is why the bundled container is opt-in.
  - Idle unload in lumid would let it default on for small hosts.
