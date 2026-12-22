<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import type { Config, Health, Route } from '../types'
import KeyValueEditor from './KeyValueEditor.vue'

const props = defineProps<{
  config: Config
  health: Health | null
  saving: boolean
}>()

const emit = defineEmits<{
  save: []
}>()

const methods = ['*', 'GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS']
const selectedId = ref<string>(props.config.routes[0]?.id ?? '')

watch(
  () => props.config.routes,
  (routes) => {
    if (routes.length === 0) {
      selectedId.value = ''
      return
    }
    if (!routes.some((route) => route.id === selectedId.value)) {
      selectedId.value = routes[0].id
    }
  },
)

const selected = computed<Route | undefined>(() => {
  const routes = props.config.routes
  return routes.find((route) => route.id === selectedId.value) ?? routes[0]
})

function selectRoute(id: string) {
  selectedId.value = id
}

function addRoute() {
  const route: Route = {
    id: 'route-' + Math.random().toString(16).slice(2, 10),
    name: '新路由',
    protocol: 'http',
    method: 'GET',
    path: '/api/new',
    match: {},
    response: {
      status: 200,
      headers: { 'Content-Type': 'application/json; charset=utf-8' },
      delay_ms: 0,
      body: '{\n  "ok": true\n}\n',
    },
  }
  props.config.routes.push(route)
  selectedId.value = route.id
}

function removeRoute() {
  const routes = props.config.routes
  const index = routes.findIndex((route) => route.id === selectedId.value)
  if (index < 0) return
  routes.splice(index, 1)
  selectedId.value = routes[Math.min(index, routes.length - 1)]?.id ?? ''
}

function onProtocolChange() {
  const route = selected.value
  if (!route) return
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
  const route = selected.value
  if (!route) return undefined
  if (!route.websocket) route.websocket = {}
  if (!route.websocket.on_connect) route.websocket.on_connect = []
  if (!route.websocket.on_message) route.websocket.on_message = []
  return route.websocket
}

function addConnectMessage() {
  ensureWebSocket()?.on_connect!.push({ delay_ms: 0, send: '{"type":"hello"}' })
}

function removeConnectMessage(index: number) {
  selected.value?.websocket?.on_connect?.splice(index, 1)
}

function addMessageRule() {
  ensureWebSocket()?.on_message!.push({ match: '*', echo: true })
}

function removeMessageRule(index: number) {
  selected.value?.websocket?.on_message?.splice(index, 1)
}

function addSSEEvent() {
  const route = selected.value
  if (!route) return
  if (!route.sse) route.sse = { events: [] }
  route.sse.events.push({ event: 'message', data: '{"seq": {{seq}}}', interval_ms: 1000, count: 1 })
}

function removeSSEEvent(index: number) {
  selected.value?.sse?.events.splice(index, 1)
}

function displayProtocol(protocol: string): string {
  if (protocol === 'websocket') return 'WS'
  return protocol.toUpperCase()
}

function methodLabel(route: Route): string {
  if (route.protocol === 'websocket') return 'WS'
  if (route.protocol === 'sse') return 'GET'
  return route.method === '*' ? 'ANY' : route.method || 'GET'
}

function pathPreview(path: string): string {
  return path.replace(/\{[^}]+\}/g, '1')
}

function mockURL(): string {
  return props.health?.mock_url ?? 'http://127.0.0.1:3000'
}

onMounted(() => {
  if (!selectedId.value && props.config.routes.length > 0) {
    selectedId.value = props.config.routes[0].id
  }
})
</script>

