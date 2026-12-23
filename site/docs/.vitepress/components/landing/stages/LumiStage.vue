<script setup lang="ts">
import { ref } from 'vue'
import LumiArt from '../art/LumiArt.vue'
import { useStage } from '../stage'

const { cheer, setAway } = useStage()

const results = [
  { photo: 'beach', name: '图像语义分析', text: '海边，日出，沙滩' },
  { photo: 'portrait', name: '人物识别', text: '同一个人归成一组' },
  { photo: 'camera', name: 'OCR文字识别', text: 'CANON LENS' },
  { photo: 'kingfisher', name: 'BioCLIP物种识别', text: '普通翠鸟' },
]
const home = ref(true)

function set(isHome: boolean) {
  if (isHome === home.value) return
  home.value = isHome
  setAway(!isHome)
  if (isHome) cheer()
}
</script>

<template>
  <div class="segments" role="group" aria-label="Lumi 在不在">
    <button type="button" :aria-pressed="home" @click="set(true)">Lumi 在家</button>
    <button type="button" :aria-pressed="!home" @click="set(false)">Lumi 出门了</button>
  </div>
  <div :class="['den', 'c-lumi', { away: !home }]"><LumiArt :inside="home ? 'lumi' : 'sign'" /></div>
  <ul class="known">
    <li v-for="result in results" :key="result.name">
      <img :src="`/images/landing/${result.photo}.webp`" alt="" loading="lazy" />
      <b>{{ result.name }}</b>
      <span>{{ home ? result.text : '先空着，等它回来' }}</span>
    </li>
  </ul>
  <p class="say" aria-live="polite">{{ home ? '照片在自己家的局域网里送过去，结果送回来。' : '导入、浏览和整理照常，只是暂时不认新照片。' }}</p>
</template>
