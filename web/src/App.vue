<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from './api'
import type { SaveConfigResult } from './api'
import { configSnapshot, copyText, projectBaseURL } from './utils'
import { validateConfig } from './validate'
import type { Config, Health, LogEntry, Project, Route, UpdateInfo } from './types'
import RoutesPanel from './components/RoutesPanel.vue'
import LogsPanel from './components/LogsPanel.vue'
import SettingsPanel from './components/SettingsPanel.vue'
import HelpPanel from './components/HelpPanel.vue'

type Tab = 'routes' | 'logs' | 'settings' | 'help'

const tabs: { key: Tab; label: string; icon: string }[] = [
  { key: 'routes', label: '模拟路由', icon: '⇄' },
  { key: 'logs', label: '请求日志', icon: '▤' },
  { key: 'settings', label: '服务设置', icon: '⚙' },
  { key: 'help', label: '使用说明', icon: '?' },
]

const activeTab = ref<Tab>('routes')
const activeLabel = computed(() => tabs.find((tab) => tab.key === activeTab.value)?.label ?? '')
const config = ref<Config | null>(null)
const health = ref<Health | null>(null)
const loading = ref(true)
const loadError = ref('')
const saving = ref(false)
const currentProjectId = ref('')
const focusRouteId = ref('')
const savedSnapshot = ref('')
const configRevision = ref(0)
const externalChanged = ref(false)
const validationErrors = ref<string[]>([])
const toast = ref<{ kind: 'ok' | 'error'; text: string } | null>(null)
let toastTimer: number | undefined
let revisionTimer: number | undefined

// 当前配置与最近一次加载/保存的快照不一致时视为有未保存修改
const dirty = computed(() => Boolean(config.value && savedSnapshot.value && configSnapshot(config.value) !== savedSnapshot.value))

const DISMISSED_UPDATE_KEY = 'protomock:dismissed-update'
const updateInfo = ref<UpdateInfo | null>(null)
const checkingUpdate = ref(false)
const dismissedUpdate = ref(readDismissedUpdate())

function readDismissedUpdate(): string {
  try {
    return window.localStorage.getItem(DISMISSED_UPDATE_KEY) ?? ''
  } catch {
    return ''
  }
}

const showUpdateBanner = computed(() => {
  const info = updateInfo.value
  return Boolean(info?.has_update && info.latest && info.latest !== dismissedUpdate.value)
})

function dismissUpdate() {
  const latest = updateInfo.value?.latest
  if (!latest) return
  dismissedUpdate.value = latest
  try {
    window.localStorage.setItem(DISMISSED_UPDATE_KEY, latest)
  } catch {
    // 本地存储不可用时仅在当前页面忽略
  }
}

function isReleaseVersion(version: string): boolean {
  return /^v?\d+\.\d+\.\d+/.test(version.trim())
}

async function checkUpdate(manual = false) {
  if (checkingUpdate.value) return
  checkingUpdate.value = true
  try {
    const info = await api.checkUpdate(manual)
    updateInfo.value = info
    if (info.has_update && info.latest) {
      if (manual) {
        dismissedUpdate.value = ''
        try {
          window.localStorage.removeItem(DISMISSED_UPDATE_KEY)
        } catch {
          // 忽略本地存储异常
        }
        const sourceLabel = info.source === 'gitee' ? '，Gitee 镜像' : ''
        notify('ok', `发现新版本 v${info.latest}${sourceLabel}`)
      }
      return
    }
    if (!manual) return
    if (info.error) {
      notify('error', info.error)
    } else if (!isReleaseVersion(info.current)) {
      notify('ok', '当前为开发版本，跳过更新检查')
    } else {
      notify('ok', '当前已是最新版本')
    }
  } catch (err) {
    if (manual) {
      notify('error', err instanceof Error ? err.message : String(err))
    }
  } finally {
    checkingUpdate.value = false
  }
}

const currentProject = computed<Project | undefined>(() => {
  const projects = config.value?.projects ?? []
  return projects.find((project) => project.id === currentProjectId.value) ?? projects[0]
})

const currentMockURL = computed(() => (currentProject.value ? projectBaseURL(currentProject.value) : ''))

