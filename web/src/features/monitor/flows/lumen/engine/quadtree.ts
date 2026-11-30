import type { Rect } from "./viewport";

/** Parallel arrays of the placed assets; the tree stores indices into them. */
export interface PointStore {
  xs: number[];
  ys: number[];
  /** Colour channels, 0 to 255. */
  rs: number[];
  gs: number[];
  bs: number[];
}

/** A node seen from outside: what a density cell draws. */
export interface TreeCell {
  x: number;
  y: number;
  size: number;
  count: number;
  /** Mean colour of the assets inside, 0 to 255. */
  r: number;
  g: number;
  b: number;
}

interface QNode extends TreeCell {
  depth: number;
  items: number[] | null;
  kids: QNode[] | null;
  sumR: number;
  sumG: number;
  sumB: number;
}

const LEAF_CAPACITY = 8;
const MAX_DEPTH = 18;

function makeNode(x: number, y: number, size: number, depth: number): QNode {
  return {
    x,
    y,
    size,
    count: 0,
    r: 0,
    g: 0,
    b: 0,
    sumR: 0,
    sumG: 0,
    sumB: 0,
    depth,
    items: [],
    kids: null,
  };
}

function intersects(node: QNode, rect: Rect): boolean {
  return !(
    node.x > rect.maxX ||
    node.x + node.size < rect.minX ||
    node.y > rect.maxY ||
    node.y + node.size < rect.minY
  );
}

function contained(node: QNode, rect: Rect): boolean {
  return (
    node.x >= rect.minX &&
    node.x + node.size <= rect.maxX &&
    node.y >= rect.minY &&
    node.y + node.size <= rect.maxY
  );
}

/** Squared distance from a point to a node's square; 0 inside it. */
function distanceSq(node: QNode, x: number, y: number): number {
  const dx = Math.max(node.x - x, 0, x - (node.x + node.size));
  const dy = Math.max(node.y - y, 0, y - (node.y + node.size));
  return dx * dx + dy * dy;
}

/**
 * A point quad-tree over the unit-square world. Every node keeps its asset
 * count and mean colour, so far zoom is answered by stopping the descent at a
 * node the size of a density cell instead of visiting its assets, and a
 * viewport query never touches what is off screen.
 */
export class QuadTree {
  private readonly root: QNode;

  constructor(
    private readonly store: PointStore,
    bounds: { min: number; size: number } = { min: -0.5, size: 2 },
  ) {
    this.root = makeNode(bounds.min, bounds.min, bounds.size, 0);
  }

  get size(): number {
    return this.root.count;
  }

  insert(index: number): void {
    this.insertInto(this.root, index);
  }

  private quadrant(node: QNode, x: number, y: number): number {
    const half = node.size / 2;
    return (x >= node.x + half ? 1 : 0) + (y >= node.y + half ? 2 : 0);
  }

  private insertInto(start: QNode, index: number): void {
    const { xs, ys, rs, gs, bs } = this.store;
    const x = xs[index];
    const y = ys[index];
    let node = start;
    for (;;) {
      node.count += 1;
      node.sumR += rs[index];
      node.sumG += gs[index];
      node.sumB += bs[index];
      node.r = node.sumR / node.count;
      node.g = node.sumG / node.count;
      node.b = node.sumB / node.count;
      if (node.kids === null) {
        node.items!.push(index);
        if (node.items!.length > LEAF_CAPACITY && node.depth < MAX_DEPTH) this.split(node);
        return;
      }
      node = node.kids[this.quadrant(node, x, y)];
    }
  }

  private split(node: QNode): void {
    const half = node.size / 2;
    node.kids = [
      makeNode(node.x, node.y, half, node.depth + 1),
      makeNode(node.x + half, node.y, half, node.depth + 1),
      makeNode(node.x, node.y + half, half, node.depth + 1),
      makeNode(node.x + half, node.y + half, half, node.depth + 1),
    ];
    const items = node.items!;
    node.items = null;
    for (const index of items) {
      this.insertInto(
        node.kids[this.quadrant(node, this.store.xs[index], this.store.ys[index])],
        index,
      );
    }
  }

