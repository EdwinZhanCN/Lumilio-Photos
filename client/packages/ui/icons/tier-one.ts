/**
 * Editable source of the tier-one icon set (DESIGN.md "Icons"). Each icon is
 * an ordered list of parts, drawn bottom to top on a 16-unit grid with
 * coordinates on the half unit.
 *
 * Planes are the current text colour at a set opacity: `body` 0.34, `front`
 * 0.62, `mark` 1, `rim` 0.16. Nothing here is a stroke or a palette colour.
 *
 * Motion follows the object (DESIGN.md "Icon motion"): parts that belong to
 * one rigid object share a `group`; a real moving part is its own path with a
 * `part` name. Groups must be contiguous in the list. The bundled icons
 * (scripts/generate-icons.mjs) draw the planes; groups and parts are not
 * animated yet.
 *
 * Regenerate the bundled icons with `task client:icons`.
 */
import {
  arcBand,
  bar,
  bracket,
  circ,
  ellipse,
  heart,
  rpoly,
  rr,
  ring,
  ringCirc,
  star4,
} from "./shapes.ts";

export type Plane = "body" | "front" | "mark" | "rim";

export interface IconPart {
  plane: Plane;
  d: string;
  /** A real moving part: its own path, named for the stylesheet. */
  part?: string;
  /** A rigid object: contiguous parts with the same group move together. */
  group?: string;
}

type Options = Pick<IconPart, "part" | "group">;

const plane =
  (name: Plane) =>
  (d: string, options: Options = {}): IconPart => ({ plane: name, d, ...options });

const body = plane("body");
const front = plane("front");
const mark = plane("mark");
const rim = plane("rim");

// Shapes reused by several icons.
const pictureHills = (x: number, y: number, w: number, h: number): string =>
  // A ridge along the lower part of a rounded card, clipped by its corners.
  `M${x} ${y + h - 3}L${x + 4} ${y + h - 6.5}L${x + 7} ${y + h - 4}L${x + 9.5} ${y + h - 6}L${x + w} ${y + h - 3.5}V${y + h - 3}A3 3 0 0 1 ${x + w - 3} ${y + h}H${x + 3}A3 3 0 0 1 ${x} ${y + h - 3}Z`;

