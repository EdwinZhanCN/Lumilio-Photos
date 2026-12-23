<script setup lang="ts">
import PhotoPrint from './PhotoPrint.vue'
</script>

<template>
  <svg viewBox="0 0 586 372" preserveAspectRatio="xMidYMax meet" aria-hidden="true">
    <path d="M40 150q0-16 16-16h118q9 0 14 8l12 18h330q16 0 16 16v230H40z" fill="var(--deep)" />
    <PhotoPrint class="p1" :x="158" :y="140" :width="226" :height="152" src="lake" :tilt="-9" />
    <PhotoPrint class="p2" :x="430" :y="146" :width="232" :height="154" src="beach" :tilt="8" />
    <PhotoPrint class="p3" :x="296" :y="98" :width="138" :height="138" src="fox-face" :tilt="-2" />
    <PhotoPrint class="p4" :x="520" :y="232" :width="104" :height="104" src="kingfisher-head" :tilt="15" />
    <path d="M16 254q-2-18 16-18h522q18 0 16 18l-14 160H30z" fill="var(--lite)" />
    <path d="M16 254q-2-18 16-18h522q18 0 16 18l-1 6q-2-14-16-14H33q-14 0-16 14z" fill="#fff" opacity=".55" />
    <rect x="52" y="284" width="212" height="50" rx="10" fill="#fff" />
    <text x="72" y="317" font-size="21" fill="var(--ink)">照片 / 2025 年</text>
    <circle data-perch cx="424" cy="237" r="1" fill="none" />
  </svg>
</template>
