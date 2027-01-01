<script setup lang="ts">
import { ref, watch } from 'vue'
import { api } from '../api'
import type { Project } from '../types'

const props = defineProps<{
  project: Project
}>()

const topic = ref('device/demo/status')
const payload = ref('{"hello":"ProtoMock"}')
const qos = ref(0)
const retain = ref(false)
const publishing = ref(false)
const result = ref<{ kind: 'ok' | 'error'; text: string } | null>(null)

watch(
  () => props.project.id,
  () => {
    result.value = null
  },
)

async function publish() {
  if (publishing.value) return
  publishing.value = true
  result.value = null
  try {
    const target = topic.value.trim()
    await api.publishMQTT({
      project_id: props.project.id,
      topic: target,
      payload: payload.value,
      qos: Number(qos.value) || 0,
      retain: retain.value,
    })
    result.value = { kind: 'ok', text: `已发布到 ${target}` }
  } catch (err) {
    result.value = { kind: 'error', text: err instanceof Error ? err.message : String(err) }
  } finally {
    publishing.value = false
  }
}
</script>

<template>
  <section class="rule-section">
    <div class="rule-section-head">
      <div class="rule-section-title">
        <span>调试发布</span>
        <span class="muted">publish</span>
      </div>
      <button class="btn primary small" type="button" :disabled="publishing" @click="publish">
        {{ publishing ? '发布中...' : '发布消息' }}
      </button>
    </div>
    <p class="rule-section-desc">
      通过内嵌 Broker 直接发布一条消息到指定主题，用于验证已连接的订阅客户端能否收到；命中的 on_publish 自动回复规则也会按顺序执行。发布与回复记录会出现在“请求日志”中，未启用 MQTT 时需先启用并保存。
    </p>
    <div class="rule-grid">
      <label class="field col-6">
        <span>目标主题</span>
        <input v-model="topic" placeholder="device/demo/status" spellcheck="false" />
      </label>
      <label class="field col-2">
        <span>QoS</span>
        <select v-model.number="qos">
          <option :value="0">0</option>
          <option :value="1">1</option>
          <option :value="2">2</option>
        </select>
      </label>
      <div class="check-field col-4">
        <span>Retain</span>
        <label class="check-box">
          <input v-model="retain" type="checkbox" />
          <span>保留消息</span>
        </label>
      </div>
      <label class="field col-12">
        <span>消息内容</span>
        <textarea v-model="payload" class="code" rows="3" spellcheck="false"></textarea>
      </label>
    </div>
    <div v-if="result" :class="['publish-result', result.kind]">{{ result.text }}</div>
  </section>
</template>
