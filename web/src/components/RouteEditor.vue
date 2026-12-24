<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import type { Project, Route } from '../types'
import { copyText, projectBaseURL } from '../utils'
import KeyValueEditor from './KeyValueEditor.vue'

const props = defineProps<{
  project: Project
  route: Route
  configPath: string
  projects: Project[]
}>()

const emit = defineEmits<{
  move: [targetProjectId: string]
}>()

const methods = ['*', 'GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS']

const mockBaseURL = computed(() => {
  const baseURL = projectBaseURL(props.project)
  return props.route.protocol === 'websocket' ? baseURL.replace(/^http/, 'ws') : baseURL
})
const fullMockURL = computed(() => mockBaseURL.value + pathPreview(props.route.path))
const configDir = computed(() => {
  const value = props.configPath.trim()
  if (!value) return ''
  return value.replace(/[\\/][^\\/]+$/, '')
})
const otherProjects = computed(() => props.projects.filter((project) => project.id !== props.project.id))
const moveTargetId = ref('')

watch(
  () => props.project.id,
  () => {
    moveTargetId.value = ''
  },
)

function moveToProject() {
  if (!moveTargetId.value) return
  emit('move', moveTargetId.value)
  moveTargetId.value = ''
}

const copied = ref(false)
let copyTimer: number | undefined

const bodyMode = ref<'inline' | 'file'>('inline')
let inlineBodyCache = ''

watch(
  () => props.route,
  (route) => {
    bodyMode.value = route.response?.body_file ? 'file' : 'inline'
    inlineBodyCache = ''
  },
  { immediate: true },
)

function setBodyMode(mode: 'inline' | 'file') {
  const response = props.route.response
  if (!response || bodyMode.value === mode) return
  if (mode === 'file') {
    if (response.body.trim() !== '') {
      if (!window.confirm('切换到本地文件模式会清空当前内联响应体，确定继续吗？')) return
      inlineBodyCache = response.body
      response.body = ''
    }
    bodyMode.value = 'file'
    return
  }
  response.body_file = ''
  if (inlineBodyCache && !response.body) response.body = inlineBodyCache
  inlineBodyCache = ''
  bodyMode.value = 'inline'
}

function pathPreview(path: string): string {
  return path.replace(/\{[^}]+\}/g, '1')
}

async function copyMockAddress() {
  if (!(await copyText(fullMockURL.value))) return
  copied.value = true
  window.clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => {
    copied.value = false
  }, 1500)
}

onBeforeUnmount(() => window.clearTimeout(copyTimer))

function onProtocolChange() {
  const route = props.route
  if (route.protocol === 'http') {
    route.method = route.method && route.method !== '' ? route.method : 'GET'
    if (!route.response) route.response = { status: 200, headers: {}, delay_ms: 0, body: '' }
    delete route.sse
    delete route.websocket
  } else if (route.protocol === 'sse') {
    route.method = 'GET'
    if (!route.sse) {
      route.sse = { events: [{ event: 'message', data: '{"seq": {{seq}}}', interval_ms: 1000, count: 3 }] }
    }
    delete route.response
    delete route.websocket
  } else if (route.protocol === 'websocket') {
    route.method = ''
    if (!route.websocket) route.websocket = { on_connect: [], on_message: [{ match: '*', echo: true }] }
    delete route.response
    delete route.sse
  }
}

function ensureWebSocket(): NonNullable<Route['websocket']> | undefined {
  const route = props.route
  if (!route.websocket) route.websocket = {}
  if (!route.websocket.on_connect) route.websocket.on_connect = []
  if (!route.websocket.on_message) route.websocket.on_message = []
  return route.websocket
}

function addConnectMessage() {
  ensureWebSocket()?.on_connect!.push({ delay_ms: 0, interval_ms: 0, count: 1, send: '{"type":"hello"}' })
}

function removeConnectMessage(index: number) {
  props.route.websocket?.on_connect?.splice(index, 1)
}

function addMessageRule() {
  ensureWebSocket()?.on_message!.push({ match: '*', echo: true })
}

function removeMessageRule(index: number) {
  props.route.websocket?.on_message?.splice(index, 1)
}

function addSSEEvent() {
  const route = props.route
  if (!route.sse) route.sse = { events: [] }
  route.sse.events.push({ event: 'message', data: '{"seq": {{seq}}}', interval_ms: 1000, count: 1 })
}

function removeSSEEvent(index: number) {
  props.route.sse?.events.splice(index, 1)
}
</script>

