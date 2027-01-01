<script setup lang="ts">
import type { Route } from '../types'
import KeyValueEditor from './KeyValueEditor.vue'

const props = defineProps<{
  route: Route
}>()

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
</script>

<template>
  <div v-if="route.protocol === 'websocket' && route.websocket">
    <section class="rule-section">
      <div class="rule-section-head">
        <div class="rule-section-title">
          <span>连接后主动推送</span>
          <span class="count-pill">{{ (route.websocket.on_connect || []).length }}</span>
        </div>
        <button class="btn ghost small" type="button" @click="addConnectMessage">+ 添加连接消息</button>
      </div>
      <p class="rule-section-desc">
        间隔为 0 时仅在延迟后发送一次；间隔大于 0 时首次按延迟发送（延迟为 0 立即发），之后每隔指定间隔推送，次数为 0 或留空表示持续推送到连接断开。周期推送在后台独立执行，不会阻塞客户端消息回复。
      </p>
      <div v-if="!(route.websocket.on_connect && route.websocket.on_connect.length)" class="rule-empty">
        暂无连接消息，点击右上角“添加连接消息”创建。
      </div>
      <div v-for="(item, index) in route.websocket.on_connect || []" :key="'connect-' + index" class="rule-card">
        <div class="rule-card-head">
          <span class="rule-card-title">推送 #{{ index + 1 }}</span>
          <button class="btn ghost danger small" type="button" @click="removeConnectMessage(index)">删除</button>
        </div>
        <div class="rule-grid">
          <label class="field col-4">
            <span>延迟 (ms)</span>
            <input v-model.number="item.delay_ms" type="number" min="0" />
          </label>
          <label class="field col-4">
            <span>间隔 (ms)</span>
            <input v-model.number="item.interval_ms" type="number" min="0" placeholder="0=单次" />
          </label>
          <label class="field col-4">
            <span>次数</span>
            <input v-model.number="item.count" type="number" min="0" placeholder="0=持续" />
          </label>
          <label class="field col-12">
            <span v-pre>推送内容（支持模板，{{seq}} 为主动推送序号）</span>
            <textarea v-model="item.send" class="code" rows="3" spellcheck="false"></textarea>
          </label>
        </div>
      </div>
    </section>

    <section class="rule-section">
      <div class="rule-section-head">
        <div class="rule-section-title">
          <span>收到客户端消息时回复</span>
          <span class="count-pill">{{ (route.websocket.on_message || []).length }}</span>
        </div>
        <button class="btn ghost small" type="button" @click="addMessageRule">+ 添加响应规则</button>
      </div>
      <p class="rule-section-desc">
        按顺序仅应用第一条命中规则：支持精确匹配（* 为任意消息）、正则匹配（match_regex）与 JSON 字段匹配（match_json，需全部满足）；规则列表删空后不再回复客户端消息。
      </p>
      <div v-if="!(route.websocket.on_message && route.websocket.on_message.length)" class="rule-empty">
        暂无响应规则，点击右上角“添加响应规则”创建；删除全部规则后不再回复客户端消息。
      </div>
      <div v-for="(rule, index) in route.websocket.on_message || []" :key="'rule-' + index" class="rule-card">
        <div class="rule-card-head">
          <span class="rule-card-title">响应规则 #{{ index + 1 }}</span>
          <button class="btn ghost danger small" type="button" @click="removeMessageRule(index)">删除</button>
        </div>
        <div class="rule-grid">
          <label class="field col-6">
            <span>匹配消息（* 表示任意消息）</span>
            <input v-model="rule.match" placeholder="ping" />
          </label>
          <label class="field col-3">
            <span>延迟 (ms)</span>
            <input v-model.number="rule.delay_ms" type="number" min="0" />
          </label>
          <div class="check-field col-3">
            <span>回显</span>
            <label class="check-box">
              <input v-model="rule.echo" type="checkbox" />
              <span>回显原消息</span>
            </label>
          </div>
          <label class="field col-6">
            <span>正则匹配（可选，填写后替代上方精确匹配）</span>
            <input v-model="rule.match_regex" placeholder="^ping-\d+$" spellcheck="false" />
          </label>
          <div class="field col-6">
            <span>JSON 字段匹配（可选，消息需为合法 JSON 且全部字段满足）</span>
            <KeyValueEditor
              v-model="rule.match_json"
              key-placeholder="字段路径（如 type）"
              value-placeholder="期望值"
            />
          </div>
          <label class="field col-12">
            <span v-pre>回复内容（支持模板，{{message}} 为收到的消息，{{seq}} 为回复序号）</span>
            <textarea v-model="rule.send" class="code" rows="3" spellcheck="false"></textarea>
          </label>
        </div>
      </div>
    </section>

    <div class="template-hints" v-pre>
      <div class="template-hint-row">
        <span class="template-hint-label">消息模板</span>
        <code>{{seq}}</code>
        <span>（从 1 递增）</span>
        <code>{{message}}</code>
        <code>{{path "id"}}</code>
        <code>{{query "key"}}</code>
        <code>{{timestamp}}</code>
        <code>{{now "15:04:05"}}</code>
        <code>{{uuid}}</code>
        <code>{{randomInt 1 100}}</code>
        <code>{{randomString 8}}</code>
      </div>
    </div>
  </div>
</template>
