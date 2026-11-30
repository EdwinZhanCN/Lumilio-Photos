# Repositories

Repositories owns the shared repository option contract, browse scope,
concrete upload destination, and the admin Storage surface. Manage consumes
the non-admin list; admin Storage owns authorization, create/open, verify,
reconnect, detach, and native Desktop handoff.

## State

Repository lists, Storage view, diagnostics, and cloud status are TanStack
Query server state. Browse and working repository ids are user-scoped
persisted preferences and are cleared by authentication reset.

[useBrowseScope](./flows/browse-scope/useBrowseScope.ts) permits an empty value meaning all repositories.
[useWorkingRepository](./flows/working-repository/useWorkingRepository.ts) must resolve one concrete upload destination;
when no valid explicit choice exists it selects an upload-eligible primary
or first option. An explicit choice remains selected if it later becomes
unavailable so the application can explain the blocked target rather than
silently switch. Scan/detection id sets are request-local interaction inside
[useRepositoryScan](./api/useRepositoryScan.ts).

## Flows

```mermaid
flowchart TD
    BROWSE["browse pages"] --> BSCOPE["BrowseScopeSelect"]
    UPLOAD["Upload"] --> WORKING["useWorkingRepository"]
    MANAGE["Manage"] --> TARGETS["useRepositoryOptions"]
    STORAGE["admin Storage: status Ledger"] --> VIEW["useStorageView"]
    STORAGE --> ACTIVITY["ActivityLog"]
    STORAGE --> DIAGNOSTICS["useStorageDiagnostics"]
    VIEW --> ROWS["RepositoryRows"]
    ROWS --> ROW["RepositoryRowActions"]
    ROW --> INSPECTOR["RepositoryInspector"]
    INSPECTOR --> DIAGNOSTICS
    VIEW --> CREATE["AddRepositoryModal"]
    VIEW --> HOST["NativeHostActionModal"]
    HOST --> DESKTOP["local Desktop approval"]
    VIEW --> CANDIDATES["RepositoryCandidateModal"]
    VIEW --> VERIFY["verify / history / cancel / duplicates / stacks"]
```

[BrowseScopeSelect](./flows/browse-scope/BrowseScopeSelect.tsx) is shared by read-oriented pages. Manage consumes
[useRepositoryOptions](./api/useRepositoryOptions.ts) for its upload target only; it never renders an
administration surface.