<template>
  <section class="panel">
    <div class="panel-header">
      <div>
        <h2>模拟路由</h2>
        <p class="muted">配置路径与响应即可直接调通接口；路由顺序即匹配顺序，第一条命中生效。</p>
      </div>
      <div class="panel-actions">
        <button class="btn ghost danger" type="button" :disabled="!selected" @click="removeRoute">删除路由</button>
        <button class="btn primary" type="button" :disabled="saving" @click="emit('save')">
          {{ saving ? '保存中...' : '保存并应用' }}
        </button>
      </div>
    </div>

    <div class="routes-layout">
      <aside class="route-list card">
        <div class="route-list-head">
          <span>路由列表（{{ config.routes.length }}）</span>
          <button class="btn primary small" type="button" @click="addRoute">+ 新增</button>
        </div>
        <div v-if="config.routes.length === 0" class="empty">还没有路由，点击“新增”创建第一条。</div>
        <button
          v-for="route in config.routes"
          :key="route.id"
          type="button"
          :class="['route-item', { active: selected?.id === route.id }]"
          @click="selectRoute(route.id)"
        >
          <span :class="['badge', 'protocol-' + route.protocol]">{{ displayProtocol(route.protocol) }}</span>
          <span class="route-item-main">
            <span class="route-item-name">{{ route.name || route.path }}</span>
            <span class="route-item-path"><b>{{ methodLabel(route) }}</b> {{ route.path }}</span>
          </span>
        </button>
      </aside>

      <div v-if="selected" class="route-editor card">
        <div class="field-row">
          <label class="field grow">
            <span>名称</span>
            <input v-model="selected.name" placeholder="例如：用户详情" />
          </label>
          <label class="field protocol-select">
            <span>协议</span>
            <select v-model="selected.protocol" @change="onProtocolChange">
              <option value="http">HTTP</option>
              <option value="sse">SSE</option>
              <option value="websocket">WebSocket</option>
            </select>
          </label>
        </div>

        <div class="field-row">
          <label v-if="selected.protocol !== 'websocket'" class="field method-select">
            <span>方法</span>
            <select v-if="selected.protocol === 'http'" v-model="selected.method">
              <option v-for="method in methods" :key="method" :value="method">
                {{ method === '*' ? 'ANY' : method }}
              </option>
            </select>
            <input v-else value="GET" disabled />
            <span class="lock-hint">SSE 仅支持 GET</span>
          </label>
          <label class="field grow">
            <span>路径（支持 {name} 路径参数）</span>
            <input v-model="selected.path" placeholder="/api/users/{id}" spellcheck="false" />
          </label>
        </div>

        <div class="hint callout">
          模拟地址：
          <code>{{ mockURL() }}{{ pathPreview(selected.path) }}</code>
        </div>

        <div class="section-title">匹配条件（可选）</div>
        <div class="grid-2">
          <div>
            <span class="sub-label">查询参数（精确匹配）</span>
            <KeyValueEditor v-model="selected.match.query" key-placeholder="参数名" value-placeholder="期望值" />
          </div>
          <div>
            <span class="sub-label">请求头（精确匹配）</span>
            <KeyValueEditor v-model="selected.match.headers" key-placeholder="Header 名称" value-placeholder="期望值" />
          </div>
        </div>
        <label v-if="selected.protocol !== 'websocket'" class="field">
          <span>请求体包含文本（可选）</span>
          <input v-model="selected.match.body_contains" placeholder="仅当请求体包含该文本时命中" />
        </label>

        <template v-if="selected.protocol === 'http' && selected.response">
          <div class="section-title">HTTP 响应</div>
          <div class="field-row">
            <label class="field status-field">
              <span>状态码</span>
              <input v-model.number="selected.response.status" type="number" min="100" max="599" />
            </label>
            <label class="field delay-field">
              <span>延迟 (ms)</span>
              <input v-model.number="selected.response.delay_ms" type="number" min="0" />
            </label>
          </div>
          <div class="field">
            <span>响应头（Content-Type 留空时默认 application/json）</span>
            <KeyValueEditor v-model="selected.response.headers" key-placeholder="Header 名称" value-placeholder="Header 值" />
          </div>
          <label class="field">
            <span>响应体</span>
            <textarea v-model="selected.response.body" class="code" rows="13" spellcheck="false"></textarea>
          </label>
          <div class="hint" v-pre>
            模板变量：<code>{{path "id"}}</code> <code>{{query "key"}}</code> <code>{{header "X-Token"}}</code>
            <code>{{body}}</code> <code>{{uuid}}</code> <code>{{now "15:04:05"}}</code>
            <code>{{timestamp}}</code> <code>{{randomInt 1 100}}</code> <code>{{randomString 8}}</code>
          </div>
        </template>

        <template v-if="selected.protocol === 'sse' && selected.sse">
          <div class="section-title">SSE 事件流</div>
          <div v-for="(event, index) in selected.sse.events" :key="index" class="sub-card">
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

        <template v-if="selected.protocol === 'websocket' && selected.websocket">
          <div class="section-title">WebSocket 行为</div>
          <span class="sub-label">连接建立后主动推送</span>
          <div v-for="(item, index) in selected.websocket.on_connect || []" :key="'connect-' + index" class="sub-card">
            <div class="field-row">
              <label class="field delay-field">
                <span>延迟 (ms)</span>
                <input v-model.number="item.delay_ms" type="number" min="0" />
              </label>
              <label class="field grow">
                <span>推送内容</span>
                <input v-model="item.send" spellcheck="false" />
              </label>
              <button class="btn ghost danger small" type="button" @click="removeConnectMessage(index)">删除</button>
            </div>
          </div>
          <button class="btn ghost" type="button" @click="addConnectMessage">+ 添加连接消息</button>

          <span class="sub-label spaced">收到客户端消息时（按顺序仅应用第一条命中规则）</span>
          <div v-for="(rule, index) in selected.websocket.on_message || []" :key="'rule-' + index" class="sub-card">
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
              <span v-pre>回复内容（支持模板，{{message}} 为收到的消息）</span>
              <textarea v-model="rule.send" class="code" rows="3" spellcheck="false"></textarea>
            </label>
          </div>
          <button class="btn ghost" type="button" @click="addMessageRule">+ 添加响应规则</button>
          <div class="hint" v-pre>
            消息模板可用：<code>{{message}}</code> <code>{{path "id"}}</code> <code>{{query "key"}}</code>
            <code>{{uuid}}</code> <code>{{now "15:04:05"}}</code> <code>{{randomString 8}}</code>。
          </div>
        </template>
      </div>
      <div v-else class="route-editor card empty">请选择或新增一条路由。</div>
    </div>
  </section>
</template>
