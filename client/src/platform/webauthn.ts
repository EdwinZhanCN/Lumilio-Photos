// The passkey ceremony (D10, S6): the Server's WebAuthn options in, the
// credential's JSON out. Call from a press handler: user activation survives
// the host crossing (S6). Native passkeys come with the native targets.
import { host, platform } from "nsh";

type Json = Record<string, unknown>;

export function passkeysAvailable(): boolean {
  return platform.os === "web";
}

export function createCredential(publicKey: Json): Promise<Json> {
  return host.call<Json>("webauthn.create", { publicKey }, { timeout: 0 });
}

export function getAssertion(publicKey: Json, mediation?: "conditional" | "optional"): Promise<Json> {
  return host.call<Json>("webauthn.get", { publicKey, mediation }, { timeout: 0 });
}
