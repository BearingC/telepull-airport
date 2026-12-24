<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ExternalLink, TriangleAlert } from 'lucide-vue-next'
import { api, appUrl, errorText, notify } from './api'
import type { ProxyStatus } from './models'

const status = ref<ProxyStatus>()
const loading = ref(true)
const panelUrl = appUrl('clash/')

onMounted(async () => {
  try {
    status.value = await api<ProxyStatus>('proxy/status')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    loading.value = false
  }
})
</script>
<template>
  <div class="stack">
    <div class="page-head">
      <div>
        <span class="eyebrow">群晖套件 · 内置代理</span>
        <h2>代理面板</h2>
      </div>
      <a class="button" :href="panelUrl" target="_blank" rel="noopener"><ExternalLink />新窗口打开</a>
    </div>

    <div v-if="!loading && !status?.managed" class="notice warn">
      <TriangleAlert />
      <span>内置代理控制接口尚未启动。请先在“系统设置 → 网络与代理”添加订阅，并按提示重启套件。</span>
      <RouterLink class="button push" to="/settings">前往网络与代理</RouterLink>
    </div>

    <section v-if="loading || status?.managed" class="panel proxy-panel">
      <div v-if="loading" class="inset"><small>正在连接内置代理…</small></div>
      <iframe v-else class="proxy-frame" :src="panelUrl" title="代理面板" allow="clipboard-write"></iframe>
    </section>

    <small>
      面板由内置 mihomo 提供，可在其中切换机场订阅、地区和具体节点，查看节点延迟、流量与连接信息；选择会自动保存。
      订阅链接、流量和到期时间请在“系统设置 → 网络与代理”中管理。
    </small>
  </div>
</template>
<style scoped>
.proxy-panel {
  padding: 0;
  overflow: hidden;
}
.proxy-frame {
  display: block;
  width: 100%;
  height: calc(100vh - 235px);
  min-height: 720px;
  border: 0;
  background: #0b0f14;
}
</style>
