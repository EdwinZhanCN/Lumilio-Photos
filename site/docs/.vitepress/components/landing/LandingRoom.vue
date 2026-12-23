<script setup lang="ts">
import { computed, onBeforeUnmount, provide, ref, type Component } from 'vue'
import LumiSprite from './LumiSprite.vue'
import { reducedMotion } from './motion'
import { stageKey } from './stage'
import type { Tile } from './tiles'

/** One opened tile: its lead, a demo with Lumi standing on it, three facts, and the way to the next tile. */
const props = defineProps<{ tile: Tile, next: Tile, stage: Component, active: boolean }>()

const pet = ref<HTMLElement | null>(null)
const happy = ref(false)
const away = ref(false)
let calmDown: ReturnType<typeof setTimeout> | undefined

function cheer() {
  happy.value = true
  clearTimeout(calmDown)
  calmDown = setTimeout(() => { happy.value = false }, 1400)
  if (reducedMotion()) return
  pet.value?.animate(
    [{ transform: 'none' }, { transform: 'translateY(-26px) scale(.96, 1.05)', offset: 0.4 }, { transform: 'scale(1.08, .9)', offset: 0.8 }, { transform: 'none' }],
    { duration: 500, easing: 'ease-out' },
  )
}

provide(stageKey, {
  active: computed(() => props.active),
  cheer,
  setAway: (value) => { away.value = value },
})
onBeforeUnmount(() => clearTimeout(calmDown))
</script>

<template>
  <article :id="`room-${tile.id}`" :class="['room', `c-${tile.id}`]" :aria-labelledby="`room-title-${tile.id}`" tabindex="-1">
    <div class="inside">
      <a class="back" href="#home">回到格子</a>
      <div class="top">
        <header>
          <h2 :id="`room-title-${tile.id}`"><template v-for="(row, i) in tile.heading" :key="row"><br v-if="i" />{{ row }}</template></h2>
          <p class="lead">{{ tile.lead }}</p>
        </header>
        <div class="stage">
          <div v-show="!away" ref="pet" class="pet"><LumiSprite :pose="happy ? 'happy' : 'idle'" /></div>
          <component :is="stage" />
        </div>
      </div>
      <div class="facts">
        <section v-for="[name, text] in tile.facts" :key="name">
          <h3>{{ name }}</h3>
          <p>{{ text }}</p>
        </section>
      </div>
    </div>
    <a :class="['next', `c-${next.id}`]" :href="`#${next.id}`"><span>接着看</span>{{ next.heading.join(' ') }}</a>
  </article>
</template>