watch(
  () => config.value?.projects.map((project) => project.id).join(','),
  () => {
    const projects = config.value?.projects ?? []
    if (!projects.some((project) => project.id === currentProjectId.value)) {
      currentProjectId.value = projects[0]?.id ?? ''
    }
  },
  { immediate: true },
)

function notify(kind: 'ok' | 'error', text: string) {
  toast.value = { kind, text }
  window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => {
    toast.value = null
  }, 4500)
}

async function refreshHealth() {
  try {
    health.value = await api.health()
  } catch {
    // 管理台切换地址瞬间可能短暂不可用，页面会跳转到新地址或由下一次刷新恢复
  }
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const [healthData, configData] = await Promise.all([api.health(), api.getConfig()])
    health.value = healthData
    config.value = configData
    savedSnapshot.value = configSnapshot(configData)
    configRevision.value = healthData.config_revision ?? 0
    externalChanged.value = false
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

// 定时与窗口重新获得焦点时检查配置版本：无未保存修改时自动刷新，有修改时提示避免覆盖外部修改
async function checkExternalChange() {
  if (loading.value || saving.value) return
  try {
    const latest = await api.health()
    health.value = latest
    const revision = latest.config_revision ?? 0
    if (revision === 0 || revision === configRevision.value) return
    if (dirty.value) {
      externalChanged.value = true
      return
    }
    const fresh = await api.getConfig()
    config.value = fresh
    savedSnapshot.value = configSnapshot(fresh)
    configRevision.value = revision
    validationErrors.value = []
    externalChanged.value = false
    notify('ok', '检测到配置文件变更，已自动刷新')
  } catch {
    // 管理台地址切换或短暂不可用期间忽略，下次轮询重试
  }
}

function applyConfigResult(result: SaveConfigResult, okText: string) {
  config.value = result.config
  savedSnapshot.value = configSnapshot(result.config)
  if (typeof result.config_revision === 'number') {
    configRevision.value = result.config_revision
  }
  externalChanged.value = false
  validationErrors.value = []
  const warnings = Array.isArray(result.warnings) ? result.warnings : []
  const adminURL = result.admin_url || ''
  if (result.admin_changed && adminURL) {
    refreshHealth()
    const target = adminURL.replace(/\/$/, '')
    if (target !== window.location.origin) {
      notify('ok', `${okText}，管理台地址已变更为 ${target}，即将跳转...`)
      window.setTimeout(() => {
        window.location.assign(target)
      }, 1200)
      return
    }
  }
  if (warnings.length > 0) {
    notify('ok', `${okText}：${warnings.join('；')}`)
  } else {
    notify('ok', okText)
  }
  refreshHealth()
}

async function saveConfig() {
  if (!config.value || saving.value) return
  if (externalChanged.value) {
    if (!window.confirm('配置文件已在别处被修改，继续保存将覆盖外部修改，确定继续吗？')) return
  }
  const errors = validateConfig(config.value)
  if (errors.length > 0) {
    validationErrors.value = errors
    notify('error', `配置校验未通过：${errors[0]}${errors.length > 1 ? `（共 ${errors.length} 项）` : ''}`)
    return
  }
  validationErrors.value = []
  saving.value = true
  try {
    const result = await api.saveConfig(config.value)
    applyConfigResult(result, '配置已保存并立即生效')
  } catch (err) {
    notify('error', err instanceof Error ? err.message : String(err))
  } finally {
    saving.value = false
  }
}

// 后端日志截断后缀，保存为路由时需去掉并提示内容不完整
const LOG_TRUNCATED_SUFFIX = '...(已截断)'

// 把一条 HTTP 请求日志转成可回放的路由草稿并加入当前项目
function routeFromLog(entry: LogEntry, project: Project): Route {
  let id = ''
  do {
    id = 'route-' + Math.random().toString(16).slice(2, 10)
  } while (project.routes.some((route) => route.id === id))
  const headers: Record<string, string> = {}
  for (const [key, value] of Object.entries(entry.response_headers || {})) {
    if (['content-length', 'content-encoding', 'transfer-encoding', 'connection', 'date', 'server'].includes(key.toLowerCase())) continue
    headers[key] = value
  }
  let body = entry.response_body || ''
  if (body.endsWith(LOG_TRUNCATED_SUFFIX)) {
    body = body.slice(0, -LOG_TRUNCATED_SUFFIX.length)
  }
  return {
    id,
    name: `录制：${entry.method || 'GET'} ${entry.path}`,
    protocol: 'http',
    method: entry.method || 'GET',
    path: entry.path || '/',
    match: {},
    response: {
      status: entry.status || 200,
      headers,
      delay_ms: 0,
      body,
    },
  }
}

function handleSaveLogAsRoute(entry: LogEntry) {
  // 优先加入日志所属项目，避免多项目场景下误加入当前选中的其他项目
  const projects = config.value?.projects ?? []
  const project = projects.find((item) => item.id === entry.project_id) ?? currentProject.value
  if (!project) return
  const truncated = (entry.response_body || '').endsWith(LOG_TRUNCATED_SUFFIX)
  const route = routeFromLog(entry, project)
  project.routes.push(route)
  currentProjectId.value = project.id
  activeTab.value = 'routes'
  focusRouteId.value = route.id
  notify(
    'ok',
    truncated
      ? '已生成路由草稿（响应体超过日志上限已被截断，请补全内容后再保存）'
      : '已根据请求日志生成路由草稿，保存并应用后生效',
  )
}

function handleBeforeUnload(event: BeforeUnloadEvent) {
  if (!dirty.value) return
  event.preventDefault()
  event.returnValue = ''
}

async function reloadFromFile() {
  if (!window.confirm('将从磁盘重新读取配置文件并应用，当前未保存的修改会被丢弃，确定继续吗？')) return
  try {
    const result = await api.reload()
    applyConfigResult(result, '已从配置文件重新加载并生效')
  } catch (err) {
    notify('error', err instanceof Error ? err.message : String(err))
  }
}

async function exportConfig() {
  if (!config.value || saving.value) return
  try {
    const text = await api.exportConfig(config.value)
    const blob = new Blob([text], { type: 'application/yaml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'protomock.yaml'
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
    notify('ok', '配置已导出为 protomock.yaml')
  } catch (err) {
    notify('error', err instanceof Error ? err.message : String(err))
  }
}

async function importConfig(file: File) {
  if (saving.value) return
  if (!window.confirm(`导入配置「${file.name}」将替换当前全部项目与路由并立即生效，确定继续吗？`)) return
  saving.value = true
  try {
    const text = await file.text()
    const result = await api.importConfig(text)
    applyConfigResult(result, '配置已导入并立即生效')
  } catch (err) {
    notify('error', err instanceof Error ? err.message : String(err))
  } finally {
    saving.value = false
  }
}

async function copyCurrentMockURL() {
  if (!currentMockURL.value) return
  if (await copyText(currentMockURL.value)) {
    notify('ok', '已复制模拟服务地址')
  } else {
    notify('error', '复制失败，请手动复制')
  }
}

onMounted(() => {
  window.addEventListener('beforeunload', handleBeforeUnload)
  window.addEventListener('focus', checkExternalChange)
  revisionTimer = window.setInterval(checkExternalChange, 5000)
  load()
  checkUpdate(false)
})

onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', handleBeforeUnload)
  window.removeEventListener('focus', checkExternalChange)
  window.clearInterval(revisionTimer)
})
</script>

<template>
  <div class="app">
    <aside class="sidebar">
      <div class="brand">
        <div class="brand-mark">PM</div>
        <div>
          <div class="brand-name">ProtoMock</div>
          <div class="brand-sub">协议模拟器</div>
        </div>
      </div>

      <nav class="nav">
        <button
          v-for="tab in tabs"
          :key="tab.key"
          type="button"
          :class="['nav-item', { active: activeTab === tab.key }]"
          @click="activeTab = tab.key"
        >
          <span class="nav-icon">{{ tab.icon }}</span>
          <span>{{ tab.label }}</span>
        </button>
      </nav>

      <div class="sidebar-footer">
        <span class="status-dot" :class="{ online: health !== null }"></span>
        <span v-if="health">v{{ health.version }}</span>
        <span v-else>连接中...</span>
        <button
          class="update-check-btn"
          type="button"
          :disabled="checkingUpdate"
          title="检查 GitHub 最新版本"
          @click="checkUpdate(true)"
        >
          {{ checkingUpdate ? '检查中' : '检查更新' }}
        </button>
      </div>
    </aside>

    <main class="main">
      <header class="topbar">
        <div class="topbar-title">
          <div class="topbar-heading">
            <h1>{{ activeLabel }}</h1>
            <span v-if="dirty" class="dirty-pill">有未保存修改</span>
          </div>
          <span class="muted">Postman / curl / 浏览器可直接调用</span>
        </div>
        <button
          v-if="currentProject"
          class="url-chip"
          type="button"
          title="点击复制当前项目的模拟地址"
          @click="copyCurrentMockURL"
        >
          <span class="url-chip-label">{{ currentProject.name || '未命名项目' }} 模拟地址</span>
          <code>{{ currentMockURL }}</code>
          <span class="url-chip-copy">复制</span>
        </button>
      </header>

      <div v-if="showUpdateBanner && updateInfo" class="update-banner">
        <div class="update-banner-text">
          发现新版本 <strong>v{{ updateInfo.latest }}</strong>
          <span class="muted">
            （当前 v{{ updateInfo.current }}{{ updateInfo.source === 'gitee' ? '，来源：Gitee 镜像' : '' }}）
          </span>
        </div>
        <div class="update-banner-actions">
          <a
            class="btn primary small"
            :href="updateInfo.download_url || updateInfo.release_url"
            target="_blank"
            rel="noopener noreferrer"
          >
            {{ updateInfo.download_url && updateInfo.download_url !== updateInfo.release_url ? '下载更新' : '查看新版本' }}
          </a>
          <a
            v-if="updateInfo.release_url && updateInfo.download_url && updateInfo.download_url !== updateInfo.release_url"
            class="btn ghost small"
            :href="updateInfo.release_url"
            target="_blank"
            rel="noopener noreferrer"
          >
            更新说明
          </a>
          <button class="btn ghost small" type="button" @click="dismissUpdate">忽略此版本</button>
        </div>
      </div>

      <div v-if="validationErrors.length" class="error-box validation-box">
        <div class="validation-head">
          <h3>配置校验未通过（{{ validationErrors.length }} 项）</h3>
          <button class="btn ghost small" type="button" @click="validationErrors = []">关闭</button>
        </div>
        <ul>
          <li v-for="(item, index) in validationErrors" :key="index">{{ item }}</li>
        </ul>
      </div>

      <div v-if="externalChanged" class="update-banner external-banner">
        <div class="update-banner-text">
          配置文件已在别处被修改，当前页面有未保存的修改；继续保存会覆盖外部修改。
        </div>
        <div class="update-banner-actions">
          <button class="btn ghost small" type="button" @click="reloadFromFile">从文件重新加载</button>
        </div>
      </div>

      <div v-if="loading" class="center-state card">正在连接 ProtoMock 管理台...</div>
      <div v-else-if="loadError" class="center-state error-box">
        <h3>加载失败</h3>
        <p>{{ loadError }}</p>
        <button class="btn primary" type="button" @click="load">重试</button>
      </div>
      <template v-else-if="config">
        <RoutesPanel
          v-show="activeTab === 'routes'"
          v-model:project-id="currentProjectId"
          :config="config"
          :config-path="health?.config_path ?? ''"
          :saving="saving"
          :dirty="dirty"
          :focus-route-id="focusRouteId"
          @save="saveConfig"
          @notify="notify"
        />
        <LogsPanel v-show="activeTab === 'logs'" :health="health" @save-as-route="handleSaveLogAsRoute" />
        <SettingsPanel
          v-show="activeTab === 'settings'"
          :config="config"
          :health="health"
          :saving="saving"
          :dirty="dirty"
          @save="saveConfig"
          @reload="reloadFromFile"
          @import-config="importConfig"
          @export-config="exportConfig"
        />
        <HelpPanel v-show="activeTab === 'help'" />
      </template>
    </main>

    <transition name="toast">
      <div v-if="toast" :class="['toast', toast.kind]">{{ toast.text }}</div>
    </transition>
  </div>
</template>
