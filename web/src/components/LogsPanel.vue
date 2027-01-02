<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { buildCurl, copyText, downloadText } from '../utils'
import type { Health, LogEntry } from '../types'

const props = defineProps<{ health: Health | null }>()

const emit = defineEmits<{
  'save-as-route': [entry: LogEntry]
}>()

const logs = ref<LogEntry[]>([])
const live = ref(true)
const loading = ref(false)
const error = ref('')
const protocolFilter = ref('all')
const filterOptions = [
  { value: 'all', label: '全部' },
  { value: 'http', label: 'HTTP' },
  { value: 'sse', label: 'SSE' },
  { value: 'websocket', label: 'WS' },
  { value: 'mqtt', label: 'MQTT' },
  { value: 's7', label: 'S7' },
]
const resultFilter = ref<'all' | 'unmatched' | 'error' | 'success'>('all')
const projectFilter = ref('all')
const search = ref('')
const expandedId = ref<number | null>(null)
const copiedId = ref<number | null>(null)
let copyTimer: number | undefined
const pageSize = 50
const currentPage = ref(1)
let source: EventSource | null = null

const projectOptions = computed(() => {
  const map = new Map<string, string>()
  for (const project of props.health?.projects ?? []) {
    map.set(project.id, project.name || project.id)
  }
  for (const entry of logs.value) {
    if (entry.project_id && !map.has(entry.project_id)) {
      map.set(entry.project_id, entry.project_name || entry.project_id)
    }
  }
  return Array.from(map, ([id, name]) => ({ id, name }))
})

const filteredLogs = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  return logs.value.filter((entry) => {
    if (protocolFilter.value !== 'all' && entry.protocol !== protocolFilter.value) return false
    if (projectFilter.value !== 'all' && entry.project_id !== projectFilter.value) return false
    if (resultFilter.value !== 'all') {
      const failed = !entry.matched || (entry.status || 0) >= 400
      if (resultFilter.value === 'unmatched' && entry.matched) return false
      if (resultFilter.value === 'error' && !failed) return false
      if (resultFilter.value === 'success' && failed) return false
    }
    if (!keyword) return true
    const haystack = [entry.path, entry.method, entry.project_name, entry.route_name, entry.message, entry.response_body]
      .filter(Boolean)
      .join(' ')
      .toLowerCase()
    return haystack.includes(keyword)
  })
})

const pageCount = computed(() => Math.max(1, Math.ceil(filteredLogs.value.length / pageSize)))
const displayPage = computed(() => Math.min(currentPage.value, pageCount.value))
const pagedLogs = computed(() => {
  const start = (displayPage.value - 1) * pageSize
  return filteredLogs.value.slice(start, start + pageSize)
})

watch([protocolFilter, projectFilter, resultFilter, search], () => {
  currentPage.value = 1
  expandedId.value = null
})

watch(pageCount, (count) => {
  if (currentPage.value > count) currentPage.value = count
})

function goToPage(page: number) {
  currentPage.value = Math.min(Math.max(1, page), pageCount.value)
  expandedId.value = null
}

async function loadLogs() {
  loading.value = true
  error.value = ''
  try {
    const data = await api.getLogs()
    logs.value = data.items
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

function connectStream() {
  source?.close()
  source = new EventSource('/api/logs/stream')
  source.onmessage = (event) => {
    try {
      const entry = JSON.parse(event.data) as LogEntry
      logs.value.unshift(entry)
      if (logs.value.length > 500) logs.value.length = 500
    } catch {
      // 忽略格式异常的心跳/非日志消息
    }
  }
}

function toggleLive() {
  live.value = !live.value
  if (live.value) {
    connectStream()
  } else {
    source?.close()
    source = null
  }
}

async function clearLogs() {
  if (!window.confirm('确定清空全部请求日志吗？此操作不可撤销。')) return
  try {
    await api.clearLogs()
    logs.value = []
    expandedId.value = null
    currentPage.value = 1
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
  }
}

function projectBaseURL(entry: LogEntry): string {
  const matched = (props.health?.projects ?? []).find((project) => project.id === entry.project_id)
  return matched?.mock_url || props.health?.mock_url || 'http://127.0.0.1:3000'
}

async function copyCurl(entry: LogEntry) {
  const ok = await copyText(buildCurl(entry, projectBaseURL(entry)))
  if (!ok) {
    error.value = '复制失败，请检查浏览器剪贴板权限'
    return
  }
  copiedId.value = entry.id
  window.clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => {
    copiedId.value = null
  }, 1500)
}

function exportLogs() {
  const now = new Date()
  const stamp = `${now.getFullYear()}${String(now.getMonth() + 1).padStart(2, '0')}${String(now.getDate()).padStart(2, '0')}-${String(now.getHours()).padStart(2, '0')}${String(now.getMinutes()).padStart(2, '0')}`
  downloadText(`protomock-logs-${stamp}.json`, JSON.stringify(filteredLogs.value, null, 2))
}

function toggleExpand(id: number) {
  expandedId.value = expandedId.value === id ? null : id
}

function formatTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const time = date.toLocaleTimeString('zh-CN', { hour12: false })
  return `${time}.${String(date.getMilliseconds()).padStart(3, '0')}`
}

