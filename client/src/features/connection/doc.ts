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
 * {@link trouble} is why that Server cannot be used now; it covers the app
 * until it is settled. {@link asking} is set while the system seems to ask the
 * user whether the app may read the kept sign-in.
 *
 * What the user set for this computer's own Server ({@link localSettings}: its
 * Default Storage Location, whether the local network reaches it, a Lumi node)
 * is a preference too, given to the Server at each start.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   ConnectionGate --> openConnection
 *   openConnection --> startLocalServer
 *   openConnection --> identify
 *   openConnection --> openAuth
 *   openConnection --> connect
 *   ConnectionGate --> chooseServer
 *   chooseServer --> restart
 *   useNearby --> watchNearbyServers
 *   useNearby --> identify
 *   chooseDefaultLocation --> changeLocalServer
 *   changeLocalServer --> allowLan
 *   changeLocalServer --> restartLocalServer
 * ```
 *
 * ## Data
 *
 * {@link openConnection} starts this computer's Server through
 * {@link startLocalServer}, asks what answers ({@link identify}) and only then
 * opens the kept sign-in ({@link openAuth}), waiting for the user as long as
 * the system asks them, and points the session at the Server with
 * {@link connect}. A system that refuses is a trouble to try again. The
 * session asks what answers again before each refresh. A typed address, read by
 * {@link originOf}, is asked the same before it is kept. Beside the field are
 * the Servers that announce themselves in the local network
 * ({@link useNearby}), each only once it has answered that it is one.
 *
 * {@link changeLocalServer} restarts this computer's Server in place, so the
 * session goes on. A setting the Server does not start with is taken back, and
 * {@link startFailureReason} says why in the user's words. None can be made
 * while the app sends or saves files ({@link changeable}), which a restart
 * would end. Before the Server is shared the system's firewall has to let others
 * in ({@link allowLan}); while it does not, {@link notShared} says why and the
 * Server stays as it is. A Server that does not start because of its folder takes another
 * with {@link startElsewhere}.
 *
 * {@link localServerEnded} is asked while that Server runs: one that ends by
 * itself is a trouble too, and trying again starts it.
 *
 * {@link judge} compares contract versions: a Server that no longer serves
 * this client's, or whose major is older, is refused with the side to update;
 * an older minor works and is mentioned once.
 *
 * @module
 */
import type { connect } from "../../lib/session";
import type { openAuth } from "../../platform/auth";
import type { allowLan, localServerEnded, restartLocalServer, startLocalServer } from "../../platform/desktop";
import type { ConnectionGate } from "./ConnectionGate";
import type { identify, judge } from "./identity";
import type { useNearby } from "./nearby";
import type { watchNearbyServers } from "../../platform/nearby";
import type { changeable, changeLocalServer, chooseDefaultLocation, notShared } from "./local";
import type { localSettings, startFailureReason } from "./localSettings";
import type { asking, chooseServer, connection, openConnection, originOf, startElsewhere, trouble } from "./server";

export {};
