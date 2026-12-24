<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Activity, Check, Globe, Pencil, Plus, RefreshCw, Trash2, TriangleAlert } from 'lucide-vue-next'
import { api, bytes, dashboard, errorText, notify, refresh } from './api'
import type { ProxySubscription, ProxySubscriptionList } from './models'
import { ask } from './confirm'

const BUILTIN_PROXY = 'socks5://127.0.0.1:17890'
const items = ref<ProxySubscription[]>([])
const managed = ref(false)
const current = ref('')
const loading = ref(true)
const busy = ref('')
const editing = ref('')
const form = ref({ name: '', url: '' })
const formError = ref('')

const localProxy = computed(() => isBuiltinProxy(dashboard.value?.telegram.proxy_url))

function isBuiltinProxy(raw?: string) {
  if (!raw) return false
  try {
    const u = new URL(raw)
    return u.protocol === 'socks5:' && u.hostname === '127.0.0.1' && u.port === '17890'
  } catch {
    return false
  }
}

function shortUrl(raw: string) {
  try {
    const u = new URL(raw)
    return `${u.protocol}//${u.host}${u.pathname.length > 1 ? '/…' : ''}`
  } catch {
    return '订阅链接已保存'
  }
}

function used(sub: ProxySubscription) {
  return (sub.upload || 0) + (sub.download || 0)
}

function usageText(sub: ProxySubscription) {
  if (!sub.total) return '机场未提供流量信息'
  return `${bytes(used(sub))} / ${bytes(sub.total)}`
}

function usagePct(sub: ProxySubscription) {
  if (!sub.total) return 0
  return Math.min(100, (used(sub) / sub.total) * 100)
}

function expiryText(sub: ProxySubscription) {
  if (!sub.expire) return '机场未提供到期时间'
  const date = new Date(sub.expire * 1000)
  const days = Math.ceil((sub.expire * 1000 - Date.now()) / 86400000)
  if (days < 0) return `已过期（${date.toLocaleDateString('zh-CN')}）`
  return `${date.toLocaleDateString('zh-CN')} · 剩余 ${days} 天`
}

function updatedText(sub: ProxySubscription) {
  if (!sub.updated_at) return '尚未更新'
  return new Date(sub.updated_at * 1000).toLocaleString('zh-CN', { hour12: false })
}

async function load() {
  loading.value = true
  try {
    const res = await api<ProxySubscriptionList>('proxy/subscriptions')
    items.value = res.items || []
    managed.value = Boolean(res.managed)
    current.value = res.current || ''
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    loading.value = false
  }
}

onMounted(load)

function resetForm() {
  editing.value = ''
  form.value = { name: '', url: '' }
  formError.value = ''
}

function beginEdit(item: ProxySubscription) {
  editing.value = item.id
  form.value = { name: item.name, url: item.url }
  formError.value = ''
}

async function submit() {
  if (busy.value) return
  const name = form.value.name.trim()
  const raw = form.value.url.trim()
  if (!name) {
    formError.value = '请输入订阅名称'
    return
  }
  if (!/^https?:\/\//i.test(raw)) {
    formError.value = '请输入 http 或 https 订阅链接'
    return
  }
  busy.value = 'save'
  formError.value = ''
  try {
    const result = editing.value
      ? await api<ProxySubscription>(`proxy/subscriptions/${encodeURIComponent(editing.value)}`, 'PUT', { name, url: raw })
      : await api<ProxySubscription>('proxy/subscriptions', 'POST', { name, url: raw })
    if (result.last_error) notify(result.last_error, true)
    else notify(editing.value ? '订阅已更新' : '订阅已添加')
    resetForm()
    await load()
    await refresh()
  } catch (e) {
    formError.value = errorText(e)
  } finally {
    busy.value = ''
  }
}

