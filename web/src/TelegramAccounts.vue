<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  CircleUserRound, Check, Crown, LogOut, Plus, QrCode, RefreshCw, ShieldCheck, Smartphone, Trash2, TriangleAlert, X,
} from 'lucide-vue-next'
import { api, connected, errorText, notify, onPush, post, repeat, when } from './api'
import type { TelegramAccount, TelegramAccountList } from './models'
import { ask } from './confirm'
import QR from './QR.vue'
import TwoFactor from './TwoFactor.vue'

const accounts = ref<TelegramAccount[]>([])
const poolEnabled = ref(true)
const primaryOnline = ref(false)
const primaryDual = ref(false)
const loading = ref(false)
const busy = ref('')
const pageError = ref('')

const showAdd = ref(false)
const addName = ref('')
const addError = ref('')

const login = ref(false)
const loginBusy = ref(false)
const loginNamespace = ref('')
const loginAccountName = ref('')
const qr = ref('')
const waiting = ref('')
const input = ref('')
const choices = ref<string[]>([])
const remaining = ref(0)
const prompts: Record<string, string> = { phone: '手机号（含国家区号）', code: 'Telegram 验证码', password: '两步验证云密码', account: '选择 Desktop 账号' }

const primary = computed(() => accounts.value.find(a => a.primary))
const extras = computed(() => accounts.value.filter(a => !a.primary))
const pooledExtras = computed(() => extras.value.filter(a => a.enabled && a.in_pool).length)
const needsRebind = computed(() => extras.value.some(a => a.enabled && Boolean(a.online) !== Boolean(a.in_pool)))

function applyAccounts(res: TelegramAccountList) {
  accounts.value = res.items || []
  poolEnabled.value = Boolean(res.pool_enabled)
  primaryOnline.value = Boolean(res.primary_online)
  primaryDual.value = Boolean(res.primary_dual)
}

async function loadAccounts(refresh = false) {
  loading.value = true
  pageError.value = ''
  try {
    const res = await api<TelegramAccountList>('telegram/accounts' + (refresh ? '?refresh=1' : ''))
    applyAccounts(res)
  } catch (e) {
    pageError.value = errorText(e)
  } finally {
    loading.value = false
  }
}

onMounted(() => { void loadAccounts(true) })

function initial(value?: string) {
  return ((value || 'T').trim()[0] || 'T').toUpperCase()
}

function openAdd() {
  addError.value = ''
  addName.value = ''
  showAdd.value = true
}

function clearLogin() {
  login.value = false
  loginBusy.value = false
  loginNamespace.value = ''
  loginAccountName.value = ''
  qr.value = ''
  waiting.value = ''
  input.value = ''
  choices.value = []
}

async function beginLogin(namespace: string, name: string, method: string) {
  if (login.value) return
  if (!connected.value) {
    notify('实时连接已断开，请等待恢复后重试', true)
    return
  }
  login.value = true
  loginBusy.value = true
  loginNamespace.value = namespace
  loginAccountName.value = name
  qr.value = ''
  waiting.value = ''
  input.value = ''
  choices.value = []
  remaining.value = 180
  try {
    await post('telegram/login/' + method, { namespace })
  } catch (e) {
    clearLogin()
    notify(errorText(e), true)
    await loadAccounts(false)
  } finally {
    loginBusy.value = false
  }
}

async function createAndLogin(method: string) {
  if (busy.value || login.value) return
  const name = addName.value.trim()
  if (!name) {
    addError.value = '请输入账号名称'
    return
  }
  busy.value = 'create'
  addError.value = ''
  try {
    const acc = await api<TelegramAccount>('telegram/accounts', 'POST', { name })
    addName.value = ''
    showAdd.value = false
    busy.value = ''
    await beginLogin(acc.namespace, acc.name, method)
  } catch (e) {
    addError.value = errorText(e)
    notify(addError.value, true)
  } finally {
    if (busy.value === 'create') busy.value = ''
  }
}

async function cancelLogin() {
  if (!login.value) return
  clearLogin()
  try {
    await post('telegram/login/cancel')
  } catch { /* 登录流程可能已自行结束 */ }
  await loadAccounts(false)
}

function cancelLoginQuietly() {
  if (login.value) {
    clearLogin()
    void post('telegram/login/cancel').catch(() => undefined)
  }
}

