// The assets' small pictures, 64 to one image (GET /assets/thumbnail-sheet),
// so that a map of thousands of them asks for dozens of files. Assets close to
// each other share a sheet: what shows is on few of them.
import { SIDE, type Points } from "./scene";

/** Pictures of a sheet, how many are in one of its rows, and their edge in pixels: the Server's. */
export const SHEET = 64;
const ACROSS = 8;
export const PICTURE = 64;

/** The bits of a number below 2^16, each with a zero before it. */
function spread(n: number): number {
  n = (n | (n << 8)) & 0x00ff00ff;
  n = (n | (n << 4)) & 0x0f0f0f0f;
  n = (n | (n << 2)) & 0x33333333;
  return (n | (n << 1)) & 0x55555555;
}

/** Which sheet an asset's picture is on, and where. */
export class Sheets {
  /** The rows the map came with, along a curve that keeps neighbours together (Morton's), and the place of each on it. */
  readonly #rows: Float64Array;
  readonly #places: Int32Array;

  constructor(readonly points: Points) {
    const count = points.ids.length;
    const cell = (place: number) => spread(Math.min(1023, Math.max(0, Math.floor((place / SIDE) * 1024))));
    // One number to sort by, with the row in it.
    const least = Math.max(count, 1);
    const along = Float64Array.from({ length: count }, (_, row) => (cell(points.x[row]!) + cell(points.y[row]!) * 2) * least + row).sort();
    this.#rows = along.map((key) => key % least);
    this.#places = new Int32Array(count);
    this.#rows.forEach((row, at) => (this.#places[row] = at));
  }

  /** The place of a row among all pictures: those that joined the map come after its own, from a new sheet on. */
  #place(row: number): number {
    const own = this.#places.length;
    return row < own ? this.#places[row]! : Math.ceil(own / SHEET) * SHEET + row - own;
  }
  /** The sheet a row is on; -1 while it waits for enough others to fill one. */
  sheet(row: number): number {
    const own = this.#places.length;
    const sheet = Math.floor(this.#place(row) / SHEET);
    return row < own || (sheet + 1) * SHEET <= Math.ceil(own / SHEET) * SHEET + this.points.ids.length - own ? sheet : -1;
  }
  /** The top left corner of a row's picture on its sheet. */
  corner(row: number): { x: number; y: number } {
    const at = this.#place(row) % SHEET;
    return { x: (at % ACROSS) * PICTURE, y: Math.floor(at / ACROSS) * PICTURE };
  }
  /** The assets of a sheet, in its order. */
  ids(sheet: number): string[] {
    const own = this.#places.length;
    const first = sheet * SHEET;
    const rows = first < own ? Array.from(this.#rows.subarray(first, first + SHEET)) : Array.from({ length: SHEET }, (_, at) => own + first - Math.ceil(own / SHEET) * SHEET + at);
    return rows.map((row) => this.points.ids[row]!);
  }
}

/** Sheets kept in a drawing at most, each a megabyte of memory, and asked for at once. */
const MAX_SHEETS = 64;
const AT_ONCE = 4;

/**
 * The sheets a map is drawn from. One is drawn from only once it is loaded: a
 * canvas does not ask again for an image that failed.
 */
export class Shelf {
  /** The addresses of those wanted that are loaded, and of all that ever were: another one would only be loaded again. */
  readonly #ready = new Map<number, string>();
  readonly #known = new Map<number, string>();
  readonly #loading = new Set<number>();
  #wanted: number[] = [];
  #address: ((ids: string[]) => string) | null = null;

  /** `came` is called when a sheet can be drawn from. */
  constructor(
    readonly sheets: Sheets,
    private readonly load: (address: string) => Promise<void>,
    private readonly came: () => void,
  ) {}

  /** Asks for the sheets of `rows`, the first ones first, and lets go of the others; without `address` none that is new. */
  want(rows: Iterable<number>, address: ((ids: string[]) => string) | null): void {
    const wanted = new Set<number>();
    for (const row of rows) {
      if (wanted.size === MAX_SHEETS) break;
      const sheet = this.sheets.sheet(row);
      if (sheet >= 0) wanted.add(sheet);
    }
    for (const sheet of this.#ready.keys()) if (!wanted.has(sheet)) this.#ready.delete(sheet);
    this.#wanted = [...wanted].filter((sheet) => !this.#ready.has(sheet));
    this.#address = address;
    this.#next();
  }
  /** The address of a row's sheet; undefined until it is loaded. */
  of(row: number): string | undefined {
    return this.#ready.get(this.sheets.sheet(row));
  }
  #next(): void {
    for (const sheet of this.#wanted) {
      if (this.#loading.size >= AT_ONCE) return;
      if (!this.#loading.has(sheet)) this.#ask(sheet);
    }
  }
  #ask(sheet: number): void {
    const known = this.#known.get(sheet);
    const address = known ?? this.#address?.(this.sheets.ids(sheet));
    if (!address) return;
    this.#loading.add(sheet);
    const done = (loaded: boolean) => {
      this.#loading.delete(sheet);
      if (loaded) this.#known.set(sheet, address);
      else this.#known.delete(sheet);
      const wanted = this.#wanted.includes(sheet);
      // One whose old address no longer answers is asked for at a new one; any other waits for the next drawing.
      if (loaded || !known) this.#wanted = this.#wanted.filter((other) => other !== sheet);
      if (loaded && wanted) {
        this.#ready.set(sheet, address);
        this.came();
      }
      this.#next();
    };
    this.load(address).then(
      () => done(true),
      () => done(false),
    );
  }
}
