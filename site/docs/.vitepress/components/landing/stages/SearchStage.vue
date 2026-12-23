<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { flip, reducedMotion, wait } from '../motion'
import { useStage } from '../stage'

const { active, cheer } = useStage()

interface Query {
  text: string
  hits: string[]
  why: string
  say: string
}

const photos = ['fox-face', 'beach', 'portrait', 'lake', 'kingfisher', 'camera', 'lake-cabin', 'beach-surf', 'lake-peak']
const queries: Query[] = [
  { text: '水边那只翠鸟', hits: ['kingfisher'], why: '像这句话', say: '按画面找到，BioCLIP物种识别还能告诉你这是普通翠鸟。' },
  { text: '湖边的木屋', hits: ['lake', 'lake-cabin'], why: '像这句话', say: '一张远景，一张近景，都是它。' },
  { text: 'Canon Lens', hits: ['camera'], why: '照片里有这行字', say: '镜头上的字被 OCR文字识别读出来了。' },
  { text: '毛茸茸的动物', hits: ['fox-face'], why: '像这句话', say: '文件名里没写毛茸茸，按画面就能找到。' },
]

const current = ref(0)
const shown = ref(queries[0])
const typed = ref(queries[0].text)
const box = ref<HTMLElement | null>(null)
let turn = 0

const isHit = (photo: string) => shown.value.hits.includes(photo)

async function ask(i: number) {
  const mine = ++turn
  const query = queries[i]
  current.value = i
  if (!reducedMotion()) {
    for (let n = 1; n < query.text.length; n += 1) {
      typed.value = query.text.slice(0, n)
      await wait(45)
      if (mine !== turn) return
    }
  }
  typed.value = query.text
  await flip(box.value, () => { shown.value = query })
  cheer()
}

watch(active, async (isActive) => {
  const mine = ++turn
  if (!isActive || reducedMotion()) return
  await wait(650)
  if (mine === turn) await ask(0)
})
onBeforeUnmount(() => { turn += 1 })
</script>

<template>
  <div class="ask">
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" aria-hidden="true">
      <circle cx="10" cy="10" r="6" />
      <path d="M15 15l5 5" />
    </svg>
    <span>{{ typed }}</span>
  </div>
  <div class="chips" role="group" aria-label="示例搜索">
    <button v-for="(query, i) in queries" :key="query.text" type="button" :aria-pressed="i === current" @click="ask(i)">{{ query.text }}</button>
  </div>
  <div ref="box" class="results">
    <figure v-for="photo in photos" :key="photo" data-flip :class="isHit(photo) ? 'hit' : 'miss'">
      <img :src="`/images/landing/${photo}.webp`" alt="" loading="lazy" />
      <figcaption v-if="isHit(photo)">{{ shown.why }}</figcaption>
    </figure>
  </div>
  <p class="say" aria-live="polite">{{ shown.say }}</p>
</template>
