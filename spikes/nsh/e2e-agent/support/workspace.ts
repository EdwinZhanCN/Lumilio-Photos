// The probe's stand-in for web/e2e/support/workspace.ts's provisionWorkspace:
// one admin user and Repository per attempt index, through the same APIs,
// with a generated JPEG as the upload source (the probe has no pinned assets).
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { api } from "./api";

export type Workspace = {
  username: string;
  password: string;
  token: string;
  repositoryId: string;
  repositoryName: string;
  uploadSource: string;
};

const password = () => process.env.LUMILIO_E2E_PASSWORD!;

function uploadSource(): string {
  const dir = join(tmpdir(), "lumilio-probe-agent");
  mkdirSync(dir, { recursive: true });
  const path = join(dir, "upload.jpg");
  if (!existsSync(path)) execFileSync("ffmpeg", ["-loglevel", "error", "-y", "-f", "lavfi", "-i", "color=c=0x335577:s=320x240", "-frames:v", "1", path]);
  return path;
}

export async function provisionWorkspace(index: number): Promise<Workspace> {
  const admin = await api<{ token: string }>("/api/v1/auth/login", { method: "POST", body: JSON.stringify({ username: process.env.LUMILIO_E2E_USERNAME, password: password() }) });
  const username = `e2e-a${index}`;
  await api("/api/v1/auth/register/start", { method: "POST", body: JSON.stringify({ username, password: password() }) }).catch((error: Error) => {
    if (!error.message.includes("409")) throw error;
  });
  const { users } = await api<{ users: { user_id: number; username: string }[] }>("/api/v1/users", { token: admin.token });
  const user = users.find((candidate) => candidate.username === username);
  if (!user) throw new Error(`attempt user ${username} was not created`);
  await api(`/api/v1/users/${user.user_id}`, { method: "PATCH", token: admin.token, body: JSON.stringify({ role: "admin" }) });
  const { token } = await api<{ token: string }>("/api/v1/auth/login", { method: "POST", body: JSON.stringify({ username, password: password() }) });
  const name = `E2E Attempt ${index}`;
  const { repository } = await api<{ repository: { id: string; name?: string } }>("/api/v1/storage/repositories", {
    method: "POST",
    token,
    body: JSON.stringify({ name, directory_name: name, storage_strategy: "flat" }),
  });
  return { username, password: password(), token, repositoryId: repository.id, repositoryName: repository.name ?? name, uploadSource: uploadSource() };
}
