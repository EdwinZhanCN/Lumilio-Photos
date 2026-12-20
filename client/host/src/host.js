// The web host (D10): what the app reaches through src/platform ports. Built
// into client/host/host.js by scripts/build-host.mjs, which inlines the
// worker (`__WORKER_SOURCE__`). nsh copies host.js as it is and runs it on
// the page, and headless under `nsh test` too, where browser APIs are missing.
const CHUNK = 5 * 1024 * 1024; // web/'s fallback upload chunk size (S7)

// An app file's URL (`asset:/...`, from a `?url` import) as the site serves
// it. A packaged site names its files by digest (`assets/<path>.<digest>.<ext>`)
// and hands the player their map, so the player resolves them: its `asset`
// is how images, fonts and videos load (nsh-platform-web `Player.asset`,
// not documented for hosts; test:web's map test holds it). Without it, the
// path under the page's base, as the development server serves it.
let resolveAsset = (url) => new URL(url.replace(/^asset:\/+/, ""), document.baseURI).href;
const assetHref = (url) => (url.startsWith("asset:/") ? new URL(resolveAsset(url), location.href).href : new URL(url, location.href).href);

// The `lumilio.map` native component (src/platform/map.tsx): Leaflet runs in
// this page, not in a WebView's sandboxed frame, so its tile requests carry
// the page's Referer (OpenStreetMap blocks those without one). Its module
// (assets/map/lumilio-map.js, built from host/src/map.js and named by the
// `lib` prop) loads with the first map; props and commands wait for it.
let mapModule;
function mapComponent(ctx) {
  const element = document.createElement("div");
  const props = {};
  const commands = [];
  let map = null;
  let gone = false;
  const load = (lib) => {
    mapModule ??= import(assetHref(lib));
    mapModule.then(
      (module) => {
        if (gone || map) return;
        map = module.mount(element, ctx, props);
        for (const [name, args] of commands.splice(0)) map.command(name, args);
      },
      (error) => {
        mapModule = undefined;
        ctx.emit("error", { message: String(error?.message ?? error) });
      },
    );
  };
  return {
    element,
    setProp(name, value) {
      if (map) return map.setProp(name, value);
      props[name] = value;
      if (name === "lib" && value) load(value);
    },
    command(name, args) {
      if (map) map.command(name, args);
      else commands.push([name, args]);
    },
    destroy() {
      gone = true;
      map?.destroy();
    },
  };
}

