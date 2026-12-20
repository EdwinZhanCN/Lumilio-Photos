// The map on the web: web/'s MapComponent (Leaflet, Supercluster, photograph
// markers, the region's tiles) without React, as the `lumilio.map` native
// component the web host registers (host.js, plan D10). It runs in the
// player's own page, never in a WebView: a WebView's `html` is a sandboxed
// srcdoc frame with an opaque origin, which sends no Referer, and
// OpenStreetMap answers such tile requests with its "Access blocked" picture.
//
// scripts/gen-map-lib.mjs wraps this file with Leaflet 1.9.4, its CSS and
// Supercluster 8 (the frozen web/'s installed copies) into
// assets/map/lumilio-map.js. The app ships that file with a `?url` import and
// names it in the `lib` prop; the host imports it when the first map is made.
//
// Props (JSON, src/platform/map.tsx): photos, view, center, single, selectable,
// selection, bounds, region, dark, palette, labels, zoomControl, rounded.
// Events: ready, viewport, select, open. Commands: zoomBy, fitBounds, setView.
// Positions cross the boundary in WGS-84; with the china region the map draws
// in GCJ-02 (Gaode's tiles) and converts both ways, as web/ does.

const TILES = {
  china: {
    url: "https://webrd0{s}.is.autonavi.com/appmaptile?lang=zh_cn&size=1&scale=1&style=8&x={x}&y={y}&z={z}",
    attribution: '&copy; <a href="https://ditu.amap.com/">高德地图</a>',
    subdomains: ["1", "2", "3", "4"],
    maxZoom: 18,
  },
  // OpenStreetMap's own address (its a/b/c subdomains are retired).
  other: {
    url: "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
    attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
    subdomains: [],
    maxZoom: 19,
  },
};

// web/'s lib/geo/coordinateConversion: WGS-84 <-> GCJ-02 (Gaode).
const A = 6378245.0;
const EE = 0.0066934216229659;
const outOfChina = (lng, lat) => lng < 72.004 || lng > 137.8347 || lat < 0.8293 || lat > 55.8271;
function transformLat(x, y) {
  let r = -100 + 2 * x + 3 * y + 0.2 * y * y + 0.1 * x * y + 0.2 * Math.sqrt(Math.abs(x));
  r += ((20 * Math.sin(6 * x * Math.PI) + 20 * Math.sin(2 * x * Math.PI)) * 2) / 3;
  r += ((20 * Math.sin(y * Math.PI) + 40 * Math.sin((y / 3) * Math.PI)) * 2) / 3;
  r += ((160 * Math.sin((y / 12) * Math.PI) + 320 * Math.sin((y * Math.PI) / 30)) * 2) / 3;
  return r;
}
function transformLng(x, y) {
  let r = 300 + x + 2 * y + 0.1 * x * x + 0.1 * x * y + 0.1 * Math.sqrt(Math.abs(x));
  r += ((20 * Math.sin(6 * x * Math.PI) + 20 * Math.sin(2 * x * Math.PI)) * 2) / 3;
  r += ((20 * Math.sin(x * Math.PI) + 40 * Math.sin((x / 3) * Math.PI)) * 2) / 3;
  r += ((150 * Math.sin((x / 12) * Math.PI) + 300 * Math.sin((x / 30) * Math.PI)) * 2) / 3;
  return r;
}
function toGcj(lat, lng) {
  if (outOfChina(lng, lat)) return [lat, lng];
  let dLat = transformLat(lng - 105, lat - 35);
  let dLng = transformLng(lng - 105, lat - 35);
  const rad = (lat / 180) * Math.PI;
  const magic = 1 - EE * Math.sin(rad) * Math.sin(rad);
  const sqrt = Math.sqrt(magic);
  dLat = (dLat * 180) / (((A * (1 - EE)) / (magic * sqrt)) * Math.PI);
  dLng = (dLng * 180) / ((A / sqrt) * Math.cos(rad) * Math.PI);
  return [lat + dLat, lng + dLng];
}
function fromGcj(lat, lng) {
  if (outOfChina(lng, lat)) return [lat, lng];
  const [gLat, gLng] = toGcj(lat, lng);
  return [lat - (gLat - lat), lng - (gLng - lng)];
}

const escapeHtml = (value) => String(value).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

