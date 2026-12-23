<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { reducedMotion, wait } from '../motion'
import { useStage } from '../stage'

const { active, cheer } = useStage()

interface Step {
  name: string
  count: string
  photos: string[]
}

const asks: { text: string, steps: Step[], confirm: string }[] = [
  {
    text: '把海边的照片挑出来，别要重复的',
    steps: [
      { name: '找“海边”', count: '18 个资源', photos: ['beach', 'beach-surf', 'beach-palms'] },
      { name: '去掉相似的', count: '剩 9 个', photos: ['beach', 'beach-surf'] },
      { name: '按画质取前 6 个', count: '剩 6 个', photos: ['beach'] },
    ],
    confirm: '创建相册「海边」并加入 6 个资源？',
  },
  {
    text: '有狐狸，但不要雪地里的',
    steps: [
      { name: '找“狐狸”', count: '12 个资源', photos: ['fox', 'fox-face'] },
      { name: '找“雪地”', count: '30 个资源', photos: ['fox', 'lake-peak'] },
      { name: '前一组减去后一组', count: '剩 5 个', photos: ['fox-face'] },
    ],
    confirm: '创建相册「狐狸」并加入 5 个资源？',
  },
  {
    text: '去年拍得最好的十张',
    steps: [
      { name: '筛出去年', count: '864 个资源', photos: ['lake', 'kingfisher', 'fox', 'beach'] },
      { name: '按画质排序', count: '864 个', photos: ['kingfisher', 'lake', 'beach'] },
      { name: '取前 10 个', count: '剩 10 个', photos: ['kingfisher', 'lake'] },
    ],
    confirm: '创建相册「去年最好的十张」并加入 10 个资源？',
  },
]

const current = ref(0)
/** Steps already shown; one more than there are means the confirmation is up. */
const shown = ref(asks[0].steps.length + 1)
const answer = ref('')
let turn = 0

async function ask(i: number) {
  const mine = ++turn
  current.value = i
  answer.value = ''
  const last = asks[i].steps.length + 1
  if (reducedMotion()) {
    shown.value = last
    return
  }
  for (shown.value = 0; shown.value < last; shown.value += 1) {
    await wait(520)
    if (mine !== turn) return
  }
}

function decide(yes: boolean) {
  answer.value = yes ? '已应用。相册建好了。' : '已取消。什么都没改。'
  cheer()
}

watch(active, async (isActive) => {
  const mine = ++turn
  if (!isActive || reducedMotion()) return
  await wait(400)
  if (mine === turn) await ask(0)
})
onBeforeUnmount(() => { turn += 1 })
</script>

<template>
  <div class="chips" role="group" aria-label="示例问题">
    <button v-for="(item, i) in asks" :key="item.text" type="button" :aria-pressed="i === current" @click="ask(i)">{{ item.text }}</button>
  </div>
  <div class="chat" aria-live="polite">
    <p :key="current" class="mine">{{ asks[current].text }}</p>
    <div v-for="step in asks[current].steps.slice(0, shown)" :key="`${current} ${step.name}`" class="step">
      <span><img v-for="photo in step.photos" :key="photo" :src="`/images/landing/${photo}.webp`" alt="" loading="lazy" /></span>
      {{ step.name }}
      <b>{{ step.count }}</b>
    </div>
    <div v-if="shown > asks[current].steps.length" class="confirm">
      <p>{{ answer || asks[current].confirm }}</p>
      <div v-if="!answer">
        <button type="button" @click="decide(true)">确认</button>
        <button type="button" @click="decide(false)">取消</button>
      </div>
    </div>
  </div>
  <p class="say">这里的数量是演示用的。</p>
</template>
