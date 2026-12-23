<script setup lang="ts">
import { ref } from 'vue'
import { useStage } from '../stage'

const { cheer } = useStage()

const commands = [
  'git clone https://github.com/EdwinZhanCN/Lumilio-Photos.git',
  'cd Lumilio-Photos',
  'docker compose -f deploy/compose/dev.compose.yml up -d --build',
].join('\n')
const steps = [
  ['打开网页', '浏览器访问 http://服务器的 IP:6680。'],
  ['创建管理员', '第一个账户管理整台服务器。'],
  ['创建主资源库', '照片以后就放在这里。'],
  ['添加照片', '把文件或文件夹拖进网页。'],
]
const label = ref('复制')
const code = ref<HTMLElement | null>(null)

async function copy() {
  try {
    await navigator.clipboard.writeText(commands)
    label.value = '已复制'
    cheer()
  } catch {
    // No clipboard access (plain HTTP, or refused): select the commands instead.
    if (code.value) getSelection()?.selectAllChildren(code.value)
    label.value = '已选中'
  }
  setTimeout(() => { label.value = '复制' }, 1800)
}
</script>

<template>
  <div class="commands">
    <h3>安装</h3>
    <button type="button" @click="copy">{{ label }}</button>
    <pre><code ref="code">{{ commands }}</code></pre>
  </div>
  <div class="steps">
    <h3>使用</h3>
    <ol>
      <li v-for="[name, text] in steps" :key="name"><b>{{ name }}</b><span>{{ text }}</span></li>
    </ol>
  </div>
  <div class="links">
    <a class="go" href="/zh-cn/user-manual/">用户手册</a>
    <a href="https://github.com/EdwinZhanCN/Lumilio-Photos" target="_blank" rel="noreferrer">GitHub 源码</a>
    <a href="/">English</a>
  </div>
  <p class="note">手册写的还是上一版，界面会有出入。</p>
</template>