export const iconSource = {
  // ---- navigation ----------------------------------------------------------
  assets: [
    body("M7 1H13A2 2 0 0 1 15 3V9A2 2 0 0 1 13 11H12V4H5V3A2 2 0 0 1 7 1Z", { part: "rear" }),
    front(rr(1, 5, 10, 10, 3), { group: "front" }),
    rim(ring(1, 5, 10, 10, 3), { group: "front" }),
    mark(circ(8, 8, 1), { group: "front" }),
    mark(
      rpoly(
        [
          [3, 13],
          [5.5, 9.5],
          [7, 11.5],
          [8, 10.5],
          [9.5, 13],
        ],
        0.5,
      ),
      { group: "front" },
    ),
  ],
  events: [
    body(rr(2, 3, 12, 12, 3)),
    rim(ring(2, 3, 12, 12, 3)),
    front(rr(2, 3, 12, 4, [3, 3, 0, 0])),
    mark(rr(4.5, 1, 1.5, 3.5, 0.75), { part: "ring1" }),
    mark(rr(10, 1, 1.5, 3.5, 0.75), { part: "ring2" }),
    mark(rr(5, 9, 3, 3, 1)),
  ],
  people: [
    front("M8 9C4.5 9 2 11 2 14A1 1 0 0 0 3 15H13A1 1 0 0 0 14 14C14 11 11.5 9 8 9Z", {
      part: "torso",
    }),
    mark(circ(8, 5, 3), { part: "head" }),
  ],
  places: [
    body(
      "M8 1C4.5 1 2.5 3.5 2.5 6.5C2.5 9.5 5.5 12.5 7.3 14.7A1 1 0 0 0 8.7 14.7C10.5 12.5 13.5 9.5 13.5 6.5C13.5 3.5 11.5 1 8 1Z",
      { group: "pin" },
    ),
    rim(
      "M8 1C4.5 1 2.5 3.5 2.5 6.5C2.5 9.5 5.5 12.5 7.3 14.7A1 1 0 0 0 8.7 14.7C10.5 12.5 13.5 9.5 13.5 6.5C13.5 3.5 11.5 1 8 1ZM8 2C5.3 2 3.5 4 3.5 6.5C3.5 9 6.3 12 8 13.8C9.7 12 12.5 9 12.5 6.5C12.5 4 10.7 2 8 2Z",
      { group: "pin" },
    ),
    mark(circ(8, 6.5, 2.5), { group: "pin" }),
  ],
  map: [
    front(
      rpoly(
        [
          [1.5, 3.5],
          [5.5, 2],
          [5.5, 12.5],
          [1.5, 14],
        ],
        1,
      ),
    ),
    body(
      rpoly(
        [
          [5.5, 2],
          [10.5, 3.5],
          [10.5, 14],
          [5.5, 12.5],
        ],
        0.5,
      ),
    ),
    front(
      rpoly(
        [
          [10.5, 3.5],
          [14.5, 2],
          [14.5, 12.5],
          [10.5, 14],
        ],
        1,
      ),
    ),
    mark(circ(8, 8, 1.25)),
  ],
  albums: [
    body(rr(2, 1, 12, 14, 3), { group: "book" }),
    rim(ring(2, 1, 12, 14, 3), { group: "book" }),
    front("M5 1V15A3 3 0 0 1 2 12V4A3 3 0 0 1 5 1Z", { group: "book" }),
    mark("M8 1H11V6.5L9.5 5.25L8 6.5Z", { group: "book" }),
  ],
  folders: [
    body("M1 5A3 3 0 0 1 4 2H6.5L8 4H13A2 2 0 0 1 15 6V6H1Z", { part: "tab" }),
    front(rr(1, 7, 14, 7, [1, 1, 3, 3]), { group: "front" }),
    rim(ring(1, 7, 14, 7, [1, 1, 3, 3]), { group: "front" }),
  ],
  tags: [
    body(
      rpoly(
        [
          [2, 2],
          [8, 2],
          [14, 8],
          [8, 14],
          [2, 8],
        ],
        1.5,
      ),
      { group: "tag" },
    ),
    rim(
      rpoly(
        [
          [2, 2],
          [8, 2],
          [14, 8],
          [8, 14],
          [2, 8],
        ],
        1.5,
      ) +
        rpoly(
          [
            [3, 3],
            [7.5, 3],
            [12.5, 8],
            [8, 12.5],
            [3, 7.5],
          ],
          0.5,
        ),
      { group: "tag" },
    ),
    mark(circ(5.5, 5.5, 1.25), { group: "tag" }),
  ],
  favourites: [
    body(heart(8, 9.25, 1), { group: "heart" }),
    front(heart(8, 8.5, 0.6), { group: "heart" }),
  ],
  pinboard: [
    body(rr(1.5, 2.5, 13, 11.5, 2.5)),
    rim(ring(1.5, 2.5, 13, 11.5, 2.5)),
    front(rr(4, 5.5, 8, 6.5, 1.5)),
    mark(circ(8, 5, 1.5)),
  ],
  music: [
    front(
      rpoly(
        [
          [5.5, 3],
          [13.5, 1.5],
          [13.5, 4],
          [5.5, 5.5],
        ],
        0.5,
      ),
      { group: "notes" },
    ),
    mark(rr(5.5, 4, 1, 8, 0.5), { group: "notes" }),
    mark(rr(12.5, 2.5, 1, 8, 0.5), { group: "notes" }),
    mark(circ(4.5, 12, 2), { group: "notes" }),
    mark(circ(11.5, 10.5, 2), { group: "notes" }),
  ],
  utilities: [
    body(rr(1, 5, 14, 9, 3), { group: "box" }),
    rim(ring(1, 5, 14, 9, 3), { group: "box" }),
    front(rr(1, 8, 14, 1), { group: "box" }),
    mark("M5 5V4A2 2 0 0 1 7 2H9A2 2 0 0 1 11 4V5H10V4A1 1 0 0 0 9 3H7A1 1 0 0 0 6 4V5Z", {
      group: "box",
    }),
    mark(rr(7, 7, 2, 3, 0.5), { group: "box" }),
  ],
  trash: [
    body("M3 6H13L12.5 13A2 2 0 0 1 10.5 15H5.5A2 2 0 0 1 3.5 13Z"),
    rim(
      "M3 6H13L12.5 13A2 2 0 0 1 10.5 15H5.5A2 2 0 0 1 3.5 13ZM4 7H12L11.5 12.5A1.5 1.5 0 0 1 10 14H6A1.5 1.5 0 0 1 4.5 12.5Z",
    ),
    front(rr(6, 8.5, 1, 4, 0.5)),
    front(rr(9, 8.5, 1, 4, 0.5)),
    mark(
      "M2 4A1 1 0 0 1 3 3H6V2A1 1 0 0 1 7 1H9A1 1 0 0 1 10 2V3H13A1 1 0 0 1 14 4A1 1 0 0 1 13 5H3A1 1 0 0 1 2 4Z",
      { part: "lid" },
    ),
  ],
  settings: [
    body(rr(1, 4, 14, 1, 0.5)),
    body(rr(1, 11, 14, 1, 0.5)),
    mark(circ(10.5, 4.5, 2.5), { part: "knob1" }),
    mark(circ(5.5, 11.5, 2.5), { part: "knob2" }),
  ],

  // ---- administration ------------------------------------------------------
  storage: [
    body("M2 4V12A6 2.5 0 0 0 14 12V4Z"),
    front(ellipse(8, 4, 6, 2.5)),
    mark("M2 8A6 2.5 0 0 0 14 8V9A6 2.5 0 0 1 2 9Z"),
  ],
  processing: [
    body(rr(3, 3, 10, 10, 2.5)),
    rim(ring(3, 3, 10, 10, 2.5)),
    front(rr(5.5, 5.5, 5, 5, 1)),
    mark(
      [
        rr(5.5, 1, 1, 2, 0.5),
        rr(9.5, 1, 1, 2, 0.5),
        rr(5.5, 13, 1, 2, 0.5),
        rr(9.5, 13, 1, 2, 0.5),
        rr(1, 5.5, 2, 1, 0.5),
        rr(1, 9.5, 2, 1, 0.5),
        rr(13, 5.5, 2, 1, 0.5),
        rr(13, 9.5, 2, 1, 0.5),
      ].join(""),
    ),
  ],
  lumen: [body(star4(7, 9, 6, 1)), front(star4(7, 9, 3.5, 0.6)), mark(star4(12.5, 3.5, 2.5, 0.4))],
  repository: [
    front(rr(1, 2, 14, 4, 1.5)),
    body(rr(2, 7, 12, 8, [0, 0, 3, 3])),
    rim(ring(2, 7, 12, 8, [0, 0, 3, 3])),
    mark(rr(6, 9.5, 4, 1.5, 0.75)),
  ],
  "storage-location": [
    body(rr(1, 3, 14, 10, 3)),
    rim(ring(1, 3, 14, 10, 3)),
    front(rr(1, 9, 14, 4, [0, 0, 3, 3])),
    mark(rr(3.5, 10.5, 5, 1, 0.5)),
    mark(circ(12, 11, 1)),
  ],
  users: [
    body(circ(11.5, 4.5, 2)),
    body("M11.5 8.5C13.5 8.5 15 10 15 12V14A1 1 0 0 1 14 15H9V12C9 9.9 10 8.5 11.5 8.5Z"),
    front("M6 9C3 9 1 10.8 1 13.5V14A1 1 0 0 0 2 15H10A1 1 0 0 0 11 14V13.5C11 10.8 9 9 6 9Z"),
    mark(circ(6, 5, 2.5)),
  ],
  account: [
    body(circ(8, 8, 6.5)),
    rim(ringCirc(8, 8, 6.5)),
    front("M4.5 13C4.5 10.5 6 9.5 8 9.5S11.5 10.5 11.5 13Z"),
    mark(circ(8, 6.5, 2)),
  ],
  appearance: [
    body(circ(8, 8, 6.5)),
    front("M8 1.5A6.5 6.5 0 0 0 8 14.5Z"),
    rim(ringCirc(8, 8, 6.5)),
    mark(circ(11, 8, 1.5)),
  ],
  // AI (Lumilio Agent, and the AI settings): a grease pencil with the stroke it
  // has just drawn, the light table's tool for circling a pick.
  ai: [
    mark(arcBand(7, 10, 4.5, 1.25, 15, 135)),
    body(bar(5.69, 11.31, 13.75, 3.25, 3.5, 0.9), { group: "pencil" }),
    front(
      rpoly(
        [
          [3.85, 13.15],
          [4.45, 10.07],
          [6.93, 12.55],
        ],
        [0.45, 0.3, 0.3],
      ),
      { group: "pencil" },
    ),
    front(bar(6.29, 8.24, 8.76, 10.71, 0.75, 0.2), { group: "pencil" }),
  ],
  "cloud-import": [
    body("M4.5 13H11.5A3 3 0 0 0 11.5 7A4 4 0 0 0 3.5 7.2A3 3 0 0 0 4.5 13Z"),
    mark("M7.5 5.5H8.5V8H10.5L8 10.5L5.5 8H7.5Z"),
  ],
  server: [
    body(rr(1, 2, 14, 5, 2)),
    rim(ring(1, 2, 14, 5, 2)),
    body(rr(1, 9, 14, 5, 2)),
    rim(ring(1, 9, 14, 5, 2)),
    front(rr(8, 4, 5, 1, 0.5)),
    front(rr(8, 11, 5, 1, 0.5)),
    mark(circ(4, 4.5, 1)),
    mark(circ(4, 11.5, 1)),
  ],
  about: [
    body(circ(8, 8, 6.5)),
    rim(ringCirc(8, 8, 6.5)),
    mark(circ(8, 5, 1)),
    mark(rr(7, 7, 2, 4.5, 1)),
  ],

  // ---- asset types ---------------------------------------------------------
  photo: [
    body(rr(1, 2, 14, 12, 3)),
    front(pictureHills(1, 2, 14, 12)),
    rim(ring(1, 2, 14, 12, 3)),
    mark(circ(5, 6, 1.25)),
  ],
  video: [
    body(rr(1, 2, 14, 12, 3)),
    rim(ring(1, 2, 14, 12, 3)),
    front(circ(8, 8, 4.5)),
    mark(
      rpoly(
        [
          [6.5, 5.5],
          [11, 8],
          [6.5, 10.5],
        ],
        0.75,
      ),
    ),
  ],
  audio: [
    body(rr(1, 2, 14, 12, 3)),
    rim(ring(1, 2, 14, 12, 3)),
    front(rr(2.5, 6.5, 1, 3, 0.5)),
    front(rr(12.5, 6.5, 1, 3, 0.5)),
    mark(rr(5, 4.5, 1, 7, 0.5)),
    mark(rr(7.5, 3.5, 1, 9, 0.5)),
    mark(rr(10, 5.5, 1, 5, 0.5)),
  ],
  document: [
    body("M5 1H9.5L14 5.5V12A3 3 0 0 1 11 15H5A3 3 0 0 1 2 12V4A3 3 0 0 1 5 1Z"),
    front(
      rpoly(
        [
          [9.5, 1],
          [14, 5.5],
          [9.5, 5.5],
        ],
        0.5,
      ),
    ),
    mark(rr(5, 8, 6, 1, 0.5)),
    mark(rr(5, 10.5, 6, 1, 0.5)),
    mark(rr(5, 13, 3.5, 1, 0.5)),
  ],

  // ---- the four capabilities ----------------------------------------------
  semantic: [
    body(rr(1, 3, 12, 11, 3)),
    front(pictureHills(1, 3, 12, 11)),
    rim(ring(1, 3, 12, 11, 3)),
    mark(star4(12, 4, 3.5, 0.6)),
  ],
  person: [
    front(bracket(1, 1, 1, 1)),
    front(bracket(15, 1, -1, 1)),
    front(bracket(1, 15, 1, -1)),
    front(bracket(15, 15, -1, -1)),
    front("M4.5 12C4.5 10 6 9 8 9S11.5 10 11.5 12Z"),
    mark(circ(8, 6, 2)),
  ],
  ocr: [
    front(bracket(1, 1, 1, 1)),
    front(bracket(15, 1, -1, 1)),
    front(bracket(1, 15, 1, -1)),
    front(bracket(15, 15, -1, -1)),
    mark(rr(4.5, 4.5, 7, 1.5, 0.75)),
    mark(rr(4.5, 7.25, 7, 1.5, 0.75)),
    mark(rr(4.5, 10, 4, 1.5, 0.75)),
  ],
  species: [
    front("M2.5 13.5C2.5 7.5 6.5 2.5 13.5 2.5Z"),
    body("M13.5 2.5C13.5 9.5 8.5 13.5 2.5 13.5Z"),
    mark(bar(3.5, 12.5, 12, 4, 1.25)),
  ],

  // ---- derived views -------------------------------------------------------
  duplicates: [
    body(
      "M8.5 1H12.5A2.5 2.5 0 0 1 15 3.5V9.5A2.5 2.5 0 0 1 12.5 12H12V3H6V3.5A2.5 2.5 0 0 1 8.5 1Z",
    ),
    front(rr(1, 4, 10, 11, 2.5)),
    rim(ring(1, 4, 10, 11, 2.5)),
    mark(rr(3.5, 8, 5, 1, 0.5)),
    mark(rr(3.5, 10.5, 5, 1, 0.5)),
  ],
  "shared-links": [
    front(ring(1, 4, 9, 8, 4, 2)),
    body(ring(6, 4, 9, 8, 4, 2)),
    mark(rr(6.5, 7.5, 3, 1, 0.5)),
  ],
  insights: [body(rr(2, 9, 3, 5, 1)), front(rr(6.5, 5.5, 3, 8.5, 1)), mark(rr(11, 2, 3, 12, 1))],
  edited: [
    body(rr(1, 2, 14, 12, 3)),
    front(rr(8, 2, 7, 12, [0, 3, 3, 0])),
    rim(ring(1, 2, 14, 12, 3)),
    mark(rr(7.5, 2, 1, 12)),
    mark(circ(8, 8, 1.75)),
  ],
} satisfies Record<string, IconPart[]>;

export type IconSourceName = keyof typeof iconSource;