export function createHost(player) {
  if (typeof player.asset === "function") resolveAsset = (url) => player.asset(url);
  player.registerComponent("lumilio.map", mapComponent);
  const locks = new Map();
  const files = new Map();
  // Multipart uploads in flight (upload.form), by uploadId, for upload.abort.
  const forms = new Map();
  const waiting = new Map();
  let next = 0;
  let worker;
  const id = () => String(++next);

  function getWorker() {
    if (worker) return worker;
    const url = URL.createObjectURL(new Blob([__WORKER_SOURCE__], { type: "text/javascript" }));
    worker = new Worker(url, { type: "module" });
    worker.onmessage = ({ data }) => {
      if (data.uploadId && data.progress !== undefined) {
        player.hostEvent("upload.progress", { uploadId: data.uploadId, sent: data.progress, total: data.total });
        return;
      }
      const key = data.requestId ?? data.uploadId;
      const pending = waiting.get(key);
      if (!pending) return;
      waiting.delete(key);
      if (data.error) pending.reject(new Error(data.error));
      else pending.resolve(data.digest ?? true);
    };
    return worker;
  }
  // The Studio export worker, started on the first export.
  let studioWorker;
  const studioRequests = new Map();
  function runStudio(url, options, transfer = []) {
    const requestId = id();
    const worker = getStudioWorker();
    return new Promise((resolve, reject) => {
      worker.postMessage({ ...options, requestId, url: new URL(url, location.href).href }, transfer);
      studioRequests.set(requestId, { resolve, reject });
    });
  }
  function getStudioWorker() {
    if (studioWorker) return studioWorker;
    const url = URL.createObjectURL(new Blob([__STUDIO_WORKER_SOURCE__], { type: "text/javascript" }));
    studioWorker = new Worker(url, { type: "module" });
    studioWorker.onmessage = ({ data }) => {
      const pending = studioRequests.get(data.requestId);
      if (!pending) return;
      studioRequests.delete(data.requestId);
      if (data.error) pending.reject(new Error(data.error));
      else pending.resolve(data.result);
    };
    return studioWorker;
  }
  const saveBlob = (blob, name) => {
    const blobUrl = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = blobUrl;
    link.download = name;
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(blobUrl), 60_000);
  };
  const logoCanvasCache = new Map();
  const sizeSvg = (svg, width, height) =>
    svg.replace(/<svg\b([^>]*)>/i, (_match, attrs) => {
      const hasViewBox = /viewBox\s*=/i.test(attrs);
      const widthAttr = /\bwidth\s*=\s*"([\d.]+)/i.exec(attrs);
      const heightAttr = /\bheight\s*=\s*"([\d.]+)/i.exec(attrs);
      const cleaned = attrs.replace(/\swidth\s*=\s*"[^"]*"/i, "").replace(/\sheight\s*=\s*"[^"]*"/i, "");
      const viewBox = !hasViewBox && widthAttr && heightAttr ? ` viewBox="0 0 ${widthAttr[1]} ${heightAttr[1]}"` : "";
      return `<svg${cleaned}${viewBox} width="${width}" height="${height}">`;
    });
  const decodeSvg = async (svg) => {
    const url = URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
    try {
      const image = new Image();
      image.decoding = "async";
      image.src = url;
      await image.decode();
      return image;
    } finally {
      URL.revokeObjectURL(url);
    }
  };
  const rasterizeOneLogo = async (logo) => {
    const height = 512;
    const width = Math.max(1, Math.round(height * (logo.aspect || 1)));
    try {
      const image = await decodeSvg(sizeSvg(logo.svg, width, height));
      const canvas = document.createElement("canvas");
      canvas.width = width;
      canvas.height = height;
      const ctx = canvas.getContext("2d");
      if (!ctx) return null;
      ctx.imageSmoothingQuality = "high";
      ctx.drawImage(image, 0, 0, width, height);
      if (logo.color) {
        ctx.globalCompositeOperation = "source-in";
        ctx.fillStyle = logo.color;
        ctx.fillRect(0, 0, width, height);
        ctx.globalCompositeOperation = "source-over";
      }
      return canvas;
    } catch {
      return null;
    }
  };
  const rasterizeLogos = async (logos) => {
    if (!Array.isArray(logos) || logos.length === 0) return {};
    const entries = await Promise.all(
      logos.map(async (logo) => {
        if (!logo?.key || !logo?.svg) return [null, null];
        let pending = logoCanvasCache.get(logo.key);
        if (!pending) {
          pending = rasterizeOneLogo(logo);
          logoCanvasCache.set(logo.key, pending);
        }
        const canvas = await pending;
        return [logo.key, canvas ? await createImageBitmap(canvas) : null];
      }),
    );
    const out = {};
    for (const [key, bitmap] of entries) if (key && bitmap) out[key] = bitmap;
    return out;
  };
  const ask = (key, message) =>
    new Promise((resolve, reject) => {
      waiting.set(key, { resolve, reject });
      getWorker().postMessage(message);
    });

  const describe = (file, path) => {
    const fileId = id();
    files.set(fileId, file);
    return { id: fileId, name: file.name, path: path || file.webkitRelativePath || file.name, size: file.size, type: file.type };
  };

  async function* walk(entry) {
    if (entry.isFile) {
      yield [await new Promise((resolve, reject) => entry.file(resolve, reject)), entry.fullPath.replace(/^\//, "")];
      return;
    }
    const reader = entry.createReader();
    for (;;) {
      const batch = await new Promise((resolve, reject) => reader.readEntries(resolve, reject));
      if (!batch.length) return;
      for (const child of batch) yield* walk(child);
    }
  }

  if (typeof window !== "undefined") {
    window.addEventListener("dragover", (event) => event.preventDefault());
    window.addEventListener("drop", async (event) => {
      event.preventDefault();
      const entries = Array.from(event.dataTransfer?.items ?? [], (item) => item.webkitGetAsEntry?.()).filter(Boolean);
      const dropped = [];
      for (const entry of entries) for await (const [file, path] of walk(entry)) dropped.push(describe(file, path));
      if (dropped.length) player.hostEvent("files.dropped", { files: dropped });
    });
  }

  const functions = {
    "location.availability": () => (!globalThis.isSecureContext ? "insecure" : navigator.geolocation ? "available" : "unsupported"),
    "location.current": () =>
      new Promise((resolve, reject) => {
        navigator.geolocation.getCurrentPosition(
          ({ coords }) => resolve({ lat: coords.latitude, lon: coords.longitude }),
          () => reject(new Error("Location unavailable")),
          { enableHighAccuracy: false, maximumAge: 30000, timeout: 10000 },
        );
      }),
    "keyboard.apple": () => /Mac|iPhone|iPad|iPod/.test(navigator.platform),
    "locks.acquire": (name) =>
      new Promise((granted, failed) => {
        const lockId = id();
        navigator.locks
          .request(
            String(name),
            { mode: "exclusive" },
            () =>
              new Promise((release) => {
                locks.set(lockId, release);
                granted(lockId);
              }),
          )
          .catch(failed);
      }),
    "locks.release": (lockId) => {
      locks.get(String(lockId))?.();
      locks.delete(String(lockId));
      return null;
    },
    // Runs from the app's press handler, so the browser sees user activation (S6).
    "files.pick": ({ kind = "files", accept = "" } = {}) =>
      new Promise((resolve) => {
        const input = document.createElement("input");
        input.type = "file";
        input.multiple = true;
        if (kind === "folder") input.webkitdirectory = true;
        if (accept) input.accept = accept;
        input.addEventListener("change", () => resolve({ files: Array.from(input.files ?? [], (file) => describe(file)) }));
        input.addEventListener("cancel", () => resolve({ files: [] }));
        input.click();
      }),
    "files.release": ({ ids = [] } = {}) => {
      for (const fileId of ids) files.delete(String(fileId));
      return null;
    },
    "files.hash": ({ id: fileId }) => {
      const file = files.get(String(fileId));
      if (!file) throw new Error("unknown file");
      const requestId = "h" + id();
      return ask(requestId, { type: "hash", requestId, file, chunkSize: CHUNK });
    },
    // Resolves when the last chunk is accepted; the app names the upload so it
    // can follow `upload.progress` events and abort it meanwhile.
    "upload.send": ({ uploadId, id: fileId, url, headers, method, chunkSize }) => {
      const file = files.get(String(fileId));
      if (!file) throw new Error("unknown file");
      return ask(String(uploadId), { type: "upload", uploadId: String(uploadId), file, url: new URL(url, location.href).href, headers, method, chunkSize: chunkSize || CHUNK });
    },
    "upload.abort": ({ uploadId }) => {
      worker?.postMessage({ type: "abort", uploadId });
      forms.get(String(uploadId))?.abort();
      return null;
    },
    // The Server's multipart upload (web/'s batchUploadFiles): text fields,
    // then each part a picked file or a byte range of one (a chunk). Progress
    // goes out as upload.progress; resolves with the status and JSON body.
    "upload.form": ({ uploadId, url, headers = {}, fields = {}, parts = [] }) =>
      new Promise((resolve, reject) => {
        const form = new FormData();
        for (const [name, value] of Object.entries(fields)) form.append(name, String(value));
        for (const part of parts) {
          const file = files.get(String(part.id));
          if (!file) return reject(new Error("unknown file"));
          const body = part.start !== undefined ? file.slice(part.start, part.end) : file;
          form.append(part.name, body, part.filename || file.name);
        }
        const xhr = new XMLHttpRequest();
        forms.set(String(uploadId), xhr);
        xhr.open("POST", new URL(url, location.href).href);
        xhr.withCredentials = true;
        for (const [key, value] of Object.entries(headers)) xhr.setRequestHeader(key, value);
        xhr.upload.onprogress = (event) => {
          if (event.lengthComputable) player.hostEvent("upload.progress", { uploadId: String(uploadId), sent: event.loaded, total: event.total });
        };
        const done = () => forms.delete(String(uploadId));
        xhr.onload = () => {
          done();
          let body = null;
          try {
            body = JSON.parse(xhr.responseText);
          } catch {}
          resolve({ status: xhr.status, body });
        };
        xhr.onerror = () => {
          done();
          reject(new Error("network request failed"));
        };
        xhr.onabort = () => {
          done();
          reject(new Error("aborted"));
        };
        xhr.send(form);
      }),
    "download.text": ({ text, filename }) => {
      const link = document.createElement("a");
      const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
      try {
        link.href = url;
        link.download = filename;
        link.click();
      } finally {
        URL.revokeObjectURL(url);
      }
      return null;
    },
    "download.url": ({ url, filename }) => {
      const link = document.createElement("a");
      link.href = new URL(url, location.href).href;
      link.download = filename || "";
      link.rel = "noopener";
      document.body.append(link);
      link.click();
      link.remove();
      return null;
    },
    // A download the Server answers to a request with a body (web/'s bulk
    // archive): fetched with the app's headers, saved under the response's
    // file name (Content-Disposition), else `filename`.
    "download.fetch": async ({ url, method = "POST", headers = {}, body, filename, useFilename = false }) => {
      const response = await fetch(new URL(url, location.href).href, { method, headers, body, credentials: "include" });
      if (!response.ok) throw new Error(`download failed: ${response.status}`);
      const disposition = response.headers.get("content-disposition") ?? "";
      const utf8 = /filename\*=UTF-8''([^;]+)/i.exec(disposition);
      const plain = /filename="?([^"]+)"?/i.exec(disposition);
      const name = (useFilename && filename) || (utf8 ? decodeURIComponent(utf8[1]) : plain?.[1]) || filename || "download";
      const blobUrl = URL.createObjectURL(await response.blob());
      const link = document.createElement("a");
      link.href = blobUrl;
      link.download = name;
      document.body.append(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(blobUrl), 60_000);
      return name;
    },
    "studio.sample": ({ url, ...options }) => runStudio(url, { ...options, maxEdge: 960 }),
    // Studio's export: the original developed in the export worker, then saved.
    "studio.export": async ({ url, headers = {}, filename = "export.jpg", logos = [], ...options }) => {
      const logoBitmaps = await rasterizeLogos(logos);
      const fonts = (options.fonts ?? []).map((face) => ({ ...face, url: assetHref(face.url) }));
      const blob = await runStudio(url, { ...options, fonts, logoBitmaps }, Object.values(logoBitmaps));
      saveBlob(blob, filename);
      return { name: filename, size: blob.size };
    },
    // Reloads the whole page (not only the app's realm): web/'s reload after a
    // database restore, whose every cached fact changed.
    "page.reload": () => {
      setTimeout(() => location.reload(), 0);
      return null;
    },
    // WebAuthn JSON in and out (the Server's options and responses are JSON).
    "webauthn.create": async ({ publicKey }) => (await navigator.credentials.create({ publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(publicKey) })).toJSON(),
    "webauthn.get": async ({ publicKey, mediation }) => (await navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(publicKey), mediation })).toJSON(),
  };

  return {
    call(name, data) {
      const fn = functions[name];
      if (!fn) throw new Error(`no host function ${name}`);
      return fn(data);
    },
  };
}