async function remove(item: ProxySubscription) {
  if (!await ask(`确定删除订阅“${item.name}”？本机缓存的节点文件也会被移除。`)) return
  busy.value = `delete:${item.id}`
  try {
    await api(`proxy/subscriptions/${encodeURIComponent(item.id)}`, 'DELETE')
    if (editing.value === item.id) resetForm()
    notify('订阅已删除')
    await load()
    await refresh()
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}

async function activate(item: ProxySubscription) {
  busy.value = `activate:${item.id}`
  try {
    await api(`proxy/subscriptions/${encodeURIComponent(item.id)}/activate`, 'POST')
    notify(`已切换到“${item.name}”`)
    await load()
    await refresh()
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}

async function refreshOne(item: ProxySubscription) {
  busy.value = `refresh:${item.id}`
  try {
    await api(`proxy/subscriptions/${encodeURIComponent(item.id)}/refresh`, 'POST')
    notify('订阅节点与流量已更新')
    await load()
    await refresh()
  } catch (e) {
    notify(errorText(e), true)
    await load()
  } finally {
    busy.value = ''
  }
}

async function useBuiltin() {
  busy.value = 'builtin'
  try {
    await api('telegram/proxy', 'PUT', { proxy_url: BUILTIN_PROXY })
    await refresh()
    notify('下载器已切换到内置代理')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}
</script>
<template>
  <section class="panel stack">
    <div class="row split" style="align-items:flex-start">
      <div>
        <h2 class="heading-with-icon"><Globe />机场订阅与地区切换</h2>
        <small>可保存多个机场订阅；节点由内置 mihomo 按地区分组，切换后立即生效。修改订阅无需重启套件。</small>
      </div>
      <RouterLink class="button" to="/proxy"><Activity />打开节点面板</RouterLink>
    </div>

    <div v-if="!managed" class="notice warn">
      <TriangleAlert />
      <span>内置代理控制接口尚未启动。请先在套件安装向导中填入订阅并重启套件，或添加订阅后重启套件。</span>
    </div>
    <div v-if="items.length && !localProxy" class="notice warn">
      <TriangleAlert />
      <span>下载器当前没有使用内置代理（应为 socks5://127.0.0.1:17890）。</span>
      <button type="button" class="push" :disabled="!!busy" @click="useBuiltin">启用内置代理</button>
    </div>

    <form class="stack" @submit.prevent="submit">
      <div class="grid2">
        <label>订阅名称
          <input v-model.trim="form.name" maxlength="40" placeholder="例如：机场 A" autocomplete="off">
        </label>
        <label>订阅链接
          <input v-model.trim="form.url" type="url" placeholder="https://example.com/clash-subscription" autocomplete="off">
        </label>
      </div>
      <p v-if="formError" class="danger" role="alert">{{ formError }}</p>
      <div class="row">
        <button class="primary" :disabled="!!busy">
          <Check v-if="editing" /><Plus v-else />
          {{ editing ? '保存修改' : busy === 'save' ? '正在获取节点…' : '添加订阅' }}
        </button>
        <button v-if="editing" type="button" :disabled="!!busy" @click="resetForm">取消编辑</button>
        <small>支持 Clash YAML 订阅。订阅链接加密保存在应用数据库，节点文件仅保存在本机。</small>
      </div>
    </form>

    <div v-if="loading" class="inset"><small>正在读取订阅…</small></div>
    <div v-else-if="!items.length" class="inset stack tight">
      <strong>还没有保存机场订阅</strong>
      <small>在上方填写订阅名称和链接后点击“添加订阅”。首次添加会拉取节点并写入内置代理配置。</small>
    </div>
    <article v-for="item in items" :key="item.id" class="inset stack">
      <div class="row split">
        <div class="stack tight">
          <strong>{{ item.name }}</strong>
          <small class="mono">{{ shortUrl(item.url) }}</small>
        </div>
        <span class="pill" :class="item.active ? 'completed' : ''">
          {{ item.active ? '当前使用' : item.node_count ? '待切换' : '节点未就绪' }}
        </span>
      </div>
      <div class="row" style="gap:6px;flex-wrap:wrap">
        <span v-for="region in item.regions" :key="region" class="pill">{{ region }}</span>
        <span class="pill">节点 {{ item.node_count || 0 }}</span>
      </div>
      <div class="stack tight">
        <div class="row split">
          <small>流量使用</small>
          <small>{{ usageText(item) }}</small>
        </div>
        <progress v-if="item.total" :value="usagePct(item)" max="100"></progress>
        <small>{{ expiryText(item) }} · 最近更新 {{ updatedText(item) }}</small>
      </div>
      <p v-if="item.last_error" class="danger">{{ item.last_error }}</p>
      <div class="row">
        <button type="button" :disabled="!!busy || item.active" @click="activate(item)">
          <Check />{{ item.active ? '当前使用' : '设为当前' }}
        </button>
        <button type="button" :disabled="!!busy" @click="refreshOne(item)">
          <RefreshCw />{{ busy === `refresh:${item.id}` ? '更新中…' : '更新节点' }}
        </button>
        <button type="button" :disabled="!!busy" @click="beginEdit(item)">
          <Pencil />编辑
        </button>
        <button type="button" class="danger" :disabled="!!busy" @click="remove(item)">
          <Trash2 />删除
        </button>
      </div>
    </article>
    <small v-if="current" class="muted">当前节点选择：{{ current }}。地区/具体节点切换请在“代理面板”中完成。</small>
  </section>
</template>
