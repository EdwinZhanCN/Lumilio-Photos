// The probe's stand-in for web/e2e/support/workspace.ts's placeScanFixture:
// the fixture JPEG goes into the Repository's folder with `podman cp`,
// backdated past the scan's settle window, with a comment making its content
// unique to the attempt.
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { loadBootstrapTOTP, nextTOTPCode, totpCode } from "./totp";

export function placeScanFixture(repository: { path: string }, source: string, scanFilename: string) {
  const original = readFileSync(source);
  const comment = Buffer.from(scanFilename, "utf8");
  const marker = Buffer.alloc(4);
  marker.writeUInt16BE(0xfffe, 0);
  marker.writeUInt16BE(comment.length + 2, 2);
  const temporary = mkdtempSync(join(tmpdir(), "lumilio-scan-attempt-"));
  const attempt = join(temporary, scanFilename);
  try {
    writeFileSync(attempt, Buffer.concat([original.subarray(0, 2), marker, comment, original.subarray(2)]));
    const settled = new Date(Date.now() - 60_000);
    utimesSync(attempt, settled, settled);
    execFileSync("podman", ["cp", attempt, `${process.env.PROBE_CONTAINER}:${repository.path}/${scanFilename}`]);
  } finally {
    rmSync(temporary, { recursive: true, force: true });
  }
}

/**
 * web/'s bootstrapSession on the probe: the bootstrap admin signs in, with the
 * TOTP code from the secret the first-run ceremony saved when there is one.
 */
export async function bootstrapSession(): Promise<{ token: string }> {
  const origin = process.env.LUMILIO_E2E_BASE_URL!;
  const username = process.env.LUMILIO_E2E_USERNAME!;
  const password = process.env.LUMILIO_E2E_PASSWORD!;
  const post = async (path: string, body: unknown) => {
    const response = await fetch(`${origin}${path}`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) });
    if (!response.ok) throw new Error(`${path}: ${response.status} ${await response.text()}`);
    return response.json() as Promise<{ token?: string; requires_mfa?: boolean; mfa_token?: string }>;
  };
  const saved = loadBootstrapTOTP();
  let previous = "";
  for (let attempt = 0; attempt < 3; attempt++) {
    const login = await post("/api/v1/auth/login", { username, password });
    if (login.token && !login.requires_mfa) return { token: login.token };
    if (!saved || !login.mfa_token) throw new Error("the bootstrap admin needs a TOTP secret");
    // A code is spent once (the ceremony's enable spent the current one):
    // like web/'s helper, wait for the next window on a rejection.
    const code = previous ? await nextTOTPCode(saved.secret, previous) : totpCode(saved.secret);
    previous = code;
    try {
      const verified = await post("/api/v1/auth/mfa/verify", { mfa_token: login.mfa_token, code, method: "totp" });
      if (verified.token) return { token: verified.token };
    } catch (error) {
      if (!String(error).includes("mfa-invalid")) throw error;
    }
  }
  throw new Error("TOTP verification returned no session");
}
