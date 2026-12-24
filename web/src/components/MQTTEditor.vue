<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import type { MQTTConfig, Project } from '../types'
import { copyText, projectMQTTURL } from '../utils'

const props = defineProps<{
  project: Project
}>()

function createMQTTConfig(): MQTTConfig {
  return { enabled: false, port: 1883, on_connect: [], on_subscribe: [], on_publish: [] }
}

function ensureMQTT(project: Project): MQTTConfig {
  if (!project.mqtt) {
    project.mqtt = createMQTTConfig()
  }
  const mqtt = project.mqtt
  if (!mqtt.port) mqtt.port = 1883
  if (!mqtt.on_connect) mqtt.on_connect = []
  if (!mqtt.on_subscribe) mqtt.on_subscribe = []
  if (!mqtt.on_publish) mqtt.on_publish = []
  // 后端 omitempty 会省略默认值 0，页面补齐后下拉框才能正确选中 QoS 0
  const rules: Array<{ qos?: number }> = [...mqtt.on_connect, ...mqtt.on_subscribe, ...mqtt.on_publish]
  for (const rule of rules) {
    if (rule.qos === undefined) rule.qos = 0
  }
  return mqtt
}

const mqtt = computed<MQTTConfig>(() => ensureMQTT(props.project))
const mqttURL = computed(() => projectMQTTURL(props.project))

const copied = ref(false)
let copyTimer: number | undefined

async function copyMQTTAddress() {
  if (!(await copyText(mqttURL.value))) return
  copied.value = true
  window.clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => {
    copied.value = false
  }, 1500)
}

onBeforeUnmount(() => window.clearTimeout(copyTimer))

function addConnectPush() {
  mqtt.value.on_connect!.push({
    topic: 'device/demo/status',
    qos: 0,
    retain: false,
    delay_ms: 0,
    interval_ms: 1000,
    count: 0,
    payload: '{"seq":{{seq}},"time":"{{now "15:04:05"}}"}',
  })
}

function removeConnectPush(index: number) {
  mqtt.value.on_connect?.splice(index, 1)
}

function addSubscribePush() {
  mqtt.value.on_subscribe!.push({
    match: 'device/+/telemetry',
    topic: '{{topic}}',
    qos: 0,
    retain: false,
    delay_ms: 0,
    interval_ms: 1000,
    count: 0,
    payload: '{"seq":{{seq}},"value":{{randomInt 1 100}},"time":"{{now "15:04:05"}}"}',
  })
}

function removeSubscribePush(index: number) {
  mqtt.value.on_subscribe?.splice(index, 1)
}

function addPublishReply() {
  mqtt.value.on_publish!.push({
    match: 'device/+/cmd',
    payload_contains: '',
    topic: '{{topic}}/ack',
    qos: 0,
    retain: false,
    payload: '{"ok":true,"cmd":"{{json "cmd"}}","seq":{{seq}},"time":"{{now "15:04:05"}}"}',
  })
}

function removePublishReply(index: number) {
  mqtt.value.on_publish?.splice(index, 1)
}
</script>