function respond() {
  if (!input.value || loginBusy.value) return
  const last = waiting.value
  const answer = input.value
  waiting.value = ''
  input.value = ''
  loginBusy.value = true
  void post('telegram/login/input', { input: answer }).catch((e) => {
    notify(errorText(e), true)
    if (login.value && !waiting.value) waiting.value = last
  }).finally(() => { loginBusy.value = false })
}

repeat(() => {
  if (!login.value) return
  if (--remaining.value <= 0) {
    void cancelLogin()
    notify('登录超时，请重新发起', true)
  }
}, 1000)

watch(connected, online => {
  if (!online && login.value) {
    clearLogin()
    notify('实时连接已断开，请在恢复后重新登录', true)
    void post('telegram/login/cancel').catch(() => undefined)
  }
})

onBeforeUnmount(cancelLoginQuietly)

onPush(({ type, data }) => {
  if (!login.value || !type.startsWith('login_')) return
  if (type === 'login_done') {
    if (loginNamespace.value && data !== loginNamespace.value) return
    clearLogin()
    showAdd.value = false
    notify('Telegram 账号登录成功')
    void loadAccounts(false)
    return
  }
  if (type === 'login_error') {
    clearLogin()
    notify(typeof data === 'string' && data || 'Telegram 登录失败，请检查网络、验证码或账号状态', true)
    void loadAccounts(false)
    return
  }
  if (type === 'login_qr') {
    qr.value = String(data)
    waiting.value = ''
    return
  }
  if (type === 'login_code_prompt') {
    qr.value = ''
    waiting.value = data === 'phone' ? 'phone' : 'code'
    return
  }
  if (type === 'login_need_2fa') {
    qr.value = ''
    waiting.value = 'password'
    return
  }
  if (type === 'login_account_select') {
    waiting.value = 'account'
    try {
      choices.value = Array.isArray(data) ? data.map(String) : JSON.parse(String(data)).map(String)
    } catch {
      choices.value = []
    }
  }
})

