<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import TechPlate from '../art/TechPlate.vue'
import { reducedMotion, wait } from '../motion'
import { layers } from '../tech'
import { useStage } from '../stage'

const { active, cheer } = useStage()

const picked = ref(0)
/** How far the machine is taken apart, 0 to 100. */
const spread = ref(100)
let turn = 0

const shift = (i: number) => ({ transform: `translateY(${(1 - spread.value / 100) * (1.5 - i) * 50}px)` })

function pick(i: number) {
  picked.value = i
  cheer()
}

watch(active, async (isActive) => {
  const mine = ++turn
  if (!isActive || reducedMotion()) return
  spread.value = 0
  await wait(750)
  if (mine === turn) spread.value = 100
})
onBeforeUnmount(() => { turn += 1 })
</script>

<template>
  <div class="rig">
    <div>
      <svg viewBox="0 0 224 330" aria-hidden="true">
        <g v-for="i in [3, 2, 1, 0]" :key="i" :transform="`translate(112 ${60 + 64 * i})`">
          <TechPlate :class="['plate', { dim: i !== picked }]" :index="i" :style="shift(i)" @click="pick(i)" />
        </g>
      </svg>
      <label for="landing-spread">拆开<input id="landing-spread" v-model.number="spread" type="range" min="0" max="100" /></label>
    </div>
    <div class="layers" role="group" aria-label="四层技术">
      <button v-for="(layer, i) in layers" :key="layer.name" type="button" :aria-pressed="i === picked" @click="pick(i)">
        <i :style="{ background: layer.top }" />
        <span>{{ layer.name }}</span>
        <small>{{ layer.origin }}</small>
      </button>
    </div>
  </div>
  <p class="say long" aria-live="polite">{{ layers[picked].text }}</p>
</template>