// web/'s mapStyles, scoped to the component's element; the colors are the
// app's theme tokens, set as custom properties from the `palette` prop.
const MAP_CSS = `
.lm-map { position: absolute; inset: 0; }
.lm-map .leaflet-container { width: 100%; height: 100%; background: var(--lm-bg-sunken); font-family: Inter, ui-sans-serif, system-ui, sans-serif; outline: none; border-radius: var(--lm-radius, 0); }
.lm-map .leaflet-tile-pane { filter: grayscale(0.85) contrast(0.95); }
.lm-map.lm-dark .leaflet-tile-pane { filter: invert(1) grayscale(1) brightness(0.72) contrast(0.9); }
.lm-map .leaflet-bar { border: 1px solid var(--lm-border-strong); border-radius: 6px; box-shadow: none; overflow: hidden; }
.lm-map .leaflet-bar a { background: var(--lm-bg-raised); border-bottom: 1px solid var(--lm-border); color: var(--lm-fg); width: 28px; height: 28px; line-height: 28px; }
.lm-map .leaflet-bar a:last-child { border-bottom: 0; }
.lm-map .leaflet-bar a:hover { background: var(--lm-bg-sunken); color: var(--lm-fg); }
.lm-map .leaflet-bar a.leaflet-disabled { color: var(--lm-fg-faint); background: var(--lm-bg-raised); }
.lm-map .leaflet-control-attribution { background: color-mix(in oklch, var(--lm-bg) 88%, transparent); color: var(--lm-fg-subtle); font-size: 11px; line-height: 16px; padding: 0 6px; }
.lm-map .leaflet-control-attribution a { color: var(--lm-fg-muted); }
.lm-map .leaflet-bounds { stroke: var(--lm-accent); stroke-width: 1.5; fill: var(--lm-accent); fill-opacity: 0.08; }
.lm-map .lm-marker-container { background: none; border: 0; }
.lm-map .lm-marker { position: relative; cursor: pointer; }
.lm-map .lm-marker-image { width: 100%; height: 100%; overflow: hidden; box-sizing: border-box; border: 2px solid var(--lm-bg); border-radius: 4px; background: var(--lm-bg-sunken); outline: 1px solid var(--lm-border-strong); }
.lm-map .lm-marker-image img { display: block; width: 100%; height: 100%; object-fit: cover; }
.lm-map .lm-marker-selected .lm-marker-image, .lm-map .leaflet-marker-icon:focus-visible .lm-marker-image { outline: 2px solid var(--lm-accent); outline-offset: 1px; }
.lm-map .leaflet-marker-icon:focus-visible { outline: none; }
.lm-map .lm-marker-count { position: absolute; top: -6px; right: -6px; min-width: 20px; height: 20px; padding: 0 4px; box-sizing: border-box; border: 1px solid var(--lm-border-strong); border-radius: 4px; background: var(--lm-bg-raised); color: var(--lm-fg); font-size: 11px; font-weight: 500; line-height: 18px; text-align: center; font-variant-numeric: tabular-nums; }
.lm-map .lm-sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
`;

