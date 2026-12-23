<script setup lang="ts">
import DefaultTheme from 'vitepress/theme'
import { useData, inBrowser } from 'vitepress'
import { computed, watchEffect } from 'vue'
import ChineseLanding from '../components/ChineseLanding.vue'
import LumiSprite from '../components/landing/LumiSprite.vue'
import NotFound from './NotFound.vue'

const { lang, frontmatter, page } = useData()
watchEffect(() => {
  if (inBrowser) {
    document.cookie = `nf_lang=${lang.value}; expires=Mon, 1 Jan 2030 00:00:00 UTC; path=/`
  }
})

/** The part of the manual a page belongs to; style.css gives each its colour. */
const part = computed(() => page.value.relativePath.match(/user-manual\/([^/]+)\//)?.[1])
</script>

<template>
  <ChineseLanding v-if="frontmatter.landing === 'lumilio-zh'" />
  <DefaultTheme.Layout v-else :class="part && `part-${part}`">
    <template #doc-footer-before><LumiSprite class="page-lumi" /></template>
    <template #not-found><NotFound /></template>
  </DefaultTheme.Layout>
</template>
