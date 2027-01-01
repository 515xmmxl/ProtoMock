<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Config, Health } from '../types'
import { projectBaseURL, projectMQTTURL } from '../utils'

const props = defineProps<{
  config: Config
  health: Health | null
  saving: boolean
  dirty?: boolean
}>()

const emit = defineEmits<{
  save: []
  reload: []
  'import-config': [file: File]
  'export-config': []
}>()

const importInput = ref<HTMLInputElement | null>(null)

function triggerImport() {
  importInput.value?.click()
}

function onImportFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  emit('import-config', file)
}

const firstProjectURL = computed(() => {
  const project = props.config.projects[0]
  return project ? projectBaseURL(project) : 'http://127.0.0.1:3000'
})

const firstProjectWSURL = computed(() => firstProjectURL.value.replace(/^http/, 'ws'))
const firstProjectMQTTEnabled = computed(() => Boolean(props.config.projects[0]?.mqtt?.enabled))
const firstProjectMQTTURL = computed(() => {
  const project = props.config.projects[0]
  return project ? projectMQTTURL(project) : 'mqtt://127.0.0.1:1883'
})
</script>

<template>
  <section class="panel">
    <div class="panel-header">
      <div>
        <h2>服务设置</h2>
        <p class="muted">
          管理台监听地址与端口保存后自动生效；各项目的模拟地址、端口、CORS 与 TLS 请在“模拟路由 → 项目设置”中配置。
        </p>
      </div>
      <div class="panel-actions">
        <span v-if="dirty" class="unsaved-hint">有未保存修改</span>
        <button
          class="btn ghost"
          type="button"
          title="丢弃当前未保存的修改，重新读取磁盘上的配置文件并应用"
          @click="emit('reload')"
        >
          从文件重新加载
        </button>
        <button class="btn primary" type="button" :disabled="saving" @click="emit('save')">
          {{ saving ? '保存中...' : '保存并应用' }}
        </button>
      </div>
    </div>

    <div class="settings-layout">
      <div class="card settings-card">
        <div class="section-title">管理台监听</div>
        <div class="field-row">
          <label class="field grow">
            <span>监听地址 host</span>
            <input v-model="config.admin.host" placeholder="127.0.0.1" />
          </label>
          <label class="field port-field">
            <span>管理台端口 admin_port</span>
            <input v-model.number="config.admin.admin_port" type="number" min="1" max="65535" />
          </label>
        </div>
        <div class="hint">
          修改管理台地址或端口保存后，服务会自动切换到新地址，页面将跟随跳转；若新端口被占用会提示错误并保留原有监听。
        </div>

        <div class="section-title">请求日志</div>
        <div class="field-row">
          <label class="field port-field">
            <span>保留条数上限</span>
            <input v-model.number="config.log_limit" type="number" min="1" max="10000" placeholder="500" />
          </label>
        </div>
        <div class="hint">
          日志仅保存在内存中，超过上限后自动丢弃最旧记录（默认 500 条）；保存后立即生效。手工编辑配置文件保存后也会自动热重载。
        </div>

        <div class="section-title">模拟服务项目</div>
        <div v-if="config.projects.length === 0" class="empty">暂无项目</div>
        <div v-for="project in config.projects" :key="project.id" class="project-address-row">
          <span class="project-address-name">{{ project.name || '未命名项目' }}</span>
          <code>{{ projectBaseURL(project) }}</code>
          <code v-if="project.mqtt?.enabled">{{ projectMQTTURL(project) }}</code>
          <span class="muted">{{ project.routes.length }} 条路由</span>
        </div>
        <div class="hint">
          项目监听地址、端口、CORS 与 TLS 请在“模拟路由 → 项目设置”里按项目修改；MQTT 端口与规则在“模拟路由 → MQTT 服务”中配置。
        </div>

        <div class="section-title">配置导入 / 导出</div>
        <div class="config-io-actions">
          <button class="btn ghost" type="button" :disabled="saving" @click="triggerImport">导入配置</button>
          <button class="btn ghost" type="button" :disabled="saving" @click="emit('export-config')">导出配置</button>
          <input
            ref="importInput"
            class="visually-hidden"
            type="file"
            accept=".yaml,.yml,.json"
            @change="onImportFileChange"
          />
        </div>
        <div class="hint">
          导出当前配置为 YAML 文件，可分享给同事或另一台电脑；导入 YAML / JSON 文件会替换当前全部项目与路由并立即生效（兼容旧版 v1
          配置自动迁移）。
        </div>
      </div>

      <div class="card settings-card">
        <div class="section-title">运行信息</div>
        <dl class="info-list">
          <dt>版本</dt>
          <dd>{{ health?.version || '-' }}</dd>
          <dt>管理台地址</dt>
          <dd><code>{{ health?.admin_url || '-' }}</code></dd>
          <dt>配置文件</dt>
          <dd><code>{{ health?.config_path || '-' }}</code></dd>
        </dl>
        <div class="section-title">快速验证</div>
        <div class="snippet">
          <span class="sub-label">HTTP / SSE</span>
          <pre>curl {{ firstProjectURL }}/api/hello</pre>
          <span class="sub-label">WebSocket</span>
          <pre>{{ firstProjectWSURL }}/ws</pre>
          <template v-if="firstProjectMQTTEnabled">
            <span class="sub-label">MQTT</span>
            <pre>{{ firstProjectMQTTURL }}</pre>
          </template>
        </div>
        <div class="hint" v-pre>
          响应模板可用：<code>{{path "id"}}</code> <code>{{query "key"}}</code>
          <code>{{header "X-Token"}}</code> <code>{{body}}</code> <code>{{uuid}}</code>
          <code>{{timestamp}}</code> <code>{{now "15:04:05"}}</code>
          <code>{{randomInt 1 100}}</code> <code>{{randomString 8}}</code>。
        </div>
      </div>
    </div>
  </section>
</template>
