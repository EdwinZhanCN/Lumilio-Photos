<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, type Component } from 'vue'
import AgentArt from './landing/art/AgentArt.vue'
import EventsArt from './landing/art/EventsArt.vue'
import InstallArt from './landing/art/InstallArt.vue'
import LumiArt from './landing/art/LumiArt.vue'
import OwnArt from './landing/art/OwnArt.vue'
import SearchArt from './landing/art/SearchArt.vue'
import TechArt from './landing/art/TechArt.vue'
import LandingRoom from './landing/LandingRoom.vue'
import LumiSprite from './landing/LumiSprite.vue'
import { ease, reducedMotion } from './landing/motion'
import { useRunner } from './landing/runner'
import AgentStage from './landing/stages/AgentStage.vue'
import EventsStage from './landing/stages/EventsStage.vue'
import InstallStage from './landing/stages/InstallStage.vue'
import LumiStage from './landing/stages/LumiStage.vue'
import OwnStage from './landing/stages/OwnStage.vue'
import SearchStage from './landing/stages/SearchStage.vue'
import TechStage from './landing/stages/TechStage.vue'
import { isTileId, tiles, type TileId } from './landing/tiles'
import './landing/landing.css'

/*
 * The whole screen is a grid of tiles instead of a navigation bar. The hash
 * names the open tile (`#search`), so the browser's back button, a shared link
 * and every plain `<a href="#…">` on the page work the same way. The root is
 * `vp-raw`, which keeps VitePress's router off these links.
 */
const art: Record<TileId, Component> = { own: OwnArt, search: SearchArt, events: EventsArt, agent: AgentArt, lumi: LumiArt, tech: TechArt, install: InstallArt }
const stages: Record<TileId, Component> = { own: OwnStage, search: SearchStage, events: EventsStage, agent: AgentStage, lumi: LumiStage, tech: TechStage, install: InstallStage }

const grid = ref<HTMLElement | null>(null)
const runnerBox = ref<HTMLElement | null>(null)
const { pose, at, width, settle, hopTo, measure, stop } = useRunner(grid, runnerBox)

const open = ref<TileId | null>(null)
/** Rooms on the screen: during a transition the one below is still there. */
const visible = ref<TileId[]>([])
const runnerShown = ref(false)
/** Lumi stays drawn in its own tile until it has gone out. */
const lumiHome = ref(true)
const lumiWindow = computed(() => (lumiHome.value ? 'lumi' : at.value === 'lumi' ? 'empty' : 'sign'))

let clickedFrom: DOMRect | null = null
let turn = 0
let call: ReturnType<typeof setTimeout> | undefined
let watcher: IntersectionObserver | undefined
const timers: ReturnType<typeof setTimeout>[] = []

const tileEl = (id: TileId) => document.getElementById(`tile-${id}`)
const roomEl = (id: TileId) => document.getElementById(`room-${id}`)
const cut = (r: DOMRect) => `inset(${Math.max(0, r.top)}px ${Math.max(0, window.innerWidth - r.right)}px ${Math.max(0, window.innerHeight - r.bottom)}px ${Math.max(0, r.left)}px round 14px)`
const whole = 'inset(0px 0px 0px 0px round 0px)'

/** The other tiles make way for `id`, or come back. */
function scatter(id: TileId, back = false) {
  const own = tileEl(id)
  if (!own || !grid.value) return
  const centre = own.getBoundingClientRect()
  const far = Math.max(window.innerWidth, window.innerHeight) * 0.55
  for (const el of grid.value.querySelectorAll<HTMLElement>('.tile, .mark')) {
    if (el === own) continue
    const r = el.getBoundingClientRect()
    const dx = r.left + r.width / 2 - centre.left - centre.width / 2
    const dy = r.top + r.height / 2 - centre.top - centre.height / 2
    const length = Math.hypot(dx, dy) || 1
    const frames = [{ transform: 'none' }, { transform: `translate(${dx / length * far}px, ${dy / length * far}px)` }]
    el.animate(back ? frames.reverse() : frames, { duration: 560, easing: back ? ease : 'cubic-bezier(.5, 0, .2, 1)' })
  }
}

