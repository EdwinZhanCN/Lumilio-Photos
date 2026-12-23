<script setup lang="ts">
import { ref } from 'vue'
import { useStage } from '../stage'

const { cheer } = useStage()

const command = 'git clone https://github.com/EdwinZhanCN/Lumilio-Photos.git'
const label = ref('复制')
const code = ref<HTMLElement | null>(null)

async function copy() {
  try {
    await navigator.clipboard.writeText(command)
    label.value = '已复制'
    cheer()
  } catch {
    // No clipboard access (plain HTTP, or refused): select the command instead.
    if (code.value) getSelection()?.selectAllChildren(code.value)
    label.value = '已选中'
  }
  setTimeout(() => { label.value = '复制' }, 1800)
}
</script>

<template>
  <div class="clone">
    <code ref="code">{{ command }}</code>
    <button type="button" @click="copy">{{ label }}</button>
  </div>
  <ul class="folders">
    <li><b>server</b><span>Go 写的服务器，一个进程加一个 SQLite 目录</span></li>
    <li><b>client</b><span>TSX 界面，加上 Rust 写的重活</span></li>
    <li><b>docs</b><span>架构、设计和还没做完的计划</span></li>
  </ul>
  <div class="links">
    <a class="go" href="https://github.com/EdwinZhanCN/Lumilio-Photos" target="_blank" rel="noreferrer">在 GitHub 上看源码</a>
    <a href="/zh-cn/user-manual/introduction/">用户手册</a>
    <a href="/">English</a>
  </div>
</template>