Admin Storage is [StoragePanelFlow](./flows/storage-panel/StoragePanelFlow.tsx), a status Ledger. It opens with
one sentence that answers "does anything need me?", written from the served
view and diagnostics only (reachability, free space on distinct storage,
missing assets), with the time of the last check as its caption. An
attention group exists only while a Storage Location is unreachable, a
Repository is offline, mismatched, read-only, low on space or awaiting a
recovery decision, or has missing assets; each row carries its one
contextual action. Then comes one group per Storage Location, built by
[StorageLocationSection](./flows/storage-panel/StorageLocationSection.tsx): its name, its folder in monospace, a
capacity bar, and a Used, Free, Total strip, all read from the Location's
entry in [useStorageDiagnostics](./api/useStorageDiagnostics.ts). A figure the Server did not measure
is a dash, never an estimate, and the status sentence states free space only
when every reachable Location was measured and shared storage is counted
once. Its Repositories are [RepositoryRows](./flows/storage-panel/RepositoryRows.tsx): assets, the last scan from
[useRepositoryLatestScan](./api/useRepositoryLatestScan.ts), a state badge only when the state is not
normal, and one contextual action chosen by
[RepositoryRowAction](./flows/storage-panel/RepositoryRowActions.tsx) (Cancel scan, Reconnect, Review missing, or
Scan) with every other command in the overflow menu of
[RepositoryMenuItems](./flows/storage-panel/RepositoryRowActions.tsx). Missing and trash counts appear under the name
only above zero and link to their scoped views. Add Repository is the page's
one ink action; the maintenance rebuilds passed by the app shell sit in the
header overflow menu. [ActivityLog](./flows/storage-panel/ActivityLog.tsx) closes the page: the durable audit
trail written as sentences by [activitySentence](./flows/storage-panel/activityCopy.ts), never as action
codes or actor identifiers, with an object's name resolved from the storage
view while it is still registered.
Remove missing items and Empty trash require a confirmation that names the
Repository, target only that Repository's entries, and refresh the Storage
projection after success or partial failure.
[RepositoryInspector](./flows/storage-panel/RepositoryInspector.tsx) is the read-only Details dialog of one
Repository: a definition list of where it is measured, its state, every
action the Server withholds with the Server's blockers and the legal
alternatives (the action's name from [storageActionLabel](./model/storageActionCopy.ts)), and the
technical identity an operator may need to copy. Capacity has exactly one
form there, a sentence naming its storage once.
[deriveStorageLabel](./model/storageLabels.ts) turns the Server's mount path into the storage
identity a reader recognizes; nothing is grouped by backing storage, because
one Storage Location can hold Repositories on different mounts.
Creation is a four-step [AddRepositoryModal](./flows/storage-panel/AddRepositoryModal.tsx) dialog with its step count visible that selects an
authorized Storage Location, an explicit stable direct-child storage folder,
and an immutable storage strategy through [useCreateRepository](./api/useCreateRepository.ts).
Its Review step asks the Server to assess that exact target through
[useStorageAssessment](./api/useStorageAssessment.ts): the response names the risks to acknowledge
(or a typed refusal such as network storage) and a consent token bound to
the target's facts. [StorageRiskConfirmation](./components/StorageRiskConfirmation.tsx) renders the risks with
[storageRiskLabel](./model/storageRiskCopy.ts) and the acknowledgement is sent with the token;
a changed token, a `storage/confirmation-required`, or a
`storage/assessment-stale` Problem resets it, so consent never outlives the
facts it was given for. Server candidates only suggest folder names. A
create that finds an existing Repository hands the user to Open Existing
(native or [RepositoryCandidateModal](./flows/storage-panel/RepositoryCandidateModal.tsx)) with the Storage Location and
folder retained. Every Web creation entry uses [StorageStrategyPicker](./components/StorageStrategyPicker.tsx);
later PATCH mutation remains unavailable.

[NativeHostActionModal](./flows/storage-panel/NativeHostActionModal.tsx) persists requests for a Desktop-native folder
grant and polls their durable status. The shared HTTP contract never accepts
a filesystem path or exposes the native approval nonce. A folder Desktop
chose is reviewed by the Server's shared storage assessment: a
`storage_risk` decision renders [StorageRiskConfirmation](./components/StorageRiskConfirmation.tsx) with the
same risk codes as the create review and is confirmed by those codes, and a
changed risk set asks again. Reconnect-versus-copy conflicts return
user-facing resolutions and require an explicit copy confirmation. Reconnect
re-points a registration at the folder that holds it now and never moves
files: the row offers it only while the Server reports the registered
original as positively unavailable, and the external Storage Location menu
carries a direct **Reconnect Storage Location** entry on a Desktop host,
disabled with the Server's reason beneath it while the policy withholds it. A task
the role-aware policy withheld carries its typed Problem and blockers, and
an expired or declined request is a normal outcome that keeps the form and
offers to send it again. Standalone and Docker deployments use
[RepositoryCandidateModal](./flows/storage-panel/RepositoryCandidateModal.tsx) instead. Both open paths show
[PortableFactsNote](./components/PortableFactsNote.tsx): ratings, likes and tags come back from the
folder's asset sidecars, while Albums, People, Events and share links
need a catalog backup.

Every dialog of the flow is a `@lumilio/ui` `Dialog` or `ConfirmDialog`
with its fields in `Field`s, showing a failure inside and refusing dismissal
while its action is pending; an irreversible confirmation names the object
and its danger button is labelled with the verb and the object. Renaming a
Repository stays a dialog rather than an inline edit because it is reached
from a menu and carries Server validation.

Repository rows keep unavailable repositories visible for diagnosis.
Parent Storage Location status does not veto a healthy child. Cloud
credentials and import status come through the Cloud public entry rather
than being reimplemented here.

[RecoveryInventoryModal](./flows/storage-panel/RecoveryInventoryModal.tsx) is the private-recovery inventory of one
Repository, read through [useRepositoryRecovery](./api/useRepositoryRecovery.ts) from the receipts a
registration wrote: the inherited Trash still held out of automatic expiry
(decided in the Trash view), Studio records attached to their proven photo
or kept for review, and unfinished uploads, interrupted writes, and
unknown files kept for export. Export leaves an item in place; delete is an explicit, confirmed
removal recorded in the receipt. The Details dialog carries the held and
pending counts from the Storage view; nothing in the inventory changes
without the user.

## Data

[useRepositoryOptions](./api/useRepositoryOptions.ts) adapts `GET /api/v1/storage/targets` through
[normalizeRepositoryOptions](./model/repositoryOptions.ts). [useStorageView](./api/useStorageView.ts) is the admin
aggregate. Both expose the discriminated [StorageEntity](./types.ts) presentation
contract: transport `name` becomes explicit `rawName`, while stable Storage
Location `kind` and Repository `role` determine reserved product names
through [getStorageEntityDisplayName](./model/storageEntities.ts). UI consumers never infer
identity from seeded English names.
[buildStorageView](./flows/storage-panel/storageViewModel.ts) projects the admin read model without inventing
admission: reading and writing eligibility remain the Server's
`GET /api/v1/storage/targets` facts consumed through
[getRepositoryEffectiveState](./model/repositoryOptions.ts) for the non-admin surfaces.
[getRepositoryEffectiveState](./model/repositoryOptions.ts) maps closed admission reasons
(`offline`, `identity_error`, `read_only`, `low_space`, `paused`, `busy`,
`recovery_required`) and does not overlay Location health.
[useNativeHostCapability](./api/useNativeHostActions.ts) gates Desktop handoff entry points and
[useNativeHostAction](./api/useNativeHostActions.ts) resumes an outstanding task after refresh.
[useRepositoryCandidates](./api/useRepositoryCandidates.ts) provides the bounded standalone directory
classification surface.
[useStorageDiagnostics](./api/useStorageDiagnostics.ts) feeds each Storage Location's folder and
capacity and the technical details, and [ActivityLog](./flows/storage-panel/ActivityLog.tsx) renders the
durable audit trail, both on the admin-only Storage page. The support-bundle
query downloads the diagnostic archive from that page.

[useRepositoryScan](./api/useRepositoryScan.ts) starts verification and stack detection.
[useRepositoryVerificationCancel](./api/useRepositoryVerifications.ts) cancels the latest active run, and
[VerificationHistoryModal](./flows/storage-panel/VerificationHistoryModal.tsx) lists durable runs plus one-run detail.
Duplicate detection uses [useRepositoryDuplicateDetect](./api/useRepositoryDuplicateDetect.ts) against
`/duplicates/detect` without importing Collections. A
verification mutation settles when the Server transaction returns its
immutable operation id and inserted/coalesced fact; it never waits for
background crawl or processing. Repository conflicts use the exact generated
Problem subtype for safe recovery facts. Scan and native-host terminal
states retain a Problem Reference, and their flows call
[localizeProblemReference](../../lib/http-commons/problem.ts) only when rendering. Consumers must use
the root `index.ts`, which is the complete cross-feature contract.
