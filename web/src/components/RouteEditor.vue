<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import type { Project, Route } from '../types'
import { copyText, projectBaseURL } from '../utils'
import HTTPResponseEditor from './HTTPResponseEditor.vue'
import KeyValueEditor from './KeyValueEditor.vue'
import SSEEventsEditor from './SSEEventsEditor.vue'
import WebSocketRulesEditor from './WebSocketRulesEditor.vue'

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
    delete route.responses
    delete route.proxy
    delete route.websocket
  } else if (route.protocol === 'websocket') {
    route.method = ''
    if (!route.websocket) route.websocket = { on_connect: [], on_message: [{ match: '*', echo: true }] }
    delete route.response
    delete route.responses
    delete route.proxy
    delete route.sse
    // WebSocket 没有请求体，清理仅 HTTP/SSE 支持的匹配条件，避免保存时校验失败
    delete route.match.body_contains
    delete route.match.json
  }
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
        <span>路径（支持 {name} 参数、* 单段通配与末尾 ** 通配）</span>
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
    <div v-if="route.protocol !== 'websocket'" class="grid-2">
      <div>
        <span class="sub-label">请求体 JSON 字段（精确匹配）</span>
        <KeyValueEditor
          v-model="route.match.json"
          key-placeholder="字段路径（如 user.id）"
          value-placeholder="期望值"
        />
      </div>
      <label class="field">
        <span>请求体包含文本（可选）</span>
        <input v-model="route.match.body_contains" placeholder="仅当请求体包含该文本时命中" />
      </label>
    </div>
    <label class="field">
      <span>路径正则匹配（可选，填写后替代上方路径模板进行匹配）</span>
      <input v-model="route.match.path_regex" placeholder="^/api/users/\d+$" spellcheck="false" />
    </label>

    <HTTPResponseEditor v-if="route.protocol === 'http'" :route="route" :config-dir="configDir" />
    <SSEEventsEditor v-else-if="route.protocol === 'sse'" :route="route" />
    <WebSocketRulesEditor v-else-if="route.protocol === 'websocket'" :route="route" />
  </div>
</template>
