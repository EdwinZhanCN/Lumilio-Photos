/**
 * # Connection
 *
 * Connection owns which Server the desktop app uses: this computer's own,
 * which the app runs, or one the user gave an address. The web client has no
 * such choice and never loads this feature's native part.
 *
 * ## State
 *
 * {@link connection} is the Server of this start. The choice is a preference on
 * the device ({@link chooseServer}) and takes effect at the next start, so the
 * session in `lib/session` belongs to one Server for the life of the process.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   ConnectionGate --> openConnection
 *   openConnection --> startLocalServer
 *   openConnection --> connect
 *   ConnectionGate --> chooseServer
 *   chooseServer --> restart
 * ```
 *
 * ## Data
 *
 * {@link openConnection} starts this computer's Server through
 * {@link startLocalServer} and points the session at it with {@link connect}.
 * {@link isServer} checks a typed address, read by {@link originOf}, before it
 * is kept.
 *
 * @module
 */
import type { connect } from "../../lib/session";
import type { startLocalServer } from "../../platform/desktop";
import type { ConnectionGate } from "./ConnectionGate";
import type { chooseServer, connection, isServer, openConnection, originOf } from "./server";

export {};
