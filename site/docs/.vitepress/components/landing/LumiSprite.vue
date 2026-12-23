<script setup lang="ts">
import { poses, type Pose } from './lumi'

withDefaults(defineProps<{ pose?: Pose }>(), { pose: 'idle' })
</script>

<template>
  <svg viewBox="-1 -1 14 15" shape-rendering="crispEdges" aria-hidden="true">
    <path v-for="layer in poses[pose]" :key="layer.fill" :fill="layer.fill" :d="layer.d" />
  </svg>
</template>
