import { imageFor } from "./imageCache";
import type { MapRenderer, MapScene, SceneTile } from "./scene";

const LABEL_FONT = '500 11px Inter, system-ui, "PingFang SC", "Microsoft YaHei", sans-serif';

/**
 * Paints a scene with the Canvas 2D API. Colours that come from the design
 * tokens (the accent, `on-media`) are read from the canvas's own computed
 * style, so the drawing follows the theme and no colour is written here.
 *
 * A WebGL renderer implements the same `MapRenderer` and replaces this one;
 * it waits for the Server's thumbnail atlases (see the backend backlog).
 */
export function createCanvas2dRenderer(
  canvas: HTMLCanvasElement,
  invalidate: () => void,
): MapRenderer | null {
  const context = canvas.getContext("2d");
  if (!context) return null;
  let ratio = 1;
  let width = 0;
  let height = 0;
  let disposed = false;

  const onReady = () => {
    if (!disposed) invalidate();
  };

  function drawTile(tile: SceneTile, alpha = tile.alpha) {
    if (!context) return;
    const x = tile.x - tile.size / 2;
    const y = tile.y - tile.size / 2;
    context.globalAlpha = alpha;
    context.fillStyle = tile.color;
    context.fillRect(x, y, tile.size, tile.size);
    if (tile.picture > 0 && tile.thumbnail) {
      const image = imageFor(tile.thumbnail.url, onReady);
      if (image) {
        const rect = tile.thumbnail.rect;
        context.globalAlpha = alpha * tile.picture;
        if (rect) {
          context.drawImage(image, rect.x, rect.y, rect.w, rect.h, x, y, tile.size, tile.size);
        } else {
          context.drawImage(image, x, y, tile.size, tile.size);
        }
      }
    }
  }

  return {
    resize(nextWidth, nextHeight, dpr) {
      width = nextWidth;
      height = nextHeight;
      ratio = dpr;
      canvas.width = Math.round(width * ratio);
      canvas.height = Math.round(height * ratio);
    },

    draw(scene: MapScene) {
      const style = getComputedStyle(canvas);
      const ink = style.color;
      const accent = style.getPropertyValue("--lm-accent").trim() || ink;
      context.setTransform(ratio, 0, 0, ratio, 0, 0);
      context.clearRect(0, 0, width, height);

      for (const cell of scene.cells) {
        context.globalAlpha = cell.alpha;
        context.fillStyle = cell.color;
        context.fillRect(cell.x - cell.size / 2, cell.y - cell.size / 2, cell.size, cell.size);
      }
      for (const tile of scene.tiles) drawTile(tile);

      for (const point of scene.waiting) {
        context.globalAlpha = point.alpha;
        context.fillStyle = point.color;
        context.fillRect(point.x - 4, point.y - 4, 8, 8);
      }
      if (scene.waitingLabel) {
        context.globalAlpha = 0.5;
        context.fillStyle = ink;
        context.font = LABEL_FONT;
        context.textAlign = "left";
        context.textBaseline = "middle";
        context.fillText(
          scene.waitingLabel.text.toLocaleUpperCase(),
          scene.waitingLabel.x,
          scene.waitingLabel.y,
        );
      }

      for (const flight of scene.flights) drawTile(flight);

      for (const ring of scene.rings) {
        const spread = ring.progress * 4;
        const size = ring.size + 4 + spread * 2;
        context.globalAlpha = 1 - ring.progress;
        context.strokeStyle = accent;
        context.lineWidth = 1.5;
        context.strokeRect(ring.x - size / 2, ring.y - size / 2, size, size);
      }

      if (scene.links.length > 0) {
        context.globalAlpha = 0.55;
        context.strokeStyle = ink;
        context.lineWidth = 1;
        context.beginPath();
        for (const line of scene.links) {
          context.moveTo(line.x1, line.y1);
          context.lineTo(line.x2, line.y2);
        }
        context.stroke();
      }
      for (const tile of scene.neighbours) drawTile(tile);
      if (scene.hover) {
        drawTile(scene.hover);
        context.globalAlpha = 1;
        context.strokeStyle = ink;
        context.lineWidth = 1.5;
        context.strokeRect(
          scene.hover.x - scene.hover.size / 2,
          scene.hover.y - scene.hover.size / 2,
          scene.hover.size,
          scene.hover.size,
        );
      }
      if (scene.selected) {
        drawTile(scene.selected);
        const size = scene.selected.size + 6;
        context.globalAlpha = 1;
        context.strokeStyle = accent;
        context.lineWidth = 2;
        context.strokeRect(scene.selected.x - size / 2, scene.selected.y - size / 2, size, size);
      }

      if (scene.labels.length > 0) {
        context.font = LABEL_FONT;
        context.textAlign = "center";
        context.textBaseline = "middle";
        context.fillStyle = ink;
        context.shadowColor = "rgb(0 0 0)";
        context.shadowBlur = 6;
        for (const label of scene.labels) {
          context.globalAlpha = label.alpha;
          const text = label.text.toLocaleUpperCase();
          // Drawn twice: the shadow alone is too faint over a bright picture.
          context.fillText(text, label.x, label.y);
          context.fillText(text, label.x, label.y);
        }
        context.shadowBlur = 0;
      }
      context.globalAlpha = 1;
    },

    dispose() {
      disposed = true;
    },
  };
}
