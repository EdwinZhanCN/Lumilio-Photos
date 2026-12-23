import { nextTick } from 'vue'

export const ease = 'cubic-bezier(.2, .8, .15, 1)'

export const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

export const wait = (ms: number) => new Promise<void>((done) => setTimeout(done, ms))

/** Applies `change`, then lets every `[data-flip]` element in `box` slide from where it was to where it is. */
export async function flip(box: HTMLElement | null, change: () => void): Promise<void> {
  const items = box ? [...box.querySelectorAll<HTMLElement>('[data-flip]')] : []
  const before = items.map((item) => item.getBoundingClientRect())
  change()
  await nextTick()
  if (reducedMotion()) return

  items.forEach((item, i) => {
    const from = before[i]
    const to = item.getBoundingClientRect()
    if (!from.width || !to.width) return
    item.animate(
      [
        { transformOrigin: '0 0', transform: `translate(${from.left - to.left}px, ${from.top - to.top}px) scale(${from.width / to.width}, ${from.height / to.height})` },
        { transformOrigin: '0 0', transform: 'none' },
      ],
      { duration: 620, delay: i * 22, easing: ease, fill: 'backwards' },
    )
  })
}
