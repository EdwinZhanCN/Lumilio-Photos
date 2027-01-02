/**
 * # Settings
 *
 * Settings owns the Settings sections: Account, Appearance, Storage (from
 * Repositories), Processing (from Monitor), AI, Cloud import, Users, Server,
 * Desktop app and About.
 *
 * ## State
 *
 * Each section loads its facts and keeps a draft; Save sends the draft and
 * reloads. Lumi Intelligence's switches apply at once. Appearance and the
 * health check interval are local preferences.
 * {@link DesktopSection}, which the desktop app alone loads, sets what
 * {@link changeLocalServer} keeps for this computer's Server; each change
 * applies at once. Its {@link LumiSection} keeps nothing: what it shows and
 * changes is Lumi's own on this computer.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   AccountSection --> PasskeysDialog
 *   AISection --> toServerDraft
 *   AISection --> followLumi
 *   AISection --> LumiIntelligence
 *   LumiIntelligence --> ReindexDialog
 *   ServerSection --> BackupSection
 *   ServerSection --> TailscaleSection
 *   DesktopSection --> changeLocalServer
 *   CloudSection --> Providers["Cloud providers"]
 *   UsersSection --> Users["User directory"]
 * ```
 *
 * ## Data
 *
 * The sections read and patch `/settings/system`, `/users`, `/cloud/*`,
 * `/auth/mfa*` and the backups ({@link listBackups}, {@link restoreBackup});
 * {@link TailscaleSection} follows `/settings/tailscale`;
 * Lumi Agent's draft is {@link toServerDraft} and {@link buildPayload}. What
 * Lumi has read and its nodes come from {@link followLumi}
 * (`/assets/indexing/stats`, `/admin/lumen/runtime`), and {@link lumiStatus}
 * picks the sentence over them.
 *
 * @module
 */
import type { AboutSection } from "./about/AboutSection";
import type { AccountSection } from "./account/AccountSection";
import type { PasskeysDialog } from "./account/PasskeysDialog";
import type { AISection } from "./ai/AISection";
import type { buildPayload, toServerDraft } from "./ai/aiDraft";
import type { followLumi } from "./ai/lumi/facts";
import type { LumiIntelligence } from "./ai/lumi/LumiIntelligence";
import type { ReindexDialog } from "./ai/lumi/ReindexDialog";
import type { lumiStatus } from "./ai/lumi/status";
import type { changeLocalServer } from "../connection";
import type { CloudSection } from "./cloud/CloudSection";
import type { DesktopSection } from "./desktop/DesktopSection";
import type { LumiSection } from "./desktop/LumiSection";
import type { BackupSection } from "./server/BackupSection";
import type { ServerSection } from "./server/ServerSection";
import type { TailscaleSection } from "./server/TailscaleSection";
import type { listBackups, restoreBackup } from "./server/backups";
import type { UsersSection } from "./users/UsersSection";

export {};
