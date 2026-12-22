<script setup lang="ts">
import type { Config, Health } from '../types'

defineProps<{
  config: Config
  health: Health | null
  saving: boolean
}>()

const emit = defineEmits<{
  save: []
  reload: []
}>()
</script>

<template>
  <section class="panel">
    <div class="panel-header">
      <div>
        <h2>服务设置</h2>
        <p class="muted">监听地址、端口与 TLS 变更会写入配置文件并在重启后生效；路由与 CORS 保存后立即热生效。</p>
      </div>
      <div class="panel-actions">
        <button class="btn ghost" type="button" @click="emit('reload')">从文件重新加载</button>
        <button class="btn primary" type="button" :disabled="saving" @click="emit('save')">
          {{ saving ? '保存中...' : '保存并应用' }}
        </button>
      </div>
    </div>

    <div class="settings-layout">
      <div class="card settings-card">
        <div class="section-title">服务监听</div>
        <div class="field-row">
          <label class="field grow">
            <span>监听地址 host</span>
            <input v-model="config.server.host" placeholder="127.0.0.1" />
          </label>
          <label class="field port-field">
            <span>模拟端口 mock_port</span>
            <input v-model.number="config.server.mock_port" type="number" min="1" max="65535" />
          </label>
          <label class="field port-field">
            <span>管理台端口 admin_port</span>
            <input v-model.number="config.server.admin_port" type="number" min="1" max="65535" />
          </label>
        </div>

        <label class="checkbox-field standalone">
          <input v-model="config.server.cors" type="checkbox" />
          <span>启用 CORS（自动处理 OPTIONS 预检，并附加跨域响应头）</span>
        </label>

        <div class="section-title">HTTPS / WSS</div>
        <label class="checkbox-field standalone">
          <input v-model="config.server.tls.enabled" type="checkbox" />
          <span>启用 TLS（模拟服务使用 HTTPS/WSS）</span>
        </label>
        <div class="field-row" :class="{ disabled: !config.server.tls.enabled }">
          <label class="field grow">
            <span>证书文件 cert_file（留空则自动生成自签证书）</span>
            <input v-model="config.server.tls.cert_file" :disabled="!config.server.tls.enabled" placeholder="例如 certs/server.crt" />
          </label>
          <label class="field grow">
            <span>私钥文件 key_file</span>
            <input v-model="config.server.tls.key_file" :disabled="!config.server.tls.enabled" placeholder="例如 certs/server.key" />
          </label>
        </div>
        <div class="hint">
          启用 TLS 且未配置证书时，ProtoMock 会在启动时生成仅用于本地联调的自签证书；客户端需忽略证书校验（curl 加
          <code>-k</code>）。
        </div>
      </div>

      <div class="card settings-card">
        <div class="section-title">运行信息</div>
        <dl class="info-list">
          <dt>版本</dt>
          <dd>{{ health?.version || '-' }}</dd>
          <dt>模拟服务地址</dt>
          <dd><code>{{ health?.mock_url || '-' }}</code></dd>
          <dt>管理台地址</dt>
          <dd><code>{{ health?.admin_url || '-' }}</code></dd>
          <dt>配置文件</dt>
          <dd><code>{{ health?.config_path || '-' }}</code></dd>
        </dl>
        <div class="section-title">快速验证</div>
        <div class="snippet">
          <span class="sub-label">HTTP / SSE</span>
          <pre>curl {{ health?.mock_url }}/api/hello</pre>
          <span class="sub-label">WebSocket</span>
          <pre>ws{{ (health?.mock_url || 'http://127.0.0.1:3000').slice(4) }}/ws</pre>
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
