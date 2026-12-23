<script setup lang="ts">
import LumiSprite from '../LumiSprite.vue'

/**
 * The server and the machine Lumi lives in. `lumi` is at home, `away` has its
 * light off, and `empty` keeps the light on for the Lumi that stands in front
 * of the drawing.
 */
defineProps<{ inside: 'lumi' | 'empty' | 'away' }>()
</script>

<template>
  <svg :class="['machine', inside]" viewBox="0 0 347 196" preserveAspectRatio="xMidYMax meet" aria-hidden="true">
    <path d="M-300 178h950v60H-300z" fill="var(--deep)" />
    <rect x="26" y="112" width="96" height="66" rx="9" fill="var(--lite)" />
    <path d="M38 126h72M38 145h72M38 164h72" stroke="var(--bg)" stroke-width="10" stroke-linecap="round" />
    <circle cx="106" cy="126" r="3" fill="#FFD84A" />
    <circle cx="106" cy="145" r="3" fill="#58EAB2" />
    <circle cx="106" cy="164" r="3" fill="#58EAB2" />
    <rect x="188" y="30" width="134" height="148" rx="16" fill="var(--lite)" />
    <circle class="light" cx="255" cy="96" r="52" stroke="var(--bg)" stroke-width="6" />
    <path class="cushion-side" d="M229 130C229 125 233 123 239 123H271C277 123 281 125 281 130V133C281 138 277 140 271 140H239C233 140 229 138 229 133z" />
    <path class="cushion" d="M229 130C229 125 233 123 239 123H271C277 123 281 125 281 130 281 134 277 135 271 135H239C233 135 229 134 229 130z" />
    <path d="M206 162h56" stroke="var(--bg)" stroke-width="6" stroke-linecap="round" />
    <circle class="power" cx="302" cy="162" r="5" />
    <g class="guest"><LumiSprite x="221.4" y="58" width="67.2" height="72" /></g>
    <path class="trail" d="M84 98C100 40 150 24 190 62" fill="none" stroke="#FFD84A" stroke-width="5" stroke-linecap="round" stroke-dasharray=".1 11.9" />
    <circle data-perch cx="255" cy="130" r="1" fill="none" />
  </svg>
</template>
