<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowRight, Check, CircleUserRound, Crown, LogOut, Plus, QrCode, RefreshCw, ShieldCheck, Smartphone, Trash2, TriangleAlert, X,
} from 'lucide-vue-next'
import { api, connected, errorText, notify, onPush, post, refresh as refreshDashboard, repeat, when } from './api'
import type { TelegramAccount, TelegramAccountList } from './models'
import { ask } from './confirm'
import QR from './QR.vue'
import TwoFactor from './TwoFactor.vue'

const accounts = ref<TelegramAccount[]>([])
const activeOnline = ref(false)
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

const activeAccount = computed(() => accounts.value.find(a => a.active))
const onlineCount = computed(() => accounts.value.filter(a => a.online).length)
const orderedAccounts = computed(() => [...accounts.value].sort((a, b) =>
  Number(b.active) - Number(a.active) || Number(b.primary) - Number(a.primary) || a.name.localeCompare(b.name, 'zh-CN')))

function applyAccounts(res: TelegramAccountList) {
  accounts.value = res.items || []
  activeOnline.value = Boolean(res.active_online)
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
    const list = await post<TelegramAccountList>(`telegram/accounts/${encodeURIComponent(acc.id)}/switch`)
    applyAccounts(list)
    addName.value = ''
    showAdd.value = false
    busy.value = ''
    await refreshDashboard()
    await beginLogin(acc.namespace, acc.name, method)
  } catch (e) {
    addError.value = errorText(e)
    notify(addError.value, true)
    await loadAccounts(false)
  } finally {
    if (busy.value === 'create') busy.value = ''
  }
}

