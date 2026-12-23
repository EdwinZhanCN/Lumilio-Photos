import { ref, type Ref } from 'vue'
import type { Pose } from './lumi'
import { reducedMotion, wait } from './motion'
import type { TileId } from './tiles'

interface Point {
  x: number
  y: number
}

/** How Lumi looks once it has arrived; anything else is `idle`. */
const mood: Partial<Record<TileId, Pose>> = {
  search: 'curious',
  tech: 'curious',
  events: 'happy',
  install: 'happy',
  agent: 'wow',
}

const napAfter = 20_000

/**
 * Lumi on the grid. It stands on the `[data-perch]` point of one tile's
 * drawing and hops to another in arcs. The element is moved with transforms
 * only; `pose` and `at` are what the template draws.
 */
export function useRunner(grid: Ref<HTMLElement | null>, runner: Ref<HTMLElement | null>) {
  const pose = ref<Pose>('idle')
  const at = ref<TileId | null>(null)
  const width = ref(60)

  let spot: Point = { x: 0, y: 0 }
  let turn = 0
  let nap: ReturnType<typeof setTimeout> | undefined

  function perch(id: TileId): Point | null {
    const mark = grid.value?.querySelector<SVGCircleElement>(`#tile-${id} [data-perch]`)
    const matrix = mark?.getScreenCTM()
    if (!grid.value || !mark || !matrix) return null
    const origin = grid.value.getBoundingClientRect()
    const point = new DOMPoint(mark.cx.baseVal.value, mark.cy.baseVal.value).matrixTransform(matrix)
    return { x: point.x - origin.left, y: point.y - origin.top }
  }

  function place(point: Point, direction = 1, squashX = 1, squashY = 1) {
    spot = point
    if (!runner.value) return
    const height = width.value * 15 / 14
    runner.value.style.transform = `translate(${point.x - width.value / 2}px, ${point.y - height}px) scale(${direction * squashX}, ${squashY})`
  }

  function rest(id: TileId) {
    pose.value = mood[id] ?? 'idle'
    clearTimeout(nap)
    nap = setTimeout(() => { pose.value = 'sleep' }, napAfter)
  }

  /** Puts Lumi on a tile without moving there. */
  function settle(id: TileId) {
    const point = perch(id)
    if (!point) return
    turn += 1
    at.value = id
    place(point)
    rest(id)
  }

  function arc(from: Point, to: Point, direction: number, mine: number): Promise<void> {
    const height = Math.min(90, 34 + Math.hypot(to.x - from.x, to.y - from.y) * 0.32)
    const start = performance.now()
    return new Promise((done) => {
      const frame = (now: number) => {
        if (mine !== turn) return done()
        const k = Math.min(1, Math.max(0, now - start) / 250)
        place({ x: from.x + (to.x - from.x) * k, y: from.y + (to.y - from.y) * k - Math.sin(k * Math.PI) * height }, direction)
        if (k < 1) requestAnimationFrame(frame)
        else done()
      }
      requestAnimationFrame(frame)
    })
  }

  async function hopTo(id: TileId) {
    if (id === at.value) return rest(id)
    if (reducedMotion()) return settle(id)
    const to = perch(id)
    if (!to) return

    const mine = ++turn
    const from = { ...spot }
    const hops = Math.max(1, Math.min(5, Math.round(Math.hypot(to.x - from.x, to.y - from.y) / 190)))
    const direction = to.x < from.x ? -1 : 1
    const between = (i: number): Point => ({ x: from.x + (to.x - from.x) * i / hops, y: from.y + (to.y - from.y) * i / hops })
    at.value = id
    clearTimeout(nap)

    for (let i = 0; i < hops; i += 1) {
      pose.value = 'jump'
      await arc(between(i), between(i + 1), direction, mine)
      if (mine !== turn) return
      pose.value = 'idle'
      place(between(i + 1), direction, 1.12, 0.86)
      await wait(55)
      if (mine !== turn) return
    }
    place(to, direction)
    rest(id)
  }

  /** Sizes Lumi to the one drawn in its own tile, and puts it back on its perch. */
  function measure() {
    const scale = grid.value?.querySelector<SVGSVGElement>('#tile-lumi svg')?.getScreenCTM()?.a
    if (scale) width.value = Math.max(48, 67.2 * scale)
    if (at.value) settle(at.value)
  }

  function stop() {
    turn += 1
    clearTimeout(nap)
  }

  return { pose, at, width, settle, hopTo, measure, stop }
}
