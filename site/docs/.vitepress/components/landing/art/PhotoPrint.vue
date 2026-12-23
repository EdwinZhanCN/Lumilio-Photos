<script setup lang="ts">
/** A photo print with a white border, centred on (x, y) of the drawing it sits in. */
const props = defineProps<{ x: number, y: number, width: number, height: number, src: string, tilt: number }>()

const border = 8
const w = props.width + 2 * border
const h = props.height + 2 * border
</script>

<template>
  <g :transform="`translate(${x} ${y}) rotate(${tilt})`">
    <g class="lift">
      <rect :x="-w / 2 + 5" :y="-h / 2 + 7" :width="w" :height="h" rx="5" fill="var(--ink)" opacity=".18" />
      <rect :x="-w / 2" :y="-h / 2" :width="w" :height="h" rx="5" fill="#fff" />
      <image :href="`/images/landing/${src}.webp`" :x="-width / 2" :y="-height / 2" :width="width" :height="height" preserveAspectRatio="xMidYMid slice" />
    </g>
  </g>
</template>