async function switchAccount(account: TelegramAccount) {
  if (busy.value || login.value || account.active) return
  busy.value = `switch:${account.id}`
  try {
    applyAccounts(await post<TelegramAccountList>(`telegram/accounts/${encodeURIComponent(account.id)}/switch`))
    await refreshDashboard()
    notify(`已切换到“${account.name}”工作区`)
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}

async function startLogin(account: TelegramAccount, method: string) {
  if (busy.value || login.value) return
  await beginLogin(account.namespace, account.name, method)
}

async function logoutActive() {
  const account = activeAccount.value
  if (!account || !account.online) return
  if (!await ask(`确定退出当前工作区账号“${account.name}”？切换或重新登录前，当前账号的扫描和下载会暂停。`)) return
  busy.value = 'logout'
  try {
    await post('telegram/logout', { namespace: account.namespace })
    await loadAccounts(false)
    await refreshDashboard()
    notify('当前账号已退出登录')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
  }
}

async function removeAccount(account: TelegramAccount) {
  if (account.primary || account.active) return
  if (!await ask(`确定删除账号“${account.name}”？本机会话文件会一并退出登录；该工作区数据仍保留在数据库，可用同一 Telegram 账号重新登录后恢复可见。`)) return
  busy.value = `delete:${account.id}`
  try {
    applyAccounts(await api<TelegramAccountList>(`telegram/accounts/${encodeURIComponent(account.id)}`, 'DELETE'))
    await refreshDashboard()
    notify('账号已删除')
  } catch (e) {
    notify(errorText(e), true)
  } finally {
    busy.value = ''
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
  if (type === 'account_switched' && !login.value) {
    void loadAccounts(false)
    void refreshDashboard()
    return
  }
  if (!login.value || !type.startsWith('login_')) return
  if (type === 'login_done') {
    if (loginNamespace.value && data !== loginNamespace.value) return
    clearLogin()
    showAdd.value = false
    notify('Telegram 账号登录成功')
    void loadAccounts(false)
    void refreshDashboard()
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
</script>
<template>
  <div class="stack">
    <div class="page-head">
      <div>
        <span class="eyebrow">群晖套件 · 独立账号工作区</span>
        <h2>TG 账号切换</h2>
      </div>
      <div class="row">
        <button type="button" :disabled="loading || !!busy || login" @click="loadAccounts(true)"><RefreshCw />{{ loading ? '检测中…' : '刷新状态' }}</button>
        <button class="primary" type="button" :disabled="loading || !!busy || login" @click="openAdd"><Plus />添加账号</button>
      </div>
    </div>

    <div v-if="pageError" class="notice warn"><TriangleAlert /><span>{{ pageError }}</span></div>
    <div v-if="!loading && activeAccount && !activeOnline && !login" class="notice warn">
      <TriangleAlert />
      <span>当前工作区“{{ activeAccount.name }}”尚未登录。请在下方当前账号卡片中扫码/手机号登录，或切换到其他账号。</span>
    </div>
    <div v-if="login" class="notice ok">
      <CircleUserRound />
      <span>当前正在登录“{{ loginAccountName }}”。登录成功后会自动开始当前账号的扫描和下载；其他工作区保持暂停。</span>
    </div>

    <section class="panel stack">
      <div class="row split" style="align-items:flex-start;flex-wrap:wrap;gap:10px">
        <div>
          <h2 class="heading-with-icon"><CircleUserRound />独立工作区</h2>
          <small>每个 Telegram 账号都有独立的登录态、订阅源、下载队列、历史扫描和对话缓存。只有当前工作区运行扫描和下载；切换账号会暂停当前任务并启动目标账号。</small>
        </div>
        <RouterLink class="button" to="/settings?tab=telegram"><ShieldCheck />当前账号设置</RouterLink>
      </div>
      <small class="muted">代理、路由规则、通知等公共设置由所有工作区共享。默认账号保留原有的数据；新账号登录后即可在自己的工作区添加订阅。</small>
    </section>

    <section v-if="showAdd && !login" class="inset stack">
      <div class="row split">
        <strong>添加账号</strong>
        <button type="button" @click="showAdd = false"><X />取消</button>
      </div>
      <label>账号名称
        <input v-model.trim="addName" maxlength="40" placeholder="例如：影视账号 B" autocomplete="off">
      </label>
      <div class="grid2">
        <button class="primary" type="button" :disabled="!!busy" @click="createAndLogin('qr')"><QrCode />创建并扫码登录</button>
        <button type="button" :disabled="!!busy" @click="createAndLogin('code')"><Smartphone />创建并手机号登录</button>
      </div>
      <p v-if="addError" class="danger" role="alert">{{ addError }}</p>
      <small>新账号会创建独立工作区并自动切换；登录成功前当前工作区会暂停。每个账号使用独立的 tdl 会话，需要自己加入目标频道/群组。</small>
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
        <h2 class="heading-with-icon"><CircleUserRound />账号工作区</h2>
        <small>{{ accounts.length }} 个账号 · {{ onlineCount }} 个在线</small>
      </div>
      <article v-for="account in orderedAccounts" :key="account.id" :class="account.active ? 'profile-card stack' : 'inset stack'">
        <div class="row split" style="flex-wrap:wrap;gap:10px">
          <div class="row" style="gap:12px">
            <span class="avatar-badge">{{ initial(account.name) }}</span>
            <div>
              <div class="row" style="gap:8px;flex-wrap:wrap">
                <strong>{{ account.name }}</strong>
                <span v-if="account.primary" class="pill">默认</span>
                <span v-if="account.active" class="pill completed"><Check style="width:13px;height:13px" />当前工作区</span>
                <span v-if="account.is_premium" class="pill vip"><Crown style="width:13px;height:13px" />Premium</span>
                <span v-if="account.logging_in" class="pill downloading">登录中</span>
                <span v-else class="pill" :class="account.online ? 'completed' : ''">{{ account.online ? '在线' : '离线' }}</span>
              </div>
              <small class="mono">
                <template v-if="account.display_name">{{ account.display_name }} · </template>
                <template v-if="account.username">@{{ account.username }} · </template>
                <template v-if="account.user_id">ID {{ account.user_id }} · </template>
                <template v-if="!account.username && !account.user_id">尚未登录 · </template>
                {{ account.sources }} 个源 · {{ account.active_tasks }} 个任务
                <template v-if="account.checked_at"> · 检测于 {{ when(account.checked_at) }}</template>
              </small>
            </div>
          </div>
          <div class="row" style="gap:6px;flex-wrap:wrap">
            <template v-if="account.active">
              <button v-if="account.online" type="button" :disabled="!!busy || login" @click="logoutActive"><LogOut />退出登录</button>
              <template v-else>
                <button class="primary" type="button" :disabled="!!busy || login" @click="startLogin(account, 'qr')"><QrCode />扫码登录</button>
                <button type="button" :disabled="!!busy || login" @click="startLogin(account, 'code')"><Smartphone />手机号登录</button>
              </template>
            </template>
            <template v-else>
              <button class="primary" type="button" :disabled="!!busy || login" @click="switchAccount(account)"><ArrowRight />{{ account.primary ? '切回默认账号' : '切换到此账号' }}</button>
              <button v-if="!account.primary" type="button" class="danger" :disabled="!!busy || login" @click="removeAccount(account)"><Trash2 />删除</button>
            </template>
          </div>
        </div>
        <p v-if="account.last_error" class="danger">{{ account.last_error }}</p>
      </article>
    </section>

    <small class="muted">
      当前实现只运行切换到的账号工作区：切换会停止旧账号的扫描/下载守护，并启动新账号的调度。其它账号的源、任务、历史扫描和对话缓存不会被删除；切回后继续使用。
      独立账号不是默认账号的“备用下载池”，每个账号需要自行加入目标频道/群组。
    </small>
  </div>
</template>
