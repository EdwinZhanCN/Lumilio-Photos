<script setup lang="ts">
import { computed } from 'vue'
import { layers } from '../tech'

/** One layer of the taken-apart machine: an isometric plate 192 wide, centred on its top face. */
const props = defineProps<{ index: number }>()
const layer = computed(() => layers[props.index])
</script>

<template>
  <g>
    <path d="M-96 0L0 44V57L-96 13z" :fill="layer.side" />
    <path d="M96 0L0 44V57L96 13z" :fill="layer.side" />
    <path d="M96 0L0 44V57L96 13z" fill="#2B2140" opacity=".16" />
    <path d="M0-44L96 0 0 44-96 0z" :fill="layer.top" />
    <g v-if="index === 0" fill="none" stroke="#2B2140" stroke-width="3.4">
      <ellipse cx="-14" cy="0" rx="26" ry="14" />
      <ellipse cx="14" cy="0" rx="26" ry="14" />
    </g>
    <g v-else-if="index === 1" fill="#2B2140">
      <path d="M-34 4L0-12 36 6M0-12L4 16" fill="none" stroke="#2B2140" stroke-width="3.4" />
      <ellipse cx="-34" cy="4" rx="6" ry="4" />
      <ellipse cx="0" cy="-12" rx="6" ry="4" />
      <ellipse cx="36" cy="6" rx="6" ry="4" />
      <ellipse cx="4" cy="16" rx="6" ry="4" />
    </g>
    <path v-else-if="index === 2" d="M-40 0L0-18 40 0 0 18zM-20-9L20 9" fill="none" stroke="#2B2140" stroke-width="3.4" stroke-linejoin="round" />
    <path v-else d="M-46 0h.1M-30 8h.1M-22-6h.1M-10 3h.1M2-14h.1M6 12h.1M16-2h.1M24 8h.1M34-6h.1M46 2h.1M-4 24h.1" stroke="#2B2140" stroke-width="7" stroke-linecap="round" />
  </g>
</template>
