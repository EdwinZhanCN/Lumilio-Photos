<script setup lang="ts">
import { ref } from 'vue'
import { flip } from '../motion'
import { useStage } from '../stage'

const { cheer } = useStage()

/** `order` is where a photo sits while everything is still mixed together. */
const events = [
  { date: '10 月 1 日至 4 日', photos: [{ src: 'beach', order: 2 }, { src: 'beach-surf', order: 7 }, { src: 'beach-palms', order: 4 }] },
  { date: '11 月 8 日至 9 日', photos: [{ src: 'lake', order: 8 }, { src: 'lake-cabin', order: 1 }, { src: 'lake-peak', order: 6 }] },
  { date: '12 月 20 日', photos: [{ src: 'fox', order: 3 }, { src: 'fox-face', order: 9 }, { src: 'kingfisher', order: 5 }] },
]
const sorted = ref(false)
const box = ref<HTMLElement | null>(null)

async function toggle() {
  await flip(box.value, () => { sorted.value = !sorted.value })
  cheer()
}
</script>

<template>
  <button type="button" class="go" @click="toggle">{{ sorted ? '重新打乱' : '归到一起' }}</button>
  <div ref="box" :class="['events', { sorted }]">
    <section v-for="event in events" :key="event.date">
      <h4>{{ event.date }}</h4>
      <img v-for="photo in event.photos" :key="photo.src" data-flip :src="`/images/landing/${photo.src}.webp`" alt="" loading="lazy" :style="{ order: photo.order }" />
    </section>
  </div>
  <p class="say" aria-live="polite">{{ sorted ? '三次出门，三个事件。标题就是日期。' : '刚导入时，九张照片混在一起。' }}</p>
</template>
