<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api } from './api'
import type { Config, Health } from './types'
import RoutesPanel from './components/RoutesPanel.vue'
import LogsPanel from './components/LogsPanel.vue'
import SettingsPanel from './components/SettingsPanel.vue'

type Tab = 'routes' | 'logs' | 'settings'

const tabs: { key: Tab; label: string; icon: string }[] = [
  { key: 'routes', label: '模拟路由', icon: '⇄' },
  { key: 'logs', label: '请求日志', icon: '▤' },
  { key: 'settings', label: '服务设置', icon: '⚙' },
]

const activeTab = ref<Tab>('routes')
const activeLabel = computed(() => tabs.find((tab) => tab.key === activeTab.value)?.label ?? '')
const config = ref<Config | null>(null)
const health = ref<Health | null>(null)
const loading = ref(true)
const loadError = ref('')
const saving = ref(false)
const toast = ref<{ kind: 'ok' | 'error'; text: string } | null>(null)
let toastTimer: number | undefined

function notify(kind: 'ok' | 'error', text: string) {
  toast.value = { kind, text }
  window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => {
    toast.value = null
  }, 4500)
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const [healthData, configData] = await Promise.all([api.health(), api.getConfig()])
    health.value = healthData
    config.value = configData
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

async function saveConfig() {
  if (!config.value || saving.value) return
  saving.value = true
  try {
    const result = await api.saveConfig(config.value)
    config.value = result.config
    if (result.warnings.length > 0) {
      notify('ok', '配置已保存：' + result.warnings.join('；'))
    } else {
      notify('ok', '配置已保存并立即生效')
    }
  } catch (err) {
    notify('error', err instanceof Error ? err.message : String(err))
  } finally {
    saving.value = false
  }
}

async function reloadFromFile() {
  try {
    const result = await api.reload()
    config.value = result.config
    if (result.warnings.length > 0) {
      notify('ok', '已从配置文件重新加载：' + result.warnings.join('；'))
    } else {
      notify('ok', '已从配置文件重新加载')
    }
  } catch (err) {
    notify('error', err instanceof Error ? err.message : String(err))
  }
}

async function copyMockURL() {
  if (!health.value) return
  try {
    await navigator.clipboard.writeText(health.value.mock_url)
    notify('ok', '已复制模拟服务地址')
  } catch {
    notify('error', '复制失败，请手动复制')
  }
}

onMounted(load)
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
      </div>
    </aside>

    <main class="main">
      <header class="topbar">
        <div class="topbar-title">
          <h1>{{ activeLabel }}</h1>
          <span class="muted">Postman / curl / 浏览器可直接调用</span>
        </div>
        <button v-if="health" class="url-chip" type="button" title="点击复制模拟服务地址" @click="copyMockURL">
          <span class="url-chip-label">模拟地址</span>
          <code>{{ health.mock_url }}</code>
          <span class="url-chip-copy">复制</span>
        </button>
      </header>

      <div v-if="loading" class="center-state card">正在连接 ProtoMock 管理台...</div>
      <div v-else-if="loadError" class="center-state error-box">
        <h3>加载失败</h3>
        <p>{{ loadError }}</p>
        <button class="btn primary" type="button" @click="load">重试</button>
      </div>
      <template v-else-if="config">
        <RoutesPanel
          v-show="activeTab === 'routes'"
          :config="config"
          :health="health"
          :saving="saving"
          @save="saveConfig"
        />
        <LogsPanel v-show="activeTab === 'logs'" :health="health" />
        <SettingsPanel
          v-show="activeTab === 'settings'"
          :config="config"
          :health="health"
          :saving="saving"
          @save="saveConfig"
          @reload="reloadFromFile"
        />
      </template>
    </main>

    <transition name="toast">
      <div v-if="toast" :class="['toast', toast.kind]">{{ toast.text }}</div>
    </transition>
  </div>
</template>
