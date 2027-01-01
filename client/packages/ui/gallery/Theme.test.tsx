import { expect, open, test } from "nsh/test";

test("theme utilities resolve the design radii and type scale", async () => {
  for (const colorScheme of ["light", "dark"] as const) {
    const app = await open("./ThemeHost.tsx", { platform: "web", colorScheme });
    for (const [id, radius] of [
      ["small", 6],
      ["medium", 10],
      ["large", 14],
    ] as const) {
      const style = app.viewStyle(`id:${id}`);
      expect(style?.cornerRadii).toEqual([radius, radius, radius, radius]);
      expect(style?.borderWidths).toEqual([1, 1, 1, 1]);
      expect(style?.boxShadow ?? []).toEqual([]);
    }
    for (const [name, size, line, weight] of [
      ["Label", 11, 16, 500],
      ["Caption", 12, 16, 400],
      ["Body", 14, 20, 400],
      ["Strong", 14, 20, 500],
      ["Title", 16, 24, 600],
      ["Page", 20, 28, 600],
      ["Display", 28, 36, 600],
    ] as const) {
      const style = app.spanStyle(`text:${name}`);
      expect(style.fontSize).toBe(size);
      expect(style.lineHeight).toBe(line);
      expect(style.fontWeight).toBe(weight);
    }
  }
});
