import type { Fixture } from "./generateFixture";

function channels(hex: string): [number, number, number] {
  const value = Number.parseInt(hex.slice(1), 16);
  return [(value >> 16) & 255, (value >> 8) & 255, value & 255];
}

/** Mix a `#rrggbb` colour toward white (positive) or black (negative). */
function shade(hex: string, amount: number): string {
  const target = amount >= 0 ? 255 : 0;
  const [r, g, b] = channels(hex).map((c) => Math.round(c + (target - c) * Math.abs(amount)));
  return `rgb(${r}, ${g}, ${b})`;
}

/**
 * Paint a thumbnail atlas for a fixture: one tile per asset, a soft landscape
 * in the asset's own colour. Browser only, and only for the development
 * preview; the real atlases come from the Server.
 */
export function renderFixtureAtlas(fixture: Fixture): string {
  const all = [...fixture.placed, ...fixture.future];
  const { tile, atlasColumns: columns } = fixture;
  const canvas = document.createElement("canvas");
  canvas.width = columns * tile;
  canvas.height = Math.ceil(all.length / columns) * tile;
  const context = canvas.getContext("2d");
  if (!context) return "";
  for (const asset of all) {
    const rect = asset.thumbnail?.rect;
    if (!rect) continue;
    const { x, y } = rect;
    const index = (y / tile) * columns + x / tile;
    const gradient = context.createLinearGradient(x, y, x, y + tile);
    gradient.addColorStop(0, shade(asset.color, 0.45));
    gradient.addColorStop(0.62, asset.color);
    gradient.addColorStop(1, shade(asset.color, -0.4));
    context.fillStyle = gradient;
    context.fillRect(x, y, tile, tile);
    // A horizon and a bright disc, placed by the asset's index.
    const horizon = y + tile * (0.5 + ((index * 37) % 20) / 100);
    context.globalAlpha = 0.55;
    context.fillStyle = shade(asset.color, -0.45);
    context.fillRect(x, horizon, tile, y + tile - horizon);
    context.globalAlpha = 0.5;
    context.fillStyle = "white";
    context.beginPath();
    context.arc(
      x + tile * (0.2 + ((index * 53) % 60) / 100),
      y + tile * 0.28,
      tile * 0.09,
      0,
      Math.PI * 2,
    );
    context.fill();
    context.globalAlpha = 1;
  }
  return canvas.toDataURL("image/png");
}