  /** Calls `visit` for every asset whose position is inside `rect`. */
  query(rect: Rect, visit: (index: number) => void): void {
    const { xs, ys } = this.store;
    const walk = (node: QNode) => {
      if (node.count === 0 || !intersects(node, rect)) return;
      if (node.kids === null) {
        for (const index of node.items!) {
          const x = xs[index];
          const y = ys[index];
          if (x >= rect.minX && x <= rect.maxX && y >= rect.minY && y <= rect.maxY) visit(index);
        }
        return;
      }
      for (const kid of node.kids) walk(kid);
    };
    walk(this.root);
  }

  /** How many assets are inside `rect`, exact, without visiting contained nodes. */
  countInRect(rect: Rect): number {
    const { xs, ys } = this.store;
    let total = 0;
    const walk = (node: QNode) => {
      if (node.count === 0 || !intersects(node, rect)) return;
      if (contained(node, rect)) {
        total += node.count;
        return;
      }
      if (node.kids === null) {
        for (const index of node.items!) {
          const x = xs[index];
          const y = ys[index];
          if (x >= rect.minX && x <= rect.maxX && y >= rect.minY && y <= rect.maxY) total += 1;
        }
        return;
      }
      for (const kid of node.kids) walk(kid);
    };
    walk(this.root);
    return total;
  }

  /**
   * The level-of-detail walk. Nodes outside `rect` are culled. A node no larger
   * than `cellWorld` is reported once as a density cell, however many assets it
   * holds; below that the walk reaches the assets themselves. `cellWorld` of 0
   * visits every visible asset.
   */
  collect(
    rect: Rect,
    cellWorld: number,
    onCell: (cell: TreeCell) => void,
    onItem: (index: number) => void,
  ): void {
    const { xs, ys } = this.store;
    const walk = (node: QNode) => {
      if (node.count === 0 || !intersects(node, rect)) return;
      // A leaf of a few assets just over the cell size is drawn as one cell too.
      const small =
        node.size <= cellWorld ||
        (node.kids === null && node.count > 1 && node.size <= cellWorld * 2);
      if (cellWorld > 0 && small) {
        onCell(node);
        return;
      }
      if (node.kids === null) {
        for (const index of node.items!) {
          const x = xs[index];
          const y = ys[index];
          if (x >= rect.minX && x <= rect.maxX && y >= rect.minY && y <= rect.maxY) onItem(index);
        }
        return;
      }
      for (const kid of node.kids) walk(kid);
    };
    walk(this.root);
  }

  /** The `k` assets nearest to (`x`, `y`) within `maxDistance`, nearest first. */
  nearestK(
    x: number,
    y: number,
    k: number,
    maxDistance = Infinity,
    accept?: (index: number) => boolean,
  ): number[] {
    const { xs, ys } = this.store;
    const best: { d: number; index: number }[] = [];
    let limit = maxDistance * maxDistance;
    const walk = (node: QNode) => {
      if (node.count === 0 || distanceSq(node, x, y) > limit) return;
      if (node.kids === null) {
        for (const index of node.items!) {
          if (accept && !accept(index)) continue;
          const dx = xs[index] - x;
          const dy = ys[index] - y;
          const d = dx * dx + dy * dy;
          if (d > limit) continue;
          let at = best.length;
          while (at > 0 && best[at - 1].d > d) at -= 1;
          best.splice(at, 0, { d, index });
          if (best.length > k) best.pop();
          if (best.length === k) limit = Math.min(limit, best[k - 1].d);
        }
        return;
      }
      const order = [...node.kids].sort((a, b) => distanceSq(a, x, y) - distanceSq(b, x, y));
      for (const kid of order) walk(kid);
    };
    walk(this.root);
    return best.map((entry) => entry.index);
  }

  nearest(
    x: number,
    y: number,
    maxDistance = Infinity,
    accept?: (index: number) => boolean,
  ): number {
    const found = this.nearestK(x, y, 1, maxDistance, accept);
    return found.length ? found[0] : -1;
  }
}