function protocolLabel(protocol: string): string {
  return protocol === 'websocket' ? 'WS' : protocol.toUpperCase()
}

function eventLabel(event?: string): string {
  switch (event) {
    case 'connect':
      return '连接'
    case 'receive':
      return '接收'
    case 'send':
      return '发送'
    case 'subscribe':
      return '订阅'
    case 'unsubscribe':
      return '退订'
    case 'close':
      return '关闭'
    default:
      return event || ''
  }
}

function isEventProtocol(protocol: string): boolean {
  return protocol === 'websocket' || protocol === 'mqtt'
}

function statusText(entry: LogEntry): string {
  if (entry.protocol === 'websocket') {
    if (entry.event === 'connect') return '101'
    return eventLabel(entry.event)
  }
  if (entry.protocol === 'mqtt') return eventLabel(entry.event)
  return entry.status ? String(entry.status) : '-'
}

function rowSummary(entry: LogEntry): string {
  if (entry.protocol === 'websocket') return entry.message || ''
  if (entry.protocol === 'mqtt' || entry.protocol === 's7') {
    if (entry.path && entry.message) return `${entry.path} · ${entry.message}`
    return entry.path || entry.message || ''
  }
  return entry.path
}

function pretty(value: unknown): string {
  if (value === undefined || value === null || value === '') return ''
  if (typeof value === 'string') return value
  try {
    return JSON.stringify(value, null, 2)
  } catch {
    return String(value)
  }
}

function hasDetail(entry: LogEntry): boolean {
  return Boolean(
    entry.query ||
      entry.request_headers ||
      entry.request_body ||
      entry.response_headers ||
      entry.response_body ||
      entry.message,
  )
}

onMounted(() => {
  loadLogs()
  connectStream()
})

onBeforeUnmount(() => {
  source?.close()
  window.clearTimeout(copyTimer)
})
</script>

