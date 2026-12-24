<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import type { Health, LogEntry } from '../types'

defineProps<{ health: Health | null }>()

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
]
const search = ref('')
const expandedId = ref<number | null>(null)
const pageSize = 50
const currentPage = ref(1)
let source: EventSource | null = null

const filteredLogs = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  return logs.value.filter((entry) => {
    if (protocolFilter.value !== 'all' && entry.protocol !== protocolFilter.value) return false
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

watch([protocolFilter, search], () => {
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
  try {
    await api.clearLogs()
    logs.value = []
    expandedId.value = null
    currentPage.value = 1
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
  }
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
  if (entry.protocol === 'mqtt') {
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
})
</script>

<template>
  <section class="panel">
    <div class="panel-header">
      <div>
        <h2>请求日志</h2>
        <p class="muted">
          实时查看模拟服务的 HTTP、SSE、WebSocket 与 MQTT 交互；仅保留最近 500 条（内存中，重启后清空），每页显示 50 条，点击任意一行展开详情。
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
      <input v-model="search" class="search-input" placeholder="搜索路径、路由、消息..." />
      <span class="muted log-count">{{ filteredLogs.length }} 条</span>
    </div>

    <div v-if="error" class="error-box">{{ error }}</div>

    <div class="card logs-table-wrap">
      <div v-if="loading" class="empty">加载日志中...</div>
      <div v-else-if="filteredLogs.length === 0" class="empty">
        暂无日志。用 Postman、curl、浏览器、WebSocket 或 MQTT 客户端请求模拟地址后，这里会实时出现记录。
        <div v-if="health?.projects && health.projects.length > 0" class="hint">
          <div v-for="project in health.projects" :key="project.id">
            {{ project.name }}：<code>{{ project.mock_url }}</code>
            <template v-if="project.mqtt_url"> / <code>{{ project.mqtt_url }}</code></template>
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
                    <h4>请求体</h4>
                    <pre>{{ entry.request_body }}</pre>
                  </div>
                  <div v-if="entry.protocol === 'mqtt' && entry.path" class="detail-block">
                    <h4>主题</h4>
                    <pre>{{ entry.path }}</pre>
                  </div>
                  <div v-if="entry.message" class="detail-block">
                    <h4>{{ entry.protocol === 'mqtt' ? '消息 / 载荷' : 'WebSocket 消息' }}</h4>
                    <pre>{{ entry.message }}</pre>
                  </div>
                  <div v-if="entry.response_headers" class="detail-block">
                    <h4>响应头</h4>
                    <pre>{{ pretty(entry.response_headers) }}</pre>
                  </div>
                  <div v-if="entry.response_body" class="detail-block">
                    <h4>响应体</h4>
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
