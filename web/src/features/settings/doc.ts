/**
 * # Settings
 *
 * Settings owns the authenticated `/settings/<section>` pages (Account,
 * Appearance, AI, Cloud import, Users, Server, About), device-local
 * preferences, server-backed mutable system settings, runtime information,
 * SQLite backup management, cloud-account composition, and administrator user
 * management. Repository and Cloud data contracts remain in their own
 * features; the Storage and Processing sections of the same left
 * sub-navigation belong to the features that own them.
 *
 * AI is the one Settings page for both AI capabilities: Lumilio Agent (the
 * LLM provider and model) and the Lumen capability switches. Lumen
 * Intelligence itself is a view of the collection, not a setting: it has its
 * own sidebar entry at `/lumen` and belongs to Monitor.
 *
 * Every section is one Ledger page: a `LedgerPage` with a `PageHeader` named
 * like its sub-navigation entry, then two-column sections of grouped rows. The
 * area layout in the app shell draws the sub-navigation; this feature only
 * supplies the section pages.
 *
 * ## State
 *
 * Device-local preferences live in the lower shared
 * {@link usePreferencesStore} under {@link PREFERENCES_STORAGE_KEY}.
 * {@link usePreference} applies ordinary choices immediately, while
 * {@link useDebouncedPreference} delays high-frequency persistence.
 *
 * Rich server-backed editors use {@link useDraftSettings}: a local draft,
 * dirty/reset/save state, and explicit commit through {@link SaveBar}, a row of
 * buttons that shows dirty, submitting, failed (the localized Problem) and
 * saved. {@link useAISettingsDraft} adapts LLM credentials and semantic,
 * video-semantic, BioCLIP, OCR, and face switches. Its provider select and
 * required-field checks consume the Server-advertised descriptor contract
 * through {@link normalizeProviderDescriptors}; the Web keeps only the
 * exhaustive localized label boundary for known product IDs. Optional
 * endpoints remain empty so the pinned provider adapter applies its
 * deterministic default; the Web does not duplicate provider endpoint
 * defaults. Server facts remain Query data and are not copied into the
 * preferences store.
 * {@link useGeocodingSettingsDraft} gives the Server section an explicit local
 * draft for the provider, endpoint, language, and User-Agent aggregate.
 *
 * The active section is the route path. Repository browse and upload
 * preferences are owned by Repositories; authentication reset clears those
 * user-scoped ids while retaining device language, theme, and layout.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart TD
 *     ROUTE["/settings/section"] --> ACCOUNT["Account"]
 *     ROUTE --> APPEARANCE["Appearance"]
 *     ROUTE --> CLOUD["Cloud import"]
 *     ROUTE --> SERVER["Server"]
 *     ROUTE --> ABOUT["About"]
 *     ROUTE -. admin .-> AI["AI"]
 *     ROUTE -. admin .-> USERS["Users"]
 *     AI --> SAVE["SaveBar"]
 *     SERVER --> SAVE
 * ```
 *
 * Account, Appearance, Cloud import, Server, and About are available to
 * authenticated users; AI and Users are admin-only. Account shows the
 * profile, then security rows that each open a dialog: {@link PasswordDialog},
 * {@link AuthenticatorDialog}, {@link PasskeysDialog} and
 * {@link PermissionsDialog}. Users is a table whose rows open
 * {@link UserDetailDialog}. Cloud import lists sources as rows with their state
 * and one action, and {@link AddCredentialDialog} connects a new one.
 *
 * {@link BackupSection} owns automatic backup schedule/retention plus list,
 * create, download, restore, and delete interaction. A successful restore
 * reloads the application because the entire catalog and every cached server
 * fact have changed.
 * {@link GeocodingSection} owns the manual-save reverse-geocoding editor. It
 * keeps privacy-sensitive endpoint and User-Agent edits local until the admin
 * explicitly saves them.
 *
 * ## Data
 *
 * {@link useSystemSettings} reads `/api/v1/settings/system`.
 * {@link useUpdateSystemSettings} invalidates system settings, setup status,
 * and capabilities; {@link useValidateLLMSettings} is an explicit validation
 * command. {@link useRuntimeInfo} reports effective manifest-derived runtime
 * configuration and is display-only.
 *
 * {@link useBackups} owns the backup list and temporary post-create polling;
 * {@link useRestoreBackup} performs catalog replacement. Restore polling keeps
 * the durable Problem Reference and {@link BackupSection} localizes it only at
 * presentation, allowing a language change during recovery. The Cloud section consumes
 * the Cloud public entry, and the Users and Account sections consume Users/Auth public
 * entries. The Settings root `index.ts` exposes only preference effects and
 * the narrow preference hook required by application composition.
 *
 * @module
 */
import type { useBackups, useRestoreBackup } from "./api/useBackups.ts";
import type { useRuntimeInfo } from "./api/useRuntimeInfo.ts";
import type {
  useSystemSettings,
  useUpdateSystemSettings,
  useValidateLLMSettings,
} from "./api/useSystemSettings.ts";
import type { SaveBar } from "./components/SaveBar.tsx";
import type { AuthenticatorDialog } from "./flows/account/AuthenticatorDialog.tsx";
import type { PasskeysDialog } from "./flows/account/PasskeysDialog.tsx";
import type { PasswordDialog } from "./flows/account/PasswordDialog.tsx";
import type { PermissionsDialog } from "./flows/account/PermissionsDialog.tsx";
import type { useAISettingsDraft } from "./flows/ai/useAISettingsDraft.ts";
import type { AddCredentialDialog } from "./flows/cloud/AddCredentialDialog.tsx";
import type BackupSection from "./flows/server/BackupSection.tsx";
import type GeocodingSection from "./flows/server/GeocodingSection.tsx";
import type { useGeocodingSettingsDraft } from "./flows/server/useGeocodingSettingsDraft.ts";
import type { UserDetailDialog } from "./flows/users/UserDetailDialog.tsx";
import type { useDraftSettings } from "./hooks/useDraftSettings.ts";
import type { normalizeProviderDescriptors } from "./model/llmProviders.ts";
import type { PREFERENCES_STORAGE_KEY } from "./state/registry.ts";
import type {
  useDebouncedPreference,
  usePreference,
  usePreferencesStore,
} from "../../lib/preferences/preferences.ts";
