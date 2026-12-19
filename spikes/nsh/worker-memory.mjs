// Runtime.getHeapUsage on the page excludes the dedicated worker isolate.
// Attach only to this browser's upload worker, and detach on its termination.
export async function observeWorker(browser) {
  const root = await browser.newBrowserCDPSession();
  let request = 0;
  let target;
  let sessionId;
  const pending = new Map();
  root.on("Target.receivedMessageFromTarget", (event) => {
    if (event.sessionId !== sessionId) return;
    const response = JSON.parse(event.message);
    pending.get(response.id)?.(response.result);
  });
  root.on("Target.detachedFromTarget", (event) => {
    if (event.sessionId !== sessionId) return;
    sessionId = undefined;
    target = undefined;
    for (const resolve of pending.values()) resolve(undefined);
  });
  return async () => {
    if (!sessionId) {
      const { targetInfos } = await root.send("Target.getTargets");
      target = targetInfos.find((item) => item.type === "worker" && item.url.endsWith("/upload-worker.js"));
      if (!target) return;
      try {
        ({ sessionId } = await root.send("Target.attachToTarget", { targetId: target.targetId }));
      } catch {
        return;
      }
    }
    const id = ++request;
    let timer;
    try {
      const result = new Promise((resolve) => {
        pending.set(id, resolve);
        timer = setTimeout(() => resolve(undefined), 1000);
      });
      await root.send("Target.sendMessageToTarget", {
        sessionId,
        message: JSON.stringify({ id, method: "Runtime.getHeapUsage" }),
      });
      return await result;
    } catch {
      return;
    } finally {
      clearTimeout(timer);
      pending.delete(id);
    }
  };
}
