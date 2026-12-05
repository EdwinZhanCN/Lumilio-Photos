# Settings

Settings owns the authenticated `/settings/<section>` pages (Account,
Appearance, AI, Cloud import, Users, Server, About), device-local
preferences, server-backed mutable system settings, runtime information,
SQLite backup management, cloud-account composition, and administrator user
management. Repository and Cloud data contracts remain in their own
features; the Storage and Processing sections of the same left
sub-navigation belong to the features that own them.

AI is the one Settings page for both AI capabilities: Lumilio Agent (the
LLM provider and model) and the Lumen capability switches. Lumen
Intelligence itself is a view of the collection, not a setting: it has its
own sidebar entry at `/lumen` and belongs to Monitor.

Every section is one Ledger page: a `LedgerPage` with a `PageHeader` named
like its sub-navigation entry, then two-column sections of grouped rows. The
area layout in the app shell draws the sub-navigation; this feature only
supplies the section pages.

## State

Device-local preferences live in the lower shared
[usePreferencesStore](../../lib/preferences/preferences.ts) under [PREFERENCES_STORAGE_KEY](./state/registry.ts).
[usePreference](../../lib/preferences/preferences.ts) applies ordinary choices immediately, while
[useDebouncedPreference](../../lib/preferences/preferences.ts) delays high-frequency persistence.

Rich server-backed editors use [useDraftSettings](./hooks/useDraftSettings.ts): a local draft,
dirty/reset/save state, and explicit commit through [SaveBar](./components/SaveBar.tsx), a row of
buttons that shows dirty, submitting, failed (the localized Problem) and
saved. [useAISettingsDraft](./flows/ai/useAISettingsDraft.ts) adapts LLM credentials and semantic,
video-semantic, BioCLIP, OCR, and face switches. Its provider select and
required-field checks consume the Server-advertised descriptor contract
through [normalizeProviderDescriptors](./model/llmProviders.ts); the Web keeps only the
exhaustive localized label boundary for known product IDs. Optional
endpoints remain empty so the pinned provider adapter applies its
deterministic default; the Web does not duplicate provider endpoint
defaults. Server facts remain Query data and are not copied into the
preferences store.
[useGeocodingSettingsDraft](./flows/server/useGeocodingSettingsDraft.ts) gives the Server section an explicit local
draft for the provider, endpoint, language, and User-Agent aggregate.

The active section is the route path. Repository browse and upload
preferences are owned by Repositories; authentication reset clears those
user-scoped ids while retaining device language, theme, and layout.

## Flows

```mermaid
flowchart TD
    ROUTE["/settings/section"] --> ACCOUNT["Account"]
    ROUTE --> APPEARANCE["Appearance"]
    ROUTE --> CLOUD["Cloud import"]
    ROUTE --> SERVER["Server"]
    ROUTE --> ABOUT["About"]
    ROUTE -. admin .-> AI["AI"]
    ROUTE -. admin .-> USERS["Users"]
    AI --> SAVE["SaveBar"]
    SERVER --> SAVE
```

Account, Appearance, Cloud import, Server, and About are available to
authenticated users; AI and Users are admin-only. Account shows the
profile, then security rows that each open a dialog: [PasswordDialog](./flows/account/PasswordDialog.tsx),
[AuthenticatorDialog](./flows/account/AuthenticatorDialog.tsx), [PasskeysDialog](./flows/account/PasskeysDialog.tsx) and
[PermissionsDialog](./flows/account/PermissionsDialog.tsx). Users is a table whose rows open
[UserDetailDialog](./flows/users/UserDetailDialog.tsx). Cloud import lists sources as rows with their state
and one action, and [AddCredentialDialog](./flows/cloud/AddCredentialDialog.tsx) connects a new one.

[BackupSection](./flows/server/BackupSection.tsx) owns automatic backup schedule/retention plus list,
create, download, restore, and delete interaction. A successful restore
reloads the application because the entire catalog and every cached server
fact have changed.
[GeocodingSection](./flows/server/GeocodingSection.tsx) owns the manual-save reverse-geocoding editor. It
keeps privacy-sensitive endpoint and User-Agent edits local until the admin
explicitly saves them.

## Data

[useSystemSettings](./api/useSystemSettings.ts) reads `/api/v1/settings/system`.
[useUpdateSystemSettings](./api/useSystemSettings.ts) invalidates system settings, setup status,
and capabilities; [useValidateLLMSettings](./api/useSystemSettings.ts) is an explicit validation
command. [useRuntimeInfo](./api/useRuntimeInfo.ts) reports effective manifest-derived runtime
configuration and is display-only.

[useBackups](./api/useBackups.ts) owns the backup list and temporary post-create polling;
[useRestoreBackup](./api/useBackups.ts) performs catalog replacement. Restore polling keeps
the durable Problem Reference and [BackupSection](./flows/server/BackupSection.tsx) localizes it only at
presentation, allowing a language change during recovery. The Cloud section consumes
the Cloud public entry, and the Users and Account sections consume Users/Auth public
entries. The Settings root `index.ts` exposes only preference effects and
the narrow preference hook required by application composition.
