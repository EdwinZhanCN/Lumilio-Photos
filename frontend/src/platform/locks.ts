// The cross-tab lock port (D10, contract 8): Web Locks through the web host,
// or one in-process queue where no host serves them (headless tests without
// handlers, native). A lock that cannot be taken must not cost the session.
import { host } from "nsh";
import { inProcessLock, type Lock } from "lumilio-api";

let hostServesLocks = true;

const hostLock: Lock = async (name, operation) => {
  let id: string;
  try {
    id = await host.call<string>("locks.acquire", name, { timeout: 0 });
  } catch {
    hostServesLocks = false;
    return inProcessLock(name, operation);
  }
  try {
    return await operation();
  } finally {
    await host.call("locks.release", id).catch(() => null);
  }
};

export const lock: Lock = (name, operation) =>
  host.available() && hostServesLocks ? hostLock(name, operation) : inProcessLock(name, operation);
