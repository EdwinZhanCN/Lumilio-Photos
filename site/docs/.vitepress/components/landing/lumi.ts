/**
 * Lumi, the mascot: Edwin's final pixel rabbit in its six poses, on a 12 × 13
 * grid. `w` is the body, `e` an eye, `n` the nose or a cheek.
 */
const rows = {
  idle: [
    '............',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '.wwwwwwwwww.',
    'wwwwwwwwwwww',
    'wwwewwwwewww',
    'wwwwwnnwwwww',
    'wwwwwwwwwwww',
    '.wwwwwwwwww.',
    '.www....www.',
  ],
  happy: [
    '............',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '.wwwwwwwwww.',
    'wwwwwwwwwwww',
    'wwwewwwwewww',
    'wnnwwwwwwnnw',
    'wwwwwwwwwwww',
    '.wwwwwwwwww.',
    '.www....www.',
  ],
  wow: [
    '............',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '.wwwwwwwwww.',
    'wwwewwwwewww',
    'wwwewwwwewww',
    'wwwwwnnwwwww',
    'wwwwwwwwwwww',
    '.wwwwwwwwww.',
    '.www....www.',
  ],
  curious: [
    '............',
    '..ww......ww',
    '..ww.....ww.',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '.wwwwwwwwww.',
    'wwwwwwwwwwww',
    'wwwwewwwweww',
    'wwwwwnnwwwww',
    'wwwwwwwwwwww',
    '.wwwwwwwwww.',
    '.www....www.',
  ],
  jump: [
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '..ww....ww..',
    '.wwwwwwwwww.',
    'wwwwwwwwwwww',
    'wwwewwwwewww',
    'wwwwwnnwwwww',
    'wwwwwwwwwwww',
    '.wwwwwwwwww.',
    '..ww....ww..',
    '............',
  ],
  sleep: [
    '............',
    '..ww........',
    '..ww........',
    '..ww....wwww',
    '..ww....ww..',
    '..ww....ww..',
    '.wwwwwwwwww.',
    'wwwwwwwwwwww',
    'wweewwwweeww',
    'wwwwwnnwwwww',
    'wwwwwwwwwwww',
    '.wwwwwwwwww.',
    '.www....www.',
  ],
} as const

export type Pose = keyof typeof rows

const colour: Record<string, string> = { w: '#EEEBE3', e: '#15171D', n: '#F2A7A0' }

/** Lumi was drawn on a dark ground; this one-pixel line keeps the white body readable on a light tile. */
const outline = '#2B2140'

export interface Layer {
  fill: string
  d: string
}

function draw(pose: readonly string[]): Layer[] {
  const cells = new Map<string, string>()
  pose.forEach((row, y) => [...row].forEach((c, x) => { if (c !== '.') cells.set(`${x},${y}`, c) }))

  const paths = new Map<string, string>()
  const add = (fill: string, x: number, y: number) => paths.set(fill, `${paths.get(fill) ?? ''}M${x} ${y}h1v1h-1z`)

  for (let y = -1; y <= pose.length; y += 1) {
    for (let x = -1; x <= pose[0].length; x += 1) {
      const cell = cells.get(`${x},${y}`)
      if (cell) add(colour[cell], x, y)
      else if ([`${x - 1},${y}`, `${x + 1},${y}`, `${x},${y - 1}`, `${x},${y + 1}`].some((k) => cells.has(k))) add(outline, x, y)
    }
  }
  return [...paths].map(([fill, d]) => ({ fill, d }))
}

export const poses = Object.fromEntries(
  Object.entries(rows).map(([name, pose]) => [name, draw(pose)]),
) as Record<Pose, Layer[]>