async function logoutAccount(account: TelegramAccount) {
  if (!await ask(`确定退出下载账号“${account.name}”的 Telegram 登录？该账号会从下载轮换中移除。`)) return
  busy.value = `logout:${account.id}`
  try {
    applyAccounts(await api<TelegramAccountList>(`telegram/accounts/${encodeURIComponent(account.id)}/logout`, 'POST'))
    notify('已退出该下载账号')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}

async function relogin(account: TelegramAccount, method: string) {
  if (busy.value || login.value) return
  busy.value = `logout:${account.id}`
  try {
    applyAccounts(await api<TelegramAccountList>(`telegram/accounts/${encodeURIComponent(account.id)}/logout`, 'POST'))
  } catch (e) {
    busy.value = ''
    notify(errorText(e), true)
    return
  }
  busy.value = ''
  await beginLogin(account.namespace, account.name, method)
}

async function toggleEnabled(account: TelegramAccount) {
  busy.value = `enable:${account.id}`
  try {
    applyAccounts(await api<TelegramAccountList>(`telegram/accounts/${encodeURIComponent(account.id)}`, 'PUT', { enabled: !account.enabled }))
    notify(account.enabled ? '已禁用该下载账号' : '已启用该下载账号')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}

async function removeAccount(account: TelegramAccount) {
  if (!await ask(`确定删除下载账号“${account.name}”？本机会话文件会一并退出登录。`)) return
  busy.value = `delete:${account.id}`
  try {
    applyAccounts(await api<TelegramAccountList>(`telegram/accounts/${encodeURIComponent(account.id)}`, 'DELETE'))
    notify('下载账号已删除')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}

async function togglePool() {
  busy.value = 'pool'
  try {
    applyAccounts(await api<TelegramAccountList>('telegram/accounts/pool', 'PUT', { enabled: !poolEnabled.value }))
    notify(poolEnabled.value ? '已启用多账号轮换' : '已关闭多账号轮换')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}

async function rebindPool() {
  busy.value = 'rebind'
  try {
    applyAccounts(await post<TelegramAccountList>('telegram/accounts/rebind'))
    notify('下载池已重新加载')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}
</script>
<template>
  <div class="stack">
    <div class="page-head">
      <div>
        <span class="eyebrow">群晖套件 · Telegram 多账号</span>
        <h2>Telegram 账号池</h2>
      </div>
      <div class="row">
        <button type="button" :disabled="loading || !!busy || login" @click="loadAccounts(true)"><RefreshCw />{{ loading ? '检测中…' : '刷新状态' }}</button>
        <button class="primary" type="button" :disabled="loading || !!busy || login" @click="openAdd"><Plus />添加下载账号</button>
      </div>
    </div>

    <div v-if="pageError" class="notice warn"><TriangleAlert /><span>{{ pageError }}</span></div>
    <div v-if="!loading && !primaryOnline" class="notice warn">
      <TriangleAlert />
      <span>主账号当前未在线。账号池仍以主账号为控制面，请先在“系统设置 → Telegram 账号”恢复主账号登录。</span>
      <RouterLink class="button push" to="/settings"><ShieldCheck />前往系统设置</RouterLink>
    </div>
    <div v-if="login" class="notice ok">
      <CircleUserRound />
      <span>当前正在登录“{{ loginAccountName }}”。登录期间主账号现有任务继续运行；登录成功后会自动重新加载下载池，进行中的批次可能短暂重排队。</span>
    </div>

    <section v-if="primary" class="profile-card stack">
      <div class="row split" style="flex-wrap:wrap;gap:12px">
        <div class="row" style="gap:12px">
          <span class="avatar-badge">{{ initial(primary.name) }}</span>
          <div>
            <div class="row" style="gap:8px;flex-wrap:wrap">
              <strong style="font-size:15.5px">{{ primary.name }}</strong>
              <span class="pill">控制面</span>
              <span v-if="primary.logging_in" class="pill downloading">登录中</span>
              <span v-else class="pill" :class="primary.online ? 'completed' : ''">{{ primary.online ? '在线' : '离线' }}</span>
              <span v-if="primaryDual && primary.online" class="pill downloading">双通道并发</span>
            </div>
            <small class="mono">
              <template v-if="primary.display_name">{{ primary.display_name }} · </template>
              <template v-if="primary.username">@{{ primary.username }} · </template>
              <template v-if="primary.user_id">ID {{ primary.user_id }} · </template>
              负责登录、对话列表、资料刷新和扫描控制
            </small>
          </div>
        </div>
        <RouterLink class="button" to="/settings"><ShieldCheck />主账号设置</RouterLink>
      </div>
      <small class="muted">主账号必须保持在线。主账号的限流会暂停控制面；轮询、历史扫描和下载可在额外账号间轮换。</small>
    </section>

    <section class="panel stack">
      <div class="row split" style="align-items:flex-start">
        <div>
          <h2 class="heading-with-icon"><CircleUserRound />多账号下载轮换</h2>
          <small>主账号优先；主账号限流或进入冷却时，自动改用备用账号执行轮询导出和下载。备用账号必须已加入你要处理的频道/群组。</small>
        </div>
        <label class="row" style="gap:8px;cursor:pointer">
          <span>{{ poolEnabled ? '已启用' : '已关闭' }}</span>
          <button
            role="switch"
            type="button"
            class="switch"
            :aria-checked="poolEnabled"
            aria-label="启用多账号下载轮换"
            :disabled="loading || !!busy || login"
            @click="togglePool"
          />
        </label>
      </div>
      <div class="row" style="gap:8px;align-items:center">
        <span class="pill" :class="poolEnabled ? 'completed' : ''">{{ poolEnabled ? '轮换已启用' : '轮换已关闭' }}</span>
        <span class="pill">主账号 + {{ pooledExtras }} 个备用账号</span>
        <button type="button" :disabled="loading || !!busy || login" @click="rebindPool"><RefreshCw />重新加载下载池</button>
      </div>
      <small v-if="needsRebind">检测到账号在线状态与当前下载池不一致，点击“重新加载下载池”后才生效。</small>
    </section>

    <section v-if="showAdd && !login" class="inset stack">
      <div class="row split">
        <strong>添加下载账号</strong>
        <button type="button" @click="showAdd = false"><X />取消</button>
      </div>
      <label>账号名称
        <input v-model.trim="addName" maxlength="40" placeholder="例如：备用账号 A" autocomplete="off">
      </label>
      <div class="grid2">
        <button class="primary" type="button" :disabled="!!busy" @click="createAndLogin('qr')"><QrCode />扫码登录</button>
        <button type="button" :disabled="!!busy" @click="createAndLogin('code')"><Smartphone />手机号验证码登录</button>
      </div>
      <p v-if="addError" class="danger" role="alert">{{ addError }}</p>
      <small>每个下载账号使用独立的 tdl 会话，不会覆盖主账号。该账号需要已经加入目标频道；登录后可随时禁用或删除。</small>
    </section>

    <section v-if="login" class="inset stack">
      <div class="row split">
        <span>正在授权 <strong>{{ loginAccountName }}</strong> · 剩余 {{ remaining }} 秒</span>
        <button type="button" @click="cancelLogin">取消登录</button>
      </div>
      <template v-if="qr">
        <div class="qr-frame"><QR :value="qr" /></div>
        <p class="muted" style="text-align:center">打开手机 Telegram，前往“设置 → 设备 → 连接桌面设备”扫码确认。</p>
      </template>
      <TwoFactor v-else-if="waiting === 'password'" :remaining :busy="loginBusy" @cancel="cancelLogin" @submit="input = $event; respond()" />
      <form v-else-if="waiting" class="stack" @submit.prevent="respond">
        <label>{{ prompts[waiting] }}
          <select v-if="waiting === 'account' && choices.length" v-model="input" required>
            <option value="" disabled>请选择账号</option>
            <option v-for="id in choices" :key="id">{{ id }}</option>
          </select>
          <input v-else v-model="input" :type="waiting === 'phone' ? 'tel' : 'text'" :autocomplete="waiting === 'code' ? 'one-time-code' : 'off'" :placeholder="waiting === 'phone' ? '+86…' : ''" required>
        </label>
        <button class="primary" :disabled="loginBusy">继续登录</button>
      </form>
      <small v-else>正在等待 Telegram 响应…</small>
    </section>

    <section class="panel stack">
      <div class="row split">
        <h2 class="heading-with-icon"><CircleUserRound />备用下载账号</h2>
        <small>{{ extras.length }} 个</small>
      </div>
      <div v-if="!extras.length" class="inset stack tight">
        <strong>还没有备用下载账号</strong>
        <small>添加一个 Telegram 账号并登录，即可在“多账号下载轮换”中作为备用下载/扫描通道。额外账号不是主账号的替代登录，主账号仍需保持在线。</small>
      </div>
      <article v-for="account in extras" :key="account.id" class="inset stack">
        <div class="row split" style="flex-wrap:wrap;gap:10px">
          <div class="row" style="gap:12px">
            <span class="avatar-badge">{{ initial(account.name) }}</span>
            <div>
              <div class="row" style="gap:8px;flex-wrap:wrap">
                <strong>{{ account.name }}</strong>
                <span v-if="account.is_premium" class="pill vip"><Crown style="width:13px;height:13px" />Premium</span>
                <span v-if="account.logging_in" class="pill downloading">登录中</span>
                <span v-else class="pill" :class="account.online ? 'completed' : ''">{{ account.online ? '在线' : '离线' }}</span>
                <span v-if="account.enabled && account.in_pool" class="pill completed">已加入轮换</span>
                <span v-else-if="account.enabled" class="pill">未加入轮换</span>
                <span v-else class="pill">已禁用</span>
              </div>
              <small class="mono">
                <template v-if="account.display_name">{{ account.display_name }} · </template>
                <template v-if="account.username">@{{ account.username }} · </template>
                <template v-if="account.user_id">ID {{ account.user_id }} · </template>
                <template v-if="!account.username && !account.user_id">尚未登录 · </template>
                <template v-if="account.checked_at">检测于 {{ when(account.checked_at) }}</template>
              </small>
            </div>
          </div>
          <div class="row" style="gap:6px">
            <button v-if="account.online" type="button" :disabled="!!busy || login" @click="logoutAccount(account)"><LogOut />退出登录</button>
            <button v-if="!account.online" class="primary" type="button" :disabled="!!busy || login" @click="relogin(account, 'qr')"><QrCode />扫码登录</button>
          </div>
        </div>
        <p v-if="account.last_error" class="danger">{{ account.last_error }}</p>
        <div class="row">
          <button type="button" :disabled="!!busy || login" @click="toggleEnabled(account)"><Check />{{ account.enabled ? '禁用' : '启用' }}</button>
          <button v-if="!account.online" type="button" :disabled="!!busy || login" @click="relogin(account, 'code')"><Smartphone />手机号登录</button>
          <button type="button" class="danger" :disabled="!!busy || login" @click="removeAccount(account)"><Trash2 />删除</button>
        </div>
      </article>
    </section>

    <small class="muted">
      账号池只使用已登录的备用账号执行轮询导出（历史扫描、消息检查）和下载；主账号继续负责登录态、对话列表和资料刷新。
      备用账号需要与主账号加入相同的频道/群组；如果某个备用账号没有目标频道权限，轮换到它时该频道可能报错。
    </small>
  </div>
</template>