const PALETTE = ["bg", "bgRaised", "bgSunken", "border", "borderStrong", "fg", "fgMuted", "fgSubtle", "fgFaint", "accent"];
const cssName = (key) => `--lm-${key.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`)}`;

/** Makes `mount(element, ctx, props)` with the bundled libraries. */
export function createMount({ L, Supercluster, css }) {
  let styled = false;
  function style() {
    if (styled) return;
    styled = true;
    const sheet = document.createElement("style");
    sheet.textContent = css + MAP_CSS;
    document.head.append(sheet);
  }

  /**
   * Draws a map in `element`, starting from `initial` props; returns the
   * component's `setProp`, `command` and `destroy`.
   */
  return function mount(element, ctx, initial) {
    style();
    const props = {
      photos: [],
      view: null,
      center: null,
      single: false,
      selectable: false,
      selection: null,
      bounds: null,
      region: "other",
      dark: false,
      palette: null,
      labels: null,
      zoomControl: false,
      rounded: false,
      ...initial,
    };
    element.classList.add("lm-map");
    let map = null;
    let inner = null;
    let markers = null;
    let rectangle = null;
    let index = null;
    let byId = new Map();
    let config = TILES.other;
    let lastViewport = null;
    // Fit the first photographs once, unless the app gave a view or the
    // person moved the map first (web/'s MapAutoFitBounds, without fighting).
    let fitted = false;
    let moved = false;

    const china = () => props.region === "china";
    const toMap = (lat, lng) => (china() ? toGcj(lat, lng) : [lat, lng]);
    const fromMap = (lat, lng) => (china() ? fromGcj(lat, lng) : [lat, lng]);
    const label = (count) => {
      const labels = props.labels ?? {};
      const text = count === 1 ? (labels.one ?? "1") : (labels.other ?? "{count}");
      return text.replace("{count}", count.toLocaleString());
    };

    function paint() {
      element.classList.toggle("lm-dark", !!props.dark);
      element.style.setProperty("--lm-radius", props.rounded ? "6px" : "0");
      for (const key of PALETTE) {
        const value = props.palette?.[key];
        if (value) element.style.setProperty(cssName(key), value);
        else element.style.removeProperty(cssName(key));
      }
    }

    function icon({ thumb, count, text, selected, size }) {
      return L.divIcon({
        html:
          `<div class="lm-marker${selected ? " lm-marker-selected" : ""}" style="width:${size}px;height:${size}px">` +
          `<div class="lm-marker-image">${thumb ? `<img src="${escapeHtml(thumb)}" alt="" draggable="false">` : ""}</div>` +
          (count !== undefined ? `<span class="lm-marker-count" aria-hidden="true">${count.toLocaleString()}</span>` : "") +
          `<span class="lm-sr">${escapeHtml(text)}</span></div>`,
        className: "lm-marker-container",
        iconSize: [size, size],
        iconAnchor: [size / 2, size / 2],
      });
    }

    /** web/'s isSelectedPosition: the selection sits within a few pixels and counts as many. */
    function selectedAt(position, count) {
      const selection = props.selection;
      if (!map || !selection || selection.ids.length !== count) return false;
      const at = map.latLngToContainerPoint(toMap(selection.lat, selection.lng));
      return at.distanceTo(map.latLngToContainerPoint(position)) < 8;
    }

    /** web/'s buildSelection, reported in WGS-84: the photographs' box and the marker's position. */
    function select(ids, position) {
      let south = Infinity;
      let north = -Infinity;
      let west = Infinity;
      let east = -Infinity;
      for (const id of ids) {
        const photo = byId.get(id);
        if (!photo) continue;
        south = Math.min(south, photo.lat);
        north = Math.max(north, photo.lat);
        west = Math.min(west, photo.lng);
        east = Math.max(east, photo.lng);
      }
      const [lat, lng] = fromMap(position[0], position[1]);
      ctx.emit("select", { ids, south, west, north, east, lat, lng });
    }

    function activate(photo, position) {
      if (props.selectable) select([photo.id], position);
      else ctx.emit("open", { id: photo.id });
    }

    function index_() {
      byId = new Map(props.photos.map((photo) => [photo.id, photo]));
      index = new Supercluster({ radius: 64, minPoints: 2, minZoom: 0, maxZoom: Math.max(0, config.maxZoom - 1) });
      index.load(
        props.photos.map((photo) => {
          const [lat, lng] = toMap(photo.lat, photo.lng);
          return { type: "Feature", geometry: { type: "Point", coordinates: [lng, lat] }, properties: { id: photo.id } };
        }),
      );
    }

    function render() {
      if (!map) return;
      markers.clearLayers();
      if (props.single) {
        for (const photo of props.photos) {
          const position = toMap(photo.lat, photo.lng);
          L.marker(position, { icon: icon({ thumb: photo.thumb, text: photo.title || label(1), selected: selectedAt(position, 1), size: 48 }) })
            .on("click", () => activate(photo, position))
            .addTo(markers);
        }
        return;
      }
      if (!index || !props.photos.length) return;
      const b = map.getBounds();
      for (const feature of index.getClusters([b.getWest(), b.getSouth(), b.getEast(), b.getNorth()], Math.floor(map.getZoom()))) {
        const [lng, lat] = feature.geometry.coordinates;
        const position = [lat, lng];
        if (feature.properties.cluster) {
          const id = feature.properties.cluster_id;
          const count = feature.properties.point_count;
          const leaf = index.getLeaves(id, 1)[0];
          const thumb = leaf ? byId.get(leaf.properties.id)?.thumb : undefined;
          L.marker(position, { icon: icon({ thumb, count, text: label(count), selected: selectedAt(position, count), size: count < 100 ? 44 : 52 }) })
            .on("click", () => {
              // Without selection a cluster zooms into itself (web/).
              if (!props.selectable) {
                map.flyTo(position, Math.min(index.getClusterExpansionZoom(id), config.maxZoom), { duration: 0.35 });
                return;
              }
              select(
                index.getLeaves(id, Infinity).map((leafPoint) => leafPoint.properties.id),
                position,
              );
            })
            .addTo(markers);
        } else {
          const photo = byId.get(feature.properties.id);
          if (!photo) continue;
          L.marker(position, { icon: icon({ thumb: photo.thumb, text: photo.title || label(1), selected: selectedAt(position, 1), size: 40 }) })
            .on("click", () => activate(photo, position))
            .addTo(markers);
        }
      }
    }

    function drawBounds() {
      rectangle?.remove();
      rectangle = null;
      const box = props.bounds;
      if (!map || !box) return;
      rectangle = L.rectangle([toMap(box.south, box.west), toMap(box.north, box.east)], { className: "leaflet-bounds", interactive: false }).addTo(map);
    }

    function viewport() {
      if (!map) return;
      const b = map.getBounds();
      const [south, west] = fromMap(b.getSouth(), b.getWest());
      const [north, east] = fromMap(b.getNorth(), b.getEast());
      const [lat, lng] = fromMap(map.getCenter().lat, map.getCenter().lng);
      const next = { west, south, east, north, lat, lng, zoom: map.getZoom() };
      const same = lastViewport && lastViewport.zoom === next.zoom && ["west", "south", "east", "north"].every((key) => Math.abs(lastViewport[key] - next[key]) < 1e-6);
      if (same) return;
      lastViewport = next;
      ctx.emit("viewport", next);
    }

    function fitPhotos() {
      if (fitted || moved || props.single || props.view || props.photos.length < 2) return;
      fitted = true;
      map.fitBounds(L.latLngBounds(props.photos.map((photo) => toMap(photo.lat, photo.lng))), { padding: [20, 20] });
    }

    function start() {
      if (map) {
        // Leaflet finishes a zoom from a timer that reads removed panes.
        map._animatingZoom = false;
        map.remove();
        inner.remove();
      }
      config = TILES[props.region] ?? TILES.other;
      inner = document.createElement("div");
      inner.style.cssText = "position:absolute;inset:0";
      element.append(inner);
      map = L.map(inner, { zoomControl: !!props.zoomControl, worldCopyJump: true });
      L.tileLayer(config.url, { attribution: config.attribution, subdomains: config.subdomains, maxZoom: config.maxZoom }).addTo(map);
      markers = L.layerGroup().addTo(map);
      lastViewport = null;
      index_();
      const first = props.photos[0];
      const box = props.bounds;
      if (props.single && first) map.setView(toMap(first.lat, first.lng), 15);
      else if (props.view) map.setView(toMap(props.view.lat, props.view.lng), props.view.zoom ?? 10);
      // A centre to start from (the first named place), which the first
      // photographs may still be fitted over, as web/'s initialCenter.
      else if (props.center) map.setView(toMap(props.center.lat, props.center.lng), props.center.zoom ?? 10);
      else if (box) map.fitBounds([toMap(box.south, box.west), toMap(box.north, box.east)]);
      else if (props.photos.length === 1) map.setView(toMap(first.lat, first.lng), 10);
      else map.setView(china() ? [39.9042, 116.4074] : [51.505, -0.09], 10);
      fitPhotos();
      drawBounds();
      map.on("dragstart", () => {
        moved = true;
      });
      map.on("click", () => {
        if (props.selectable && props.selection) ctx.emit("select", null);
      });
      map.on("moveend zoomend resize", () => {
        render();
        viewport();
      });
      render();
      viewport();
      ctx.emit("ready", { region: props.region });
    }

    // Leaflet measures its box: follow the element's size as nsh lays it out.
    const observer = new ResizeObserver(() => {
      if (!map) {
        if (element.clientWidth > 0 && element.clientHeight > 0) start();
        return;
      }
      map.invalidateSize();
    });
    observer.observe(element);
    paint();

    return {
      setProp(name, value) {
        props[name] = value ?? (name === "photos" ? [] : null);
        if (name === "palette" || name === "dark" || name === "rounded") return paint();
        if (!map) return;
        if (name === "region" || name === "zoomControl") return start();
        if (name === "photos") {
          index_();
          // One photograph's map (the viewer's) follows it to the next one.
          const first = props.photos[0];
          if (props.single && first) map.setView(toMap(first.lat, first.lng), map.getZoom());
          fitPhotos();
          return render();
        }
        if (name === "selection" || name === "labels" || name === "single" || name === "selectable") return render();
        if (name === "bounds") return drawBounds();
        // `view` and `center` are where the map starts; afterwards `setView` moves it.
      },
      command(name, args = {}) {
        if (!map) return;
        if (name === "zoomBy") {
          moved = true;
          map.setZoom(map.getZoom() + (args.delta ?? 1));
        } else if (name === "fitBounds") {
          moved = true;
          map.fitBounds([toMap(args.south, args.west), toMap(args.north, args.east)], { padding: [48, 48], maxZoom: args.maxZoom ?? 17 });
        } else if (name === "setView") {
          moved = true;
          map.setView(toMap(args.lat, args.lng), args.zoom ?? map.getZoom());
        }
      },
      destroy() {
        observer.disconnect();
        if (map) {
          map._animatingZoom = false;
          map.remove();
        }
        map = null;
      },
    };
  };
}
