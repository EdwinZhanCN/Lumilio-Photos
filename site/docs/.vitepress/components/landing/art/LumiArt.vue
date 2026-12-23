<script setup lang="ts">
import LumiSprite from '../LumiSprite.vue'

/** Who is in the window: Lumi, nobody (Lumi stands in front of it), or a sign saying it is out. */
defineProps<{ inside: 'lumi' | 'empty' | 'sign' }>()
</script>

<template>
  <svg viewBox="0 0 347 196" preserveAspectRatio="xMidYMax meet" aria-hidden="true">
    <path d="M-300 178h950v60H-300z" fill="var(--deep)" />
    <rect x="26" y="112" width="96" height="66" rx="9" fill="var(--lite)" />
    <path d="M38 126h72M38 145h72M38 164h72" stroke="var(--bg)" stroke-width="10" stroke-linecap="round" />
    <circle cx="106" cy="126" r="3" fill="#FFD84A" />
    <circle cx="106" cy="145" r="3" fill="#58EAB2" />
    <circle cx="106" cy="164" r="3" fill="#58EAB2" />
    <rect x="188" y="30" width="134" height="148" rx="16" fill="var(--lite)" />
    <circle cx="255" cy="96" r="52" fill="#FFD84A" stroke="var(--bg)" stroke-width="6" />
    <path d="M212 126a52 52 0 0 0 86 0z" fill="#F2B632" />
    <path d="M206 162h56" stroke="var(--bg)" stroke-width="6" stroke-linecap="round" />
    <circle cx="302" cy="162" r="5" fill="#58EAB2" />
    <LumiSprite v-if="inside === 'lumi'" x="221.4" y="65" width="67.2" height="72" />
    <g v-else-if="inside === 'sign'">
      <path d="M255 46l-26 34h52z" fill="none" stroke="#2B2140" stroke-width="2.5" stroke-linejoin="round" />
      <rect x="220" y="80" width="70" height="32" rx="5" fill="#fff" />
      <text x="255" y="102" font-size="17" fill="#2B2140" text-anchor="middle">出门了</text>
    </g>
    <path class="trail" d="M84 98C100 40 150 24 190 62" fill="none" stroke="#FFD84A" stroke-width="5" stroke-linecap="round" stroke-dasharray=".1 11.9" />
    <circle data-perch cx="255" cy="137" r="1" fill="none" />
  </svg>
</template>
