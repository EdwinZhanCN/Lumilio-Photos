<script setup lang="ts">
const commits = [
  { x: 52, y: 176, r: 25, src: 'fox-face' },
  { x: 178, y: 70, r: 38, src: 'lake-peak' },
  { x: 178, y: 176, r: 20, src: 'kingfisher-head' },
  { x: 300, y: 176, r: 25, src: 'lake-cabin' },
]
</script>

<template>
  <svg viewBox="0 0 347 236" preserveAspectRatio="xMidYMax meet" aria-hidden="true">
    <g fill="none" stroke="var(--ink)" stroke-width="7" stroke-linecap="round">
      <path d="M-300 176H650" />
      <path d="M52 176C96 176 88 70 140 70H214C262 70 252 176 300 176" />
      <path d="M52 176C90 176 96 218 140 218H650" />
    </g>
    <g v-for="(c, i) in commits" :key="c.src" :class="['commit', `commit-${i}`]">
      <circle :cx="c.x" :cy="c.y" :r="c.r + 6" fill="var(--ink)" />
      <clipPath :id="`landing-commit-${i}`"><circle :cx="c.x" :cy="c.y" :r="c.r" /></clipPath>
      <image :href="`/images/landing/${c.src}.webp`" :x="c.x - c.r" :y="c.y - c.r" :width="2 * c.r" :height="2 * c.r" :clip-path="`url(#landing-commit-${i})`" preserveAspectRatio="xMidYMid slice" />
    </g>
    <circle data-perch cx="252" cy="173" r="1" fill="none" />
  </svg>
</template>
