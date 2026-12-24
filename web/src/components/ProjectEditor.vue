<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import type { Project } from '../types'
import { copyText, projectBaseURL } from '../utils'

const props = defineProps<{
  project: Project
  projectCount: number
}>()

const emit = defineEmits<{
  delete: []
}>()

const baseURL = computed(() => projectBaseURL(props.project))
const copied = ref(false)
let copyTimer: number | undefined

async function copyBaseURL() {
  if (!(await copyText(baseURL.value))) return
  copied.value = true
  window.clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => {
    copied.value = false
  }, 1500)
}

onBeforeUnmount(() => window.clearTimeout(copyTimer))

function removeProject() {
  if (props.projectCount <= 1) return
  if (!window.confirm(`确定删除项目「${props.project.name}」及其全部路由吗？`)) return
  emit('delete')
}
</script>

<template>
  <div class="route-editor card">
    <div class="project-editor-head">
      <div>
        <div class="section-title">项目设置</div>
        <p class="muted">每个项目拥有独立的模拟监听地址与端口，保存后立即生效。</p>
      </div>
      <button
        class="btn ghost danger"
        type="button"
        :disabled="projectCount <= 1"
        :title="projectCount <= 1 ? '至少保留一个项目' : '删除当前项目及其全部路由'"
        @click="removeProject"
      >
        删除项目
      </button>
    </div>

    <div class="field-row">
      <label class="field grow">
        <span>项目名称</span>
        <input v-model="project.name" placeholder="例如：用户服务" />
      </label>
    </div>

    <div class="field-row">
      <label class="field grow">
        <span>监听地址 host</span>
        <input v-model="project.host" placeholder="127.0.0.1" />
      </label>
      <label class="field port-field">
        <span>模拟端口 mock_port</span>
        <input v-model.number="project.mock_port" type="number" min="1" max="65535" />
      </label>
    </div>

    <div class="hint callout callout-row">
      <span class="callout-text">
        模拟地址：<code>{{ baseURL }}</code>
      </span>
      <button class="btn ghost small" type="button" @click="copyBaseURL">
        {{ copied ? '已复制' : '复制' }}
      </button>
    </div>

    <label class="checkbox-field standalone">
      <input v-model="project.cors" type="checkbox" />
      <span>启用 CORS（自动处理 OPTIONS 预检，并附加跨域响应头）</span>
    </label>

    <div class="section-title">HTTPS / WSS</div>
    <label class="checkbox-field standalone">
      <input v-model="project.tls.enabled" type="checkbox" />
      <span>启用 TLS（当前项目的模拟服务使用 HTTPS / WSS / MQTTS）</span>
    </label>
    <div class="field-row" :class="{ disabled: !project.tls.enabled }">
      <label class="field grow">
        <span>证书文件 cert_file（留空则自动生成自签证书）</span>
        <input v-model="project.tls.cert_file" :disabled="!project.tls.enabled" placeholder="例如 certs/server.crt" />
      </label>
      <label class="field grow">
        <span>私钥文件 key_file</span>
        <input v-model="project.tls.key_file" :disabled="!project.tls.enabled" placeholder="例如 certs/server.key" />
      </label>
    </div>
    <div class="hint">
      启用 TLS 且未配置证书时，ProtoMock 会在启动或保存时生成仅用于本地联调的自签证书；客户端需忽略证书校验（curl 加
      <code>-k</code>）。
    </div>
    <div class="hint">
      提示：修改监听地址、端口或 TLS 后点击“保存并应用”会立即切换监听；若端口被占用会提示错误并保留原有监听。
    </div>
  </div>
</template>
