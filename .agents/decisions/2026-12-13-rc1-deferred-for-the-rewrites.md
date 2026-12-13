# Decision: rc.1 waits for the server and frontend rewrites; `server/` and `web/` are frozen references

Status: implemented — owner decision 2026-12-13. This retires the rc.1
release plans (release hardening, RC release, RC smoke checklist, rc.1
sequence). Their contents remain in git history at `5ac439c`.

## Problem

Every row of the rc.1 sequence up to B14 had landed on `dev`. All that was
left was the promotion (S13), the tag (S14) and the post-tag smoke (S15).
In the meantime, both halves of the product started to be rewritten:

- **Server.** `EdwinZhanCN/lumilio-server-next` rewrites the Server from
  scratch.
  - Its fixed points are the HTTP contract (`contract/openapi.json`), the
    on-disk repository format, and a judge. The judge compares the new
    Server with recordings of this repository's Server at `44d47d07`
    (`migration/LEGACY_REF`).
  - The catalog schema and everything else inside the Server are free to
    change.
- **Frontend.** `frontend/` rewrites `web/` on nsh 0.9
  ([plan](../../docs/exec-plans/active/frontend-nsh-rewrite.md)).

Tagging rc.1 from the current tree would publish code that both rewrites
discard. It would also turn the rc.1 compatibility baseline (catalog,
config, backups and markers upgraded in place by every later version) into
a promise the new Server must keep. That would remove the freedom of
catalog schema that the rewrite depends on.

## Decision

1. **No rc.1 from the current `server/` + `web/`.** The draft promotion PR
   #210 is closed unmerged. Milestones `v26.1.0-rc.1` and `v26.1.0-rc.2` are
   closed:
   - The four rc.1 blockers were fixed on `dev`: #222 by #251, #223 by #253,
     #242 by #250, and #264 by #265.
   - The rc.2 items #240 and #217 stay open without a milestone.
2. **The next release is planned when both rewrites near parity.** That plan
   is written fresh. It is not a revival of the retired rc.1 plans. It
   reuses these rules, which stay valid:
   - **Blocker definition.** A blocker is a bug that loses or corrupts user
     data, blanks or blocks a core flow (sign-in, upload, browse, view,
     search, albums, people, share, storage, backup and restore), or breaks
     install or upgrade.
   - **Fix before the tag.** A problem found before the tag that can be
     fixed is fixed before the tag.
   - **Evidence.** Readiness is shown by CI runs and checkouts, not by
     memory ([decision](2026-10-13-rc1-evidence-without-hardware.md)). The
     `release-smoke` workflow proves a published image, and the
     compatibility fixture is locked at tag time
     ([baseline](2026-09-24-rc-compatibility-baseline.md)).
   - **Tag confirmation.** The owner confirms a tag in writing, naming the
     exact `main` commit, before a session pushes it.
   - **Closing issues.** A `Closes #n` in a PR into `dev` never closes an
     issue, because GitHub fires it only on the default branch (`main`). The
     issue is closed by hand when the PR merges.
3. **Frozen references.**
   - `server/` stays at its behaviour as of `44d47d07`, and so does the
     Server that `desktop/` embeds and `deploy/` ships. Desktop host work
     that leaves Server behaviour alone, such as the updater in #240, is not
     frozen. A behaviour change there would make
     the judge's recordings disagree with this repository. Only build,
     tooling and test wiring that leaves Server behaviour alone changes,
     plus fixes for data loss in an existing install.
   - `web/` is frozen as the reference of the frontend rewrite, under that
     plan's contract 1.
   - New behaviour lands in the rewrites, after parity.
4. **Release notes stay as drafts.** `docs/releases/v26.1.0-rc.1*.md` stay as
   drafts. The next release plan rewrites them for its own tag and for the
   new Server's compatibility promise.
5. **Leftovers.**
   - The music E2E flake set aside as F1 and the release-hardening debt
     items stay in the
     [tech-debt tracker](../../docs/exec-plans/tech-debt-tracker.md),
     re-sorted by which rewrite owns them.
   - These release-hardening Phase 5 cleanups are dropped: the line-for-line
     splits of `app/app.go`, `StudioEditor.tsx` and `AccountTab.tsx`, and the
     Agent tool-chip progress and copy-answer features. The splits target
     frozen code. The features are new behaviour; ask for them again as
     issues against `frontend/` if they are wanted.
   - [Server data for the light table](../../docs/exec-plans/active/light-table-server-data.md)
     needs new Server API. It waits until the new Server has replaced
     `server/`.

## Alternatives considered

- **Tag rc.1 now, as the plans intended.** Rejected. Users would install a
  Server and frontend that are being replaced. The rc.1 compatibility
  promise would also force `lumilio-server-next` to migrate rc.1 catalogs,
  whose schema it deliberately does not keep.
- **Keep the rc.1 plans active with a "paused" status.** Rejected. Their
  remaining steps (S13–S15) name a promotion head, a smoke map and a
  compatibility fixture that all belong to the code being replaced. A plan
  that no session can advance is drift (`lumilio-exec-plan`).
- **Keep fixing bugs in `server/` while server-next is built.** Rejected,
  except for data loss in an existing install. Every behaviour change would
  have to be re-recorded into server-next's judge, or it would show up there
  as a mismatch.
