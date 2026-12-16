import { launch } from "../server.mjs";
import { startModelFixtures } from "../fixtures.mjs";

export default async function setup() {
  // PROBE_ML=1: the E2E stack's Agent model and Lumen fixtures run beside the Server.
  const models = process.env.PROBE_ML ? await startModelFixtures() : null;
  const server = await launch(process.env.PROBE_BUNDLE ?? "../shell/.nsh/out/Shell", { lumen: models?.lumen ?? null });
  process.env.PROBE_USERNAME = "probe-admin";
  // The Server's container, for specs that check files (`podman exec`).
  process.env.PROBE_CONTAINER = server.name;
  process.env.PROBE_SERVER_LOG = server.logPath;
  process.env.PROBE_RUN_ARGS = JSON.stringify(server.runArgs);
  process.env.PROBE_IMAGE = server.runArgs[server.runArgs.indexOf("server") - 1];
  process.env.PROBE_PASSWORD = "Lumilio-E2E-2026!";
  // The frozen specs' bootstrap admin is the probe's.
  process.env.LUMILIO_E2E_USERNAME = process.env.PROBE_USERNAME;
  process.env.LUMILIO_E2E_PASSWORD = process.env.PROBE_PASSWORD;
  // PROBE_FRESH=1 leaves the instance uninitialized for first-run specs.
  if (!process.env.PROBE_FRESH) await server.bootstrap(process.env.PROBE_USERNAME, process.env.PROBE_PASSWORD);
  // localhost, as the E2E stack: an IP address is no WebAuthn RP ID, so the
  // Server reports passkeys unavailable there.
  process.env.LUMILIO_E2E_BASE_URL = server.origin.replace("127.0.0.1", "localhost");
  if (models && !process.env.PROBE_FRESH) {
    // web/e2e/support/seed.ts's settings: the keyless Agent model and the ML surface.
    const { token } = await server.api("/api/v1/auth/login", { method: "POST", body: JSON.stringify({ username: process.env.PROBE_USERNAME, password: process.env.PROBE_PASSWORD }) });
    await server.api("/api/v1/settings/system", {
      method: "PATCH",
      body: JSON.stringify({
        llm: { agent_enabled: true, provider: "ollama", model_name: "lumilio-agent-e2e-v1", base_url: models.ollama },
        ml: { semantic_enabled: true, bioclip_enabled: false, ocr_enabled: false, face_enabled: false, video_semantic_enabled: true, video_max_frames: 8, video_long_threshold_seconds: 300, video_scene_threshold: 0.4 },
      }),
    }, token);
    process.env.LUMILIO_E2E_AGENT_MODEL_METRICS_URL = `${models.ollama}/metrics`;
    process.env.LUMILIO_E2E_LUMEN_METRICS_URL = models.lumenMetrics;
  }
  return async () => {
    await server.dispose();
    models?.stop();
  };
}