<template>
  <section class="panel">
    <div class="panel-header">
      <div>
        <h2>请求日志</h2>
        <p class="muted">
          实时查看模拟服务的 HTTP、SSE、WebSocket、MQTT 与 S7 交互；仅保留最近 500 条（内存中，重启后清空），每页显示 50 条，点击任意一行展开详情。
        </p>
      </div>
      <div class="panel-actions">
        <button :class="['btn', live ? 'primary' : 'ghost']" type="button" @click="toggleLive">
          {{ live ? '● 实时中' : '○ 已暂停' }}
        </button>
        <button class="btn ghost" type="button" @click="clearLogs">清空日志</button>
      </div>
    </div>

    <div class="logs-toolbar card">
      <div class="filter-group">
        <button
          v-for="item in filterOptions"
          :key="item.value"
          type="button"
          :class="['chip', { active: protocolFilter === item.value }]"
          @click="protocolFilter = item.value"
        >
          {{ item.label }}
        </button>
      </div>
      <select v-model="resultFilter" class="log-select" aria-label="按结果筛选">
        <option value="all">全部结果</option>
        <option value="success">成功</option>
        <option value="error">失败（4xx/5xx/未命中）</option>
        <option value="unmatched">仅未命中</option>
      </select>
      <select v-model="projectFilter" class="log-select" aria-label="按项目筛选">
        <option value="all">全部项目</option>
        <option v-for="project in projectOptions" :key="project.id" :value="project.id">
          {{ project.name }}
        </option>
      </select>
      <input v-model="search" class="search-input" placeholder="搜索路径、路由、消息..." />
      <span class="muted log-count">{{ filteredLogs.length }} 条</span>
      <button class="btn ghost small" type="button" :disabled="filteredLogs.length === 0" @click="exportLogs">导出 JSON</button>
    </div>

    <div v-if="error" class="error-box">{{ error }}</div>

    <div class="card logs-table-wrap">
      <div v-if="loading" class="empty">加载日志中...</div>
      <div v-else-if="filteredLogs.length === 0" class="empty">
        暂无日志。用 Postman、curl、浏览器、WebSocket 或 MQTT 客户端请求模拟地址后，这里会实时出现记录。
        <div v-if="props.health?.projects && props.health.projects.length > 0" class="hint">
          <div v-for="project in props.health.projects" :key="project.id">
            {{ project.name }}：<code>{{ project.mock_url }}</code>
            <template v-if="project.mqtt_url"> / <code>{{ project.mqtt_url }}</code></template>
            <template v-if="project.s7_url"> / <code>{{ project.s7_url }}</code></template>
          </div>
        </div>
      </div>
      <table v-else class="logs-table">
        <thead>
          <tr>
            <th>时间</th>
            <th>项目</th>
            <th>协议</th>
            <th>方法 / 事件</th>
            <th>路径 / 消息</th>
            <th>状态</th>
            <th>耗时</th>
            <th>命中路由</th>
          </tr>
        </thead>
        <tbody>
          <template v-for="entry in pagedLogs" :key="entry.id">
            <tr
              :class="['log-row', { expanded: expandedId === entry.id, unmatched: !entry.matched }]"
              @click="toggleExpand(entry.id)"
            >
              <td class="mono">{{ formatTime(entry.time) }}</td>
              <td class="project-cell">{{ entry.project_name || '-' }}</td>
              <td>
                <span :class="['badge', 'protocol-' + entry.protocol]">{{ protocolLabel(entry.protocol) }}</span>
              </td>
              <td class="mono">
                <template v-if="isEventProtocol(entry.protocol)">
                  <span class="event-label">{{ eventLabel(entry.event) }}</span>
                </template>
                <template v-else>{{ entry.method }}</template>
              </td>
              <td class="path-cell mono">{{ rowSummary(entry) }}</td>
              <td>
                <span
                  :class="[
                    'status',
                    entry.protocol === 'websocket'
                      ? 'ws'
                      : entry.protocol === 'mqtt'
                        ? 'mqtt'
                        : !entry.matched || (entry.status || 0) >= 500
                          ? 'bad'
                          : (entry.status || 0) >= 400
                            ? 'warn'
                            : 'ok',
                  ]"
                >
                  {{ statusText(entry) }}
                </span>
              </td>
              <td class="mono">{{ entry.duration_ms }}ms</td>
              <td>{{ entry.route_name || (entry.matched ? '-' : '未命中') }}</td>
            </tr>
            <tr v-if="expandedId === entry.id" class="detail-row">
              <td colspan="8">
                <div v-if="entry.protocol === 'http' || entry.protocol === 'sse'" class="detail-actions">
                  <button class="btn ghost small" type="button" @click="copyCurl(entry)">
                    {{ copiedId === entry.id ? '已复制' : '复制为 curl' }}
                  </button>
                  <button
                    v-if="entry.protocol === 'http'"
                    class="btn ghost small"
                    type="button"
                    title="根据这条请求记录生成路由草稿并加入当前项目"
                    @click="emit('save-as-route', entry)"
                  >
                    保存为路由
                  </button>
                </div>
                <div v-if="hasDetail(entry)" class="log-detail">
                  <div v-if="entry.query" class="detail-block">
                    <h4>Query</h4>
                    <pre>{{ entry.query }}</pre>
                  </div>
                  <div v-if="entry.request_headers" class="detail-block">
                    <h4>请求头</h4>
                    <pre>{{ pretty(entry.request_headers) }}</pre>
                  </div>
                  <div v-if="entry.request_body" class="detail-block">
                    <h4>{{ entry.protocol === 's7' ? '原始数据 / 请求' : '请求体' }}</h4>
                    <pre>{{ entry.request_body }}</pre>
                  </div>
                  <div v-if="entry.protocol === 'mqtt' && entry.path" class="detail-block">
                    <h4>主题</h4>
                    <pre>{{ entry.path }}</pre>
                  </div>
                  <div v-if="entry.protocol === 's7' && entry.path" class="detail-block">
                    <h4>区域 / 地址</h4>
                    <pre>{{ entry.path }}</pre>
                  </div>
                  <div v-if="entry.message" class="detail-block">
                    <h4>
                      {{
                        entry.protocol === 's7'
                          ? '说明'
                          : entry.protocol === 'mqtt'
                            ? '消息 / 载荷'
                            : 'WebSocket 消息'
                      }}
                    </h4>
                    <pre>{{ entry.message }}</pre>
                  </div>
                  <div v-if="entry.response_headers" class="detail-block">
                    <h4>响应头</h4>
                    <pre>{{ pretty(entry.response_headers) }}</pre>
                  </div>
                  <div v-if="entry.response_body" class="detail-block">
                    <h4>{{ entry.protocol === 's7' ? '数据 / 返回码' : '响应体' }}</h4>
                    <pre>{{ entry.response_body }}</pre>
                  </div>
                </div>
                <div v-else class="muted">该记录没有更多详情。</div>
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>

    <div v-if="filteredLogs.length > pageSize" class="card log-pagination">
      <span class="muted">每页 {{ pageSize }} 条 · 第 {{ displayPage }} / {{ pageCount }} 页</span>
      <div class="pagination-actions">
        <button class="btn ghost small" type="button" :disabled="displayPage <= 1" @click="goToPage(displayPage - 1)">
          上一页
        </button>
        <button
          class="btn ghost small"
          type="button"
          :disabled="displayPage >= pageCount"
          @click="goToPage(displayPage + 1)"
        >
          下一页
        </button>
      </div>
    </div>
  </section>
</template>