async function show(id: TileId, from: DOMRect | null) {
  if (id === open.value) return
  const mine = ++turn
  const fromGrid = open.value === null
  open.value = id
  runnerShown.value = false
  visible.value = [...visible.value.filter((other) => other !== id), id]
  document.documentElement.classList.add('landing-room-open')
  await nextTick()

  const room = roomEl(id)
  if (!room || mine !== turn) return
  room.scrollTop = 0
  if (from && !reducedMotion()) {
    if (fromGrid) scatter(id)
    room.querySelectorAll('.back, .top header, .stage, .facts').forEach((el, i) => el.animate(
      [{ opacity: 0, transform: 'translateY(26px)' }, { opacity: 1, transform: 'none' }],
      { duration: 480, delay: 200 + i * 60, easing: ease, fill: 'backwards' },
    ))
    await room.animate([{ clipPath: cut(from) }, { clipPath: whole }], { duration: 600, easing: ease }).finished.catch(() => {})
    if (mine !== turn) return
  }
  visible.value = [id]
  room.focus({ preventScroll: true })
}

async function goHome() {
  const id = open.value
  if (!id) return
  const mine = ++turn
  open.value = null
  document.documentElement.classList.remove('landing-room-open')
  await nextTick()
  if (mine !== turn) return
  const tile = tileEl(id)
  const room = roomEl(id)
  tile?.scrollIntoView({ block: 'nearest' })
  if (tile && room && !reducedMotion()) {
    scatter(id, true)
    const fade = room.querySelector('.inside')?.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 220, fill: 'forwards' })
    await room.animate([{ clipPath: whole }, { clipPath: cut(tile.getBoundingClientRect()) }], { duration: 480, easing: ease }).finished.catch(() => {})
    fade?.cancel()
    if (mine !== turn) return
  }
  visible.value = []
  runnerShown.value = true
  settle(id)
  lumiHome.value = false
  tile?.focus({ preventScroll: true })
}

function route() {
  const id = location.hash.slice(1)
  const from = clickedFrom
  clickedFrom = null
  if (isTileId(id)) void show(id, from)
  else void goHome()
}

function rememberClick(event: MouseEvent) {
  const link = (event.target as Element).closest('.tile, .next, .mini a')
  if (link) clickedFrom = link.getBoundingClientRect()
}

function onKey(event: KeyboardEvent) {
  if (event.key === 'Escape' && open.value) location.hash = 'home'
}

function invite(id: TileId, delay = 110) {
  if (!runnerShown.value) return
  clearTimeout(call)
  call = setTimeout(() => void hopTo(id), delay)
}

function onPointer(event: PointerEvent, id: TileId) {
  if (event.pointerType === 'mouse') invite(id)
}

/** Without a pointer to follow, Lumi goes to the tile in the middle of the screen. */
function followScroll() {
  const seen = new Map<TileId, number>()
  watcher = new IntersectionObserver((entries) => {
    for (const entry of entries) seen.set(entry.target.id.slice('tile-'.length) as TileId, entry.intersectionRatio)
    if (open.value || window.scrollY < 40) return
    const [best] = [...seen].sort((a, b) => b[1] - a[1])
    if (best && best[1] > 0.9) invite(best[0], 200)
  }, { rootMargin: '-22% 0px -22% 0px', threshold: [0, 0.5, 0.92] })
  for (const { id } of tiles) {
    const el = tileEl(id)
    if (el) watcher.observe(el)
  }
}

/** Lumi steps out of its own tile onto the grid. */
function goOut(first: TileId) {
  settle(first)
  runnerShown.value = true
  lumiHome.value = false
}

