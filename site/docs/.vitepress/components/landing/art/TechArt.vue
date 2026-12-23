<script setup lang="ts">
import { layers } from '../tech'
import TechPlate from './TechPlate.vue'

const y = (i: number) => 52 + 48 * i
</script>

<template>
  <svg viewBox="0 0 347 276" preserveAspectRatio="xMidYMax meet" aria-hidden="true">
    <g v-for="i in [3, 2, 1, 0]" :key="i" :transform="`translate(112 ${y(i)})`">
      <TechPlate :class="['plate', `plate-${i}`]" :index="i" />
    </g>
    <g v-for="(layer, i) in layers" :key="layer.name" :transform="`translate(0 ${y(i)})`">
      <path d="M206 2h16" stroke="var(--ink)" stroke-width="2.5" stroke-linecap="round" />
      <text x="228" y="8" font-size="17" fill="var(--ink)">{{ layer.name }}</text>
    </g>
    <circle data-perch cx="112" cy="56" r="1" fill="none" />
  </svg>
</template>