<template>
  <div class="route-editor card">
    <div class="section-title">MQTT 模拟服务</div>
    <div class="field-row">
      <label class="checkbox-field standalone">
        <input v-model="mqtt.enabled" type="checkbox" />
        <span>启用 MQTT Broker（默认匿名连接，多客户端之间按主题正常转发）</span>
      </label>
    </div>
    <div class="field-row">
      <label class="field port-field">
        <span>MQTT 端口</span>
        <input v-model.number="mqtt.port" type="number" min="1" max="65535" placeholder="1883" />
      </label>
    </div>

    <div class="hint callout callout-row">
      <span class="callout-text">
        模拟地址：<code>{{ mqttURL }}</code>
        <span v-if="!mqtt.enabled" class="muted">（未启用）</span>
      </span>
      <button class="btn ghost small" type="button" @click="copyMQTTAddress">
        {{ copied ? '已复制' : '复制' }}
      </button>
    </div>
    <div class="hint">
      端口默认为 1883，不能与管理台端口、项目 HTTP 端口或其他 MQTT 端口冲突；开启项目 TLS 后地址自动变为
      <code>mqtts://</code>。配置保存并热生效，已连接的客户端重连后按新规则执行。
    </div>

    <div class="section-title">主动推送与自动回复</div>
    <span class="sub-label">连接建立后主动推送（on_connect）</span>
    <div v-for="(item, index) in mqtt.on_connect || []" :key="'mqtt-connect-' + index" class="sub-card">
      <div class="field-row">
        <label class="field grow">
          <span>目标主题</span>
          <input v-model="item.topic" placeholder="device/demo/status" spellcheck="false" />
        </label>
        <label class="field method-select">
          <span>QoS</span>
          <select v-model.number="item.qos">
            <option :value="0">0</option>
            <option :value="1">1</option>
            <option :value="2">2</option>
          </select>
        </label>
        <label class="checkbox-field">
          <input v-model="item.retain" type="checkbox" />
          <span>Retain</span>
        </label>
        <button class="btn ghost danger small" type="button" @click="removeConnectPush(index)">删除</button>
      </div>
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
      </div>
      <label class="field">
        <span v-pre>推送内容（支持模板，{{seq}} 为该推送任务序号）</span>
        <textarea v-model="item.payload" class="code" rows="3" spellcheck="false"></textarea>
      </label>
    </div>
    <button class="btn ghost" type="button" @click="addConnectPush">+ 添加连接推送</button>
    <div class="hint">
      间隔为 0 时仅在延迟后发送一次；间隔大于 0 时按“首次延迟 → 每次间隔”推送，次数为 0 表示持续推送到连接断开。客户端需订阅目标主题才能收到消息。
    </div>

    <span class="sub-label spaced">客户端订阅命中后推送（on_subscribe）</span>
    <div v-for="(item, index) in mqtt.on_subscribe || []" :key="'mqtt-sub-' + index" class="sub-card">
      <div class="field-row">
        <label class="field grow">
          <span>订阅匹配（支持 + 与末尾 # 通配）</span>
          <input v-model="item.match" placeholder="device/+/telemetry" spellcheck="false" />
        </label>
        <label class="field grow">
          <span v-pre>目标主题（可用 {{topic}} 指代客户端订阅的主题）</span>
          <input v-model="item.topic" placeholder="{{topic}}" spellcheck="false" />
        </label>
        <button class="btn ghost danger small" type="button" @click="removeSubscribePush(index)">删除</button>
      </div>
      <div class="field-row">
        <label class="field method-select">
          <span>QoS</span>
          <select v-model.number="item.qos">
            <option :value="0">0</option>
            <option :value="1">1</option>
            <option :value="2">2</option>
          </select>
        </label>
        <label class="checkbox-field">
          <input v-model="item.retain" type="checkbox" />
          <span>Retain</span>
        </label>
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
      </div>
      <label class="field">
        <span v-pre>推送内容（支持模板，{{seq}} 为该订阅推送任务序号）</span>
        <textarea v-model="item.payload" class="code" rows="3" spellcheck="false"></textarea>
      </label>
    </div>
    <button class="btn ghost" type="button" @click="addSubscribePush">+ 添加订阅推送</button>
    <div class="hint">
      当客户端订阅的主题与“订阅匹配”存在交集时触发推送，客户端退订或断开连接后该推送立即停止。若客户端使用通配符订阅，请把目标主题填写为具体主题（通配符主题不能直接发布）。
    </div>

    <span class="sub-label spaced">收到客户端发布时自动回复（on_publish，按顺序应用所有命中规则）</span>
    <div v-for="(rule, index) in mqtt.on_publish || []" :key="'mqtt-pub-' + index" class="sub-card">
      <div class="field-row">
        <label class="field grow">
          <span>匹配主题（支持 + 与末尾 # 通配）</span>
          <input v-model="rule.match" placeholder="device/+/cmd" spellcheck="false" />
        </label>
        <label class="field grow">
          <span>载荷包含文本（可选）</span>
          <input v-model="rule.payload_contains" placeholder="仅当载荷包含该文本时回复" />
        </label>
        <button class="btn ghost danger small" type="button" @click="removePublishReply(index)">删除</button>
      </div>
      <div class="field-row">
        <label class="field grow">
          <span v-pre>回复主题（可用 {{topic}} 指代收到的原主题）</span>
          <input v-model="rule.topic" placeholder="{{topic}}/ack" spellcheck="false" />
        </label>
        <label class="field method-select">
          <span>QoS</span>
          <select v-model.number="rule.qos">
            <option :value="0">0</option>
            <option :value="1">1</option>
            <option :value="2">2</option>
          </select>
        </label>
        <label class="checkbox-field">
          <input v-model="rule.retain" type="checkbox" />
          <span>Retain</span>
        </label>
      </div>
      <label class="field">
        <span v-pre>回复内容（支持模板，{{message}} / {{payload}} 为收到的载荷，{{seq}} 为回复序号）</span>
        <textarea v-model="rule.payload" class="code" rows="3" spellcheck="false"></textarea>
      </label>
    </div>
    <button class="btn ghost" type="button" @click="addPublishReply">+ 添加回复规则</button>

    <div class="hint" v-pre>
      主题模板可用：<code>{{topic}}</code>（订阅推送时为客户端订阅的主题，收到发布时为原主题） <code>{{payload}}</code>
      <code>{{json "field"}}</code>。内容模板可用：<code>{{seq}}</code> <code>{{topic}}</code>（本次发布的目标主题）
      <code>{{payload}}</code> <code>{{message}}</code> <code>{{json "field"}}</code> <code>{{now "15:04:05"}}</code>
      <code>{{timestamp}}</code> <code>{{uuid}}</code> <code>{{randomInt 1 100}}</code> <code>{{randomString 8}}</code>。
    </div>
  </div>
</template>
