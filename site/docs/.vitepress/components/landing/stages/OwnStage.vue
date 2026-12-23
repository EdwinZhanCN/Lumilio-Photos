<script setup lang="ts">
import { ref } from 'vue'
import { flip } from '../motion'
import { useStage } from '../stage'

const { cheer } = useStage()

const photos = [
  ['lake', '湖边木屋.jpg'],
  ['fox-face', '抬头的狐狸.jpg'],
  ['beach', '海边日出.jpg'],
  ['kingfisher-head', '翠鸟.jpg'],
  ['camera', '旧相机.jpg'],
  ['lake-peak', '远山.jpg'],
]
const wall = ref(false)
const box = ref<HTMLElement | null>(null)

async function look(asWall: boolean) {
  if (asWall === wall.value) return
  await flip(box.value, () => { wall.value = asWall })
  cheer()
}
</script>

<template>
  <div class="segments" role="group" aria-label="换一种看法">
    <button type="button" :aria-pressed="!wall" @click="look(false)">在文件夹里看</button>
    <button type="button" :aria-pressed="wall" @click="look(true)">在流明集里看</button>
  </div>
  <div ref="box" :class="['files', { wall }]">
    <b>照片 / 2025 年</b>
    <figure v-for="[src, name] in photos" :key="src" data-flip>
      <img :src="`/images/landing/${src}.webp`" alt="" loading="lazy" />
      <figcaption>{{ name }}</figcaption>
    </figure>
  </div>
  <p class="say" aria-live="polite">{{ wall ? '在流明集里是照片墙，原件还在原来的位置。' : '在文件夹里，它们就是六个普通文件。' }}</p>
</template>
