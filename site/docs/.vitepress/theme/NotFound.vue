<script setup lang="ts">
import { useData, withBase } from 'vitepress'
import { computed } from 'vue'
import LumiSprite from '../components/landing/LumiSprite.vue'

const { lang } = useData()
const text = computed(() => lang.value.startsWith('zh')
  ? { title: '这一页不在这儿', reason: '链接可能写错了，也可能这一页搬走了。', manual: '打开用户手册', manualLink: '/zh-cn/user-manual/', home: '回主页', homeLink: '/zh-cn/' }
  : { title: 'This page is not here', reason: 'The link may be wrong, or the page may have moved.', manual: 'Open the manual', manualLink: '/user-manual/introduction/', home: 'Go home', homeLink: '/' })
</script>

<template>
  <div class="lost">
    <div class="tile">
      <p class="code">404</p>
      <h1>{{ text.title }}</h1>
      <p>{{ text.reason }}</p>
      <p class="links">
        <a class="first" :href="withBase(text.manualLink)">{{ text.manual }}</a>
        <a :href="withBase(text.homeLink)">{{ text.home }}</a>
      </p>
      <LumiSprite pose="curious" />
    </div>
  </div>
</template>

<style scoped>
.lost { display: grid; place-items: center; padding: 48px 24px 96px; }
.tile {
  position: relative;
  width: 100%;
  max-width: 720px;
  min-height: 420px;
  overflow: hidden;
  padding: 36px 40px;
  border-radius: 14px;
  background: #2f2c3d;
  color: #ffe28a;
}
.code { font: 400 20px/1 var(--round); opacity: .75; }
h1 { margin: 14px 0 10px; font: 400 clamp(32px, 6vw, 52px)/1.2 var(--round); }
.links { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 24px; }
.links a { padding: 8px 18px; border-radius: 10px; background: #575270; color: #ffe28a; font-weight: 600; }
.links .first { background: #ffe28a; color: #2f2c3d; }
.links a:focus-visible { outline: 3px solid #fff; outline-offset: 2px; }
svg { position: absolute; right: 40px; bottom: -10px; width: 140px; height: 150px; }
</style>