/** The tiles are dealt from the icon in the middle, then Lumi leaves home. */
function deal() {
  const icon = grid.value?.querySelector('.mark')?.getBoundingClientRect()
  // Narrow screens have no icon; the middle of the screen stands in for it.
  const middle = icon?.width
    ? { x: icon.left + icon.width / 2, y: icon.top + icon.height / 2 }
    : { x: window.innerWidth / 2, y: window.innerHeight / 2 }
  tiles.forEach(({ id }, i) => {
    const el = tileEl(id)
    const r = el?.getBoundingClientRect()
    if (!el || !r || r.top > window.innerHeight) return
    const dx = (middle.x - r.left - r.width / 2) * 0.55
    const dy = (middle.y - r.top - r.height / 2) * 0.55
    el.animate(
      [{ opacity: 0, transform: `translate(${dx}px, ${dy}px) scale(.5) rotate(${i % 2 ? 7 : -7}deg)` }, { opacity: 1, transform: 'none' }],
      { duration: 760, delay: 60 + i * 60, easing: ease, fill: 'backwards' },
    )
  })
  timers.push(setTimeout(() => {
    if (open.value || runnerShown.value) return
    goOut('lumi')
    void hopTo('own')
  }, 1900))
}

onMounted(() => {
  document.documentElement.classList.add('lumilio-landing-page')
  window.addEventListener('hashchange', route)
  window.addEventListener('keydown', onKey)
  window.addEventListener('resize', measure)
  if (!window.matchMedia('(hover: hover)').matches) followScroll()
  measure()

  if (isTileId(location.hash.slice(1))) route()
  else if (reducedMotion()) goOut('own')
  else deal()
})

onBeforeUnmount(() => {
  turn += 1
  stop()
  clearTimeout(call)
  timers.forEach(clearTimeout)
  watcher?.disconnect()
  window.removeEventListener('hashchange', route)
  window.removeEventListener('keydown', onKey)
  window.removeEventListener('resize', measure)
  document.documentElement.classList.remove('lumilio-landing-page', 'landing-room-open')
})
</script>

<template>
  <div class="landing vp-raw" @click="rememberClick">
    <main ref="grid" class="grid" :inert="open !== null">
      <a
        v-for="tile in tiles"
        :id="`tile-${tile.id}`"
        :key="tile.id"
        :class="['tile', `at-${tile.id}`, `c-${tile.id}`]"
        :href="`#${tile.id}`"
        @pointerenter="onPointer($event, tile.id)"
        @focus="invite(tile.id)"
      >
        <component :is="tile.id === 'own' ? 'h1' : 'h2'"><template v-for="(row, i) in tile.title" :key="row"><br v-if="i" />{{ row }}</template></component>
        <p>{{ tile.line }}</p>
        <LumiArt v-if="tile.id === 'lumi'" class="art" :inside="lumiWindow" />
        <component :is="art[tile.id]" v-else class="art" />
      </a>
      <div class="mark at-icon"><img src="/logo.png" alt="" /></div>
      <div v-show="runnerShown" ref="runnerBox" class="runner" :style="{ width: `${width}px` }"><LumiSprite :pose="pose" /></div>
    </main>

    <nav v-show="open" class="mini" aria-label="格子导航">
      <a v-for="tile in tiles" :key="tile.id" :class="[`at-${tile.id}`, `c-${tile.id}`]" :href="`#${tile.id}`" :aria-label="tile.heading.join('')" :aria-current="tile.id === open ? 'page' : undefined" />
      <a class="at-icon" href="#home" aria-label="回到格子"><img src="/logo.png" alt="" /></a>
    </nav>

    <LandingRoom
      v-for="(tile, i) in tiles"
      v-show="visible.includes(tile.id)"
      :key="tile.id"
      :tile="tile"
      :next="tiles[(i + 1) % tiles.length]"
      :stage="stages[tile.id]"
      :active="tile.id === open"
      :style="{ zIndex: 20 + visible.indexOf(tile.id) }"
    />
  </div>
</template>
