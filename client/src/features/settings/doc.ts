/**
 * # Settings
 *
 * Settings owns the Settings sections: Account, Appearance, Storage (from
 * Repositories), Processing (from Monitor), AI, Cloud import, Users, Server and
 * About.
 *
 * ## State
 *
 * Each section loads its facts and keeps a draft; Save sends the draft and
 * reloads. Appearance and the health check interval are local preferences.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   AccountSection --> PasskeysDialog
 *   AISection --> toServerDraft
 *   ServerSection --> BackupSection
 *   ServerSection --> TailscaleSection
 *   CloudSection --> Providers["Cloud providers"]
 *   UsersSection --> Users["User directory"]
 * ```
 *
 * ## Data
 *
 * The sections read and patch `/settings/system`, `/users`, `/cloud/*`,
 * `/auth/mfa*` and the backups ({@link listBackups}, {@link restoreBackup});
 * {@link TailscaleSection} follows `/settings/tailscale`;
 * the AI draft is {@link toServerDraft} and {@link buildPayload}.
 *
 * @module
 */
import type { AboutSection } from "./about/AboutSection";
import type { AccountSection } from "./account/AccountSection";
import type { PasskeysDialog } from "./account/PasskeysDialog";
import type { AISection } from "./ai/AISection";
import type { buildPayload, toServerDraft } from "./ai/aiDraft";
import type { CloudSection } from "./cloud/CloudSection";
import type { BackupSection } from "./server/BackupSection";
import type { ServerSection } from "./server/ServerSection";
import type { TailscaleSection } from "./server/TailscaleSection";
import type { listBackups, restoreBackup } from "./server/backups";
import type { UsersSection } from "./users/UsersSection";

export {};