<template>
  <div class="route-editor card">
    <div class="route-toolbar">
      <span class="muted route-toolbar-hint">左侧列表可拖拽手柄调整匹配顺序，第一条命中生效。</span>
      <div v-if="otherProjects.length > 0" class="move-route-control">
        <select v-model="moveTargetId" aria-label="选择目标项目">
          <option value="">移动到项目…</option>
          <option v-for="item in otherProjects" :key="item.id" :value="item.id">
            {{ item.name || '未命名项目' }}
          </option>
        </select>
        <button class="btn ghost small" type="button" :disabled="!moveTargetId" @click="moveToProject">移动</button>
      </div>
    </div>

    <div class="field-row">
      <label class="field grow">
        <span>名称</span>
        <input v-model="route.name" placeholder="例如：用户详情" />
      </label>
      <label class="field protocol-select">
        <span>协议</span>
        <select v-model="route.protocol" @change="onProtocolChange">
          <option value="http">HTTP</option>
          <option value="sse">SSE</option>
          <option value="websocket">WebSocket</option>
        </select>
      </label>
    </div>

    <div class="field-row">
      <label v-if="route.protocol !== 'websocket'" class="field method-select">
        <span>
          方法
          <em v-if="route.protocol === 'sse'" class="lock-hint">· SSE 仅支持 GET</em>
        </span>
        <select v-if="route.protocol === 'http'" v-model="route.method">
          <option v-for="method in methods" :key="method" :value="method">
            {{ method === '*' ? 'ANY' : method }}
          </option>
        </select>
        <input v-else value="GET" disabled />
      </label>
      <label class="field grow">
        <span>路径（支持 {name} 路径参数）</span>
        <input v-model="route.path" placeholder="/api/users/{id}" spellcheck="false" />
      </label>
    </div>

    <div class="hint callout callout-row">
      <span class="callout-text">
        模拟地址：<code>{{ fullMockURL }}</code>
      </span>
      <button class="btn ghost small" type="button" @click="copyMockAddress">
        {{ copied ? '已复制' : '复制' }}
      </button>
    </div>

    <div class="section-title">匹配条件（可选）</div>
    <div class="grid-2">
      <div>
        <span class="sub-label">查询参数（精确匹配）</span>
        <KeyValueEditor v-model="route.match.query" key-placeholder="参数名" value-placeholder="期望值" />
      </div>
      <div>
        <span class="sub-label">请求头（精确匹配）</span>
        <KeyValueEditor v-model="route.match.headers" key-placeholder="Header 名称" value-placeholder="期望值" />
      </div>
    </div>
    <label v-if="route.protocol !== 'websocket'" class="field">
      <span>请求体包含文本（可选）</span>
      <input v-model="route.match.body_contains" placeholder="仅当请求体包含该文本时命中" />
    </label>

    <template v-if="route.protocol === 'http' && route.response">
      <div class="section-title">HTTP 响应</div>
      <div class="field-row">
        <label class="field status-field">
          <span>状态码</span>
          <input v-model.number="route.response.status" type="number" min="100" max="599" />
        </label>
        <label class="field delay-field">
          <span>延迟 (ms)</span>
          <input v-model.number="route.response.delay_ms" type="number" min="0" />
        </label>
      </div>
      <div class="field">
        <span>响应头（Content-Type 留空时默认 application/json；文件模式按扩展名推断）</span>
        <KeyValueEditor v-model="route.response.headers" key-placeholder="Header 名称" value-placeholder="Header 值" />
      </div>
      <div class="field">
        <span>响应体来源</span>
        <div class="segmented">
          <button
            type="button"
            :class="['segmented-btn', { active: bodyMode === 'inline' }]"
            @click="setBodyMode('inline')"
          >
            内联文本
          </button>
          <button
            type="button"
            :class="['segmented-btn', { active: bodyMode === 'file' }]"
            @click="setBodyMode('file')"
          >
            本地文件
          </button>
        </div>
      </div>
      <template v-if="bodyMode === 'file'">
        <label class="field">
          <span>响应文件路径（相对于配置文件所在目录，或绝对路径）</span>
          <input v-model="route.response.body_file" placeholder="例如 fixtures/users.json" spellcheck="false" />
        </label>
        <div class="hint">
          当前配置文件目录：<code>{{ configDir || '-' }}</code>。填写相对路径时会在此目录下查找，例如
          <code>fixtures/users.json</code>。
        </div>
        <div class="hint">
          文件内容将原样流式返回，不做模板渲染；修改文件后下次请求立即生效，无需重新保存。未在响应头中设置
          Content-Type 时按文件扩展名推断。
        </div>
      </template>
      <template v-else>
        <label class="field">
          <span>响应体</span>
          <textarea v-model="route.response.body" class="code" rows="13" spellcheck="false"></textarea>
        </label>
        <div class="hint" v-pre>
          模板变量：<code>{{path "id"}}</code> <code>{{query "key"}}</code> <code>{{header "X-Token"}}</code>
          <code>{{body}}</code> <code>{{uuid}}</code> <code>{{now "15:04:05"}}</code>
          <code>{{timestamp}}</code> <code>{{randomInt 1 100}}</code> <code>{{randomString 8}}</code>
        </div>
      </template>
    </template>

    <template v-if="route.protocol === 'sse' && route.sse">
      <div class="section-title">SSE 事件流</div>
      <div v-for="(event, index) in route.sse.events" :key="index" class="sub-card">
        <div class="field-row">
          <label class="field grow">
            <span>事件名 event</span>
            <input v-model="event.event" placeholder="message" />
          </label>
          <label class="field interval-field">
            <span>间隔 (ms)</span>
            <input v-model.number="event.interval_ms" type="number" min="0" />
          </label>
          <label class="field count-field">
            <span>次数</span>
            <input v-model.number="event.count" type="number" min="1" />
          </label>
          <button class="btn ghost danger small" type="button" @click="removeSSEEvent(index)">删除</button>
        </div>
        <label class="field">
          <span v-pre>数据 data（支持模板，{{seq}} 为事件序号）</span>
          <textarea v-model="event.data" class="code" rows="4" spellcheck="false"></textarea>
        </label>
      </div>
      <button class="btn ghost" type="button" @click="addSSEEvent">+ 添加事件</button>
      <div class="hint" v-pre>
        访问该路径即建立 SSE 流，响应头为 <code>text/event-stream</code>；每条事件按 <code>event / data</code> 格式推送并自动 flush。
      </div>
    </template>

    <template v-if="route.protocol === 'websocket' && route.websocket">
      <div class="section-title">WebSocket 行为</div>
      <span class="sub-label">连接建立后主动推送</span>
      <div v-for="(item, index) in route.websocket.on_connect || []" :key="'connect-' + index" class="sub-card">
        <div class="field-row">
          <label class="field delay-field">
            <span>延迟 (ms)</span>
            <input v-model.number="item.delay_ms" type="number" min="0" />
          </label>
          <label class="field interval-field">
            <span>间隔 (ms)</span>
            <input v-model.number="item.interval_ms" type="number" min="0" placeholder="0=单次" />
          </label>
          <label class="field count-field">
            <span>次数</span>
            <input v-model.number="item.count" type="number" min="0" placeholder="0=持续" />
          </label>
          <button class="btn ghost danger small" type="button" @click="removeConnectMessage(index)">删除</button>
        </div>
        <label class="field">
          <span v-pre>推送内容（支持模板，{{seq}} 为主动推送序号）</span>
          <textarea v-model="item.send" class="code" rows="3" spellcheck="false"></textarea>
        </label>
      </div>
      <button class="btn ghost" type="button" @click="addConnectMessage">+ 添加连接消息</button>
      <div class="hint">
        间隔为 0 时仅在延迟后发送一次；间隔大于 0 时首次按延迟发送（延迟为 0 立即发），之后每隔指定间隔推送，
        次数为 0 或留空表示持续推送到连接断开。周期推送在后台独立执行，不会阻塞客户端消息回复。
      </div>

      <span class="sub-label spaced">收到客户端消息时（按顺序仅应用第一条命中规则；删空则不回复）</span>
      <div v-for="(rule, index) in route.websocket.on_message || []" :key="'rule-' + index" class="sub-card">
        <div class="field-row">
          <label class="field grow">
            <span>匹配消息（* 表示任意消息）</span>
            <input v-model="rule.match" placeholder="ping" />
          </label>
          <label class="field delay-field">
            <span>延迟 (ms)</span>
            <input v-model.number="rule.delay_ms" type="number" min="0" />
          </label>
          <label class="checkbox-field">
            <input v-model="rule.echo" type="checkbox" />
            <span>回显原消息</span>
          </label>
          <button class="btn ghost danger small" type="button" @click="removeMessageRule(index)">删除</button>
        </div>
        <label class="field">
          <span v-pre>回复内容（支持模板，{{message}} 为收到的消息，{{seq}} 为回复序号）</span>
          <textarea v-model="rule.send" class="code" rows="3" spellcheck="false"></textarea>
        </label>
      </div>
      <button class="btn ghost" type="button" @click="addMessageRule">+ 添加响应规则</button>
      <div class="hint" v-pre>
        消息模板可用：<code>{{seq}}</code>（从 1 递增） <code>{{message}}</code> <code>{{path "id"}}</code>
        <code>{{query "key"}}</code> <code>{{timestamp}}</code> <code>{{now "15:04:05"}}</code>
        <code>{{uuid}}</code> <code>{{randomInt 1 100}}</code> <code>{{randomString 8}}</code>。
      </div>
    </template>
  </div>
</template>
