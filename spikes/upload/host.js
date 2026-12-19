async function* walk(entry) {
  if (entry.isFile) {
    yield await new Promise((resolve, reject) => entry.file(resolve, reject));
    return;
  }
  const reader = entry.createReader();
  for (;;) {
    const batch = await new Promise((resolve, reject) => reader.readEntries(resolve, reject));
    if (!batch.length) return;
    for (const child of batch) yield* walk(child);
  }
}

export function createHost(player) {
  const report = (message) => player.hostEvent("upload.status", message);
  let running = false;
  async function transfer(files) {
    if (running) return;
    running = true;
    const worker = new Worker("/upload-worker.js", { type: "module" });
    let count = 0;
    let bytes = 0;
    let last = 0;
    try {
      for await (const file of files) {
        await new Promise((resolve, reject) => {
          worker.onerror = (event) => reject(new Error(event.message));
          worker.onmessage = ({ data }) => {
            if (data.error) reject(new Error(data.error));
            else if (data.done) resolve();
            else if (performance.now() - last > 100) {
              report(`Sending ${count + 1} ${bytes + data.sent}`);
              last = performance.now();
            }
          };
          worker.postMessage({ file, index: count });
        });
        bytes += file.size;
        count++;
      }
      report(`Complete ${count} ${bytes}`);
    } catch (error) {
      report(String(error));
    } finally {
      worker.terminate();
      running = false;
    }
  }
  window.addEventListener("dragover", (event) => event.preventDefault());
  window.addEventListener("drop", (event) => {
    event.preventDefault();
    const entries = Array.from(event.dataTransfer.items, (item) => item.webkitGetAsEntry()).filter(Boolean);
    transfer((async function* () {
      for (const entry of entries) yield* walk(entry);
    })());
  });
  return {
    call(name, kind) {
      if (name !== "upload.pick") throw new Error("Unknown method");
      const input = document.createElement("input");
      input.type = "file";
      input.webkitdirectory = kind === "Folder";
      input.onchange = () => transfer(input.files);
      input.click();
      return null;
    },
  };
}
