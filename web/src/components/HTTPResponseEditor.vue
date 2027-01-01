<script setup lang="ts">
import { ref, watch } from 'vue'
import type { Route } from '../types'
import KeyValueEditor from './KeyValueEditor.vue'

const props = defineProps<{
  route: Route
  configDir?: string
}>()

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

function addResponse() {
  if (!props.route.responses) props.route.responses = []
  props.route.responses.push({ status: 200, headers: {}, delay_ms: 0, body: '{}', count: 1 })
}

function removeResponse(index: number) {
  props.route.responses?.splice(index, 1)
}

function clearResponses() {
  props.route.responses = []
}
</script>

<template>
  <div v-if="route.response">
    <div class="section-title">HTTP 响应</div>

    <label class="field">
      <span>代理转发目标（可选，填写后把请求转发到上游并忽略本地响应）</span>
      <input v-model="route.proxy" placeholder="http://127.0.0.1:8080" spellcheck="false" />
    </label>
    <div v-if="route.proxy" class="hint callout callout-row">
      <span class="callout-text">
        命中路由后会把请求转发到该上游地址并记录上游响应；下方本地响应配置与多响应列表不会生效。
        <template v-if="(route.responses || []).length > 0">
          当前仍保留 {{ (route.responses || []).length }} 条多响应配置，保存前需移除或清空代理地址。
        </template>
      </span>
      <button
        v-if="(route.responses || []).length > 0"
        class="btn ghost small"
        type="button"
        @click="clearResponses"
      >
        移除多响应配置
      </button>
    </div>

    <template v-if="!route.proxy">
      <div class="field-row">
        <label class="field status-field">
          <span>状态码</span>
          <input v-model.number="route.response.status" type="number" min="100" max="599" />
        </label>
        <label class="field delay-field">
          <span>延迟 (ms)</span>
          <input v-model.number="route.response.delay_ms" type="number" min="0" />
        </label>
        <div class="check-field">
          <span>连接行为</span>
          <label class="check-box">
            <input v-model="route.response.drop" type="checkbox" />
            <span>直接断开连接</span>
          </label>
        </div>
      </div>
      <div v-if="route.response.drop" class="hint callout">
        命中后先按“延迟”等待，再直接断开 TCP 连接，用于模拟服务端超时或网络异常；响应头与响应体不会发送。
      </div>

      <template v-else>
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
          <div class="template-hints" v-pre>
            <div class="template-hint-row">
              <span class="template-hint-label">模板变量</span>
              <code>{{path "id"}}</code>
              <code>{{query "key"}}</code>
              <code>{{header "X-Token"}}</code>
              <code>{{body}}</code>
              <code>{{uuid}}</code>
              <code>{{now "15:04:05"}}</code>
              <code>{{timestamp}}</code>
              <code>{{randomInt 1 100}}</code>
              <code>{{randomString 8}}</code>
            </div>
          </div>
        </template>
      </template>

      <section class="rule-section">
        <div class="rule-section-head">
          <div class="rule-section-title">
            <span>按次数返回不同响应</span>
            <span class="count-pill">{{ route.responses?.length || 0 }}</span>
          </div>
          <button class="btn ghost small" type="button" @click="addResponse">+ 添加响应</button>
        </div>
        <p class="rule-section-desc">
          配置后按顺序替代上方默认响应：每项返回 count 次（默认 1），全部用完后重复最后一项，可用于模拟“重试后成功”等状态流转。
        </p>
        <div v-if="!(route.responses && route.responses.length)" class="rule-empty">
          暂无多响应配置，命中后始终使用上方默认响应。
        </div>
        <div v-for="(item, index) in route.responses || []" :key="index" class="rule-card">
          <div class="rule-card-head">
            <span class="rule-card-title">响应 #{{ index + 1 }}</span>
            <button class="btn ghost danger small" type="button" @click="removeResponse(index)">删除</button>
          </div>
          <div class="rule-grid">
            <label class="field col-3">
              <span>状态码</span>
              <input v-model.number="item.status" type="number" min="100" max="599" />
            </label>
            <label class="field col-3">
              <span>延迟 (ms)</span>
              <input v-model.number="item.delay_ms" type="number" min="0" />
            </label>
            <label class="field col-3">
              <span>返回次数</span>
              <input v-model.number="item.count" type="number" min="1" />
            </label>
            <div class="check-field col-3">
              <span>连接行为</span>
              <label class="check-box">
                <input v-model="item.drop" type="checkbox" />
                <span>直接断开</span>
              </label>
            </div>
            <div v-if="!item.drop" class="field col-12">
              <span>响应头</span>
              <KeyValueEditor v-model="item.headers" key-placeholder="Header 名称" value-placeholder="Header 值" />
            </div>
            <label v-if="!item.drop" class="field col-12">
              <span>响应体</span>
              <textarea v-model="item.body" class="code" rows="3" spellcheck="false"></textarea>
            </label>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>
