<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import type { MQTTConfig, Project } from '../types'
import { getMqttCollapseMap } from '../mqttUiState'
import { copyText, ensureProjectMQTT, projectMQTTURL } from '../utils'
import MQTTDebugPublish from './MQTTDebugPublish.vue'

const props = defineProps<{
  project: Project
}>()

const mqtt = computed<MQTTConfig>(() => ensureProjectMQTT(props.project))
const mqttURL = computed(() => projectMQTTURL(props.project))
const collapsedSections = computed(() => getMqttCollapseMap(props.project.id))

function isSectionCollapsed(id: string): boolean {
  // 未记录状态的分区与页面刷新后默认收起
  return collapsedSections.value[id] ?? true
}

function toggleSection(id: string) {
  collapsedSections.value[id] = !isSectionCollapsed(id)
}

function expandSection(id: string) {
  collapsedSections.value[id] = false
}

function parseFilters(raw: string): string[] {
  return raw
    .split(/[,，\n]/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function sameFilters(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((item, index) => item === b[index])
}

function updateACLField(field: 'publish' | 'subscribe', raw: string) {
  const list = parseFilters(raw)
  const acl = mqtt.value.acl ?? {}
  if (list.length > 0) {
    acl[field] = list
  } else {
    delete acl[field]
  }
  if ((acl.publish?.length ?? 0) === 0 && (acl.subscribe?.length ?? 0) === 0) {
    delete mqtt.value.acl
  } else {
    mqtt.value.acl = acl
  }
}

// 输入框保留用户原始文本（含逗号与空格），仅在外部配置变化时重新格式化，避免输入第二个主题时逗号被吞掉
const aclPublishDraft = ref((mqtt.value.acl?.publish || []).join(', '))
const aclSubscribeDraft = ref((mqtt.value.acl?.subscribe || []).join(', '))

watch(
  () => mqtt.value.acl?.publish || [],
  (list) => {
    if (!sameFilters(parseFilters(aclPublishDraft.value), list)) {
      aclPublishDraft.value = list.join(', ')
    }
  },
)
watch(
  () => mqtt.value.acl?.subscribe || [],
  (list) => {
    if (!sameFilters(parseFilters(aclSubscribeDraft.value), list)) {
      aclSubscribeDraft.value = list.join(', ')
    }
  },
)
watch(
  () => props.project.id,
  () => {
    aclPublishDraft.value = (mqtt.value.acl?.publish || []).join(', ')
    aclSubscribeDraft.value = (mqtt.value.acl?.subscribe || []).join(', ')
  },
)

function onACLPublishInput(event: Event) {
  updateACLField('publish', (event.target as HTMLInputElement).value)
}

function onACLSubscribeInput(event: Event) {
  updateACLField('subscribe', (event.target as HTMLInputElement).value)
}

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
  expandSection('on_connect')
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
  expandSection('on_subscribe')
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
  expandSection('on_publish')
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
  <div class="route-editor card mqtt-editor">
    <div class="editor-head">
      <div>
        <div class="section-title">MQTT 模拟服务</div>
        <p class="editor-desc">
          当前项目可独立开启内嵌 MQTT Broker（默认匿名连接，多客户端之间按主题正常转发），支持连接推送、订阅推送与发布自动回复。
        </p>
      </div>
      <label class="switch-field">
        <input v-model="mqtt.enabled" type="checkbox" />
        <span class="switch-track"><span class="switch-thumb"></span></span>
        <span class="switch-label">{{ mqtt.enabled ? '已启用' : '未启用' }}</span>
      </label>
    </div>

    <div class="mqtt-config">
      <label class="field port-field">
        <span>MQTT 端口</span>
        <input v-model.number="mqtt.port" type="number" min="1" max="65535" placeholder="1883" />
      </label>
      <div>
        <span class="field-label">模拟地址</span>
        <div class="mqtt-address-box">
          <span :class="['status-pill', { on: mqtt.enabled }]">{{ mqtt.enabled ? '已启用' : '未启用' }}</span>
          <code>{{ mqttURL }}</code>
          <button class="btn ghost small" type="button" @click="copyMQTTAddress">
            {{ copied ? '已复制' : '复制' }}
          </button>
        </div>
      </div>
    </div>
    <div class="hint">
      端口默认为 1883，不能与管理台端口、项目 HTTP 端口或其他 MQTT 端口冲突；开启项目 TLS 后地址自动变为
      <code>mqtts://</code>。配置保存并热生效，已连接的客户端重连后按新规则执行。
    </div>

    <section class="rule-section">
      <div
        class="rule-section-head collapsible-head"
        role="button"
        tabindex="0"
        :title="isSectionCollapsed('acl') ? '点击展开访问控制' : '点击收起访问控制'"
        @click="toggleSection('acl')"
        @keydown.enter.self.prevent="toggleSection('acl')"
        @keydown.space.self.prevent="toggleSection('acl')"
      >
        <div class="rule-section-title">
          <span :class="['collapse-arrow', { collapsed: isSectionCollapsed('acl') }]">▾</span>
          <span>访问控制</span>
          <span class="muted">auth / acl</span>
        </div>
        <span class="collapsible-hint">{{ isSectionCollapsed('acl') ? '已收起，点击展开' : '点击收起' }}</span>
      </div>
      <template v-if="!isSectionCollapsed('acl')">
      <p class="rule-section-desc">
        用户名留空时保持匿名连接；填写后客户端需使用相同用户名与密码连接（新连接生效）。ACL 用于限制允许发布/订阅的主题，多个主题用逗号分隔，支持 + 与 # 通配，留空表示不限制。密码以明文保存在配置文件中，请勿将含密码的配置提交到公开仓库。
      </p>
      <div class="rule-grid">
        <label class="field col-6">
          <span>用户名（可选）</span>
          <input v-model="mqtt.username" placeholder="留空表示匿名连接" autocomplete="off" />
        </label>
        <label class="field col-6">
          <span>密码</span>
          <input v-model="mqtt.password" type="password" placeholder="配置用户名时必填" autocomplete="new-password" />
        </label>
        <label class="field col-6">
          <span>允许发布的主题</span>
          <input
            v-model="aclPublishDraft"
            placeholder="例如 device/+/cmd, device/#"
            spellcheck="false"
            @input="onACLPublishInput"
          />
        </label>
        <label class="field col-6">
          <span>允许订阅的主题</span>
          <input
            v-model="aclSubscribeDraft"
            placeholder="例如 device/#"
            spellcheck="false"
            @input="onACLSubscribeInput"
          />
        </label>
      </div>
      </template>
    </section>

    <section class="rule-section">
      <div
        class="rule-section-head collapsible-head"
        role="button"
        tabindex="0"
        :title="isSectionCollapsed('on_connect') ? '点击展开连接后主动推送' : '点击收起连接后主动推送'"
        @click="toggleSection('on_connect')"
        @keydown.enter.self.prevent="toggleSection('on_connect')"
        @keydown.space.self.prevent="toggleSection('on_connect')"
      >
        <div class="rule-section-title">
          <span :class="['collapse-arrow', { collapsed: isSectionCollapsed('on_connect') }]">▾</span>
          <span>连接后主动推送</span>
          <span class="muted">on_connect</span>
          <span class="count-pill">{{ mqtt.on_connect?.length || 0 }}</span>
        </div>
        <button class="btn ghost small" type="button" @click.stop="addConnectPush">+ 添加推送</button>
      </div>
      <template v-if="!isSectionCollapsed('on_connect')">
      <p class="rule-section-desc">
        间隔为 0 时仅在延迟后发送一次；间隔大于 0 时按“首次延迟 → 每次间隔”推送，次数为 0 表示持续推送到连接断开。客户端需订阅目标主题才能收到消息。
      </p>
      <div v-if="!(mqtt.on_connect && mqtt.on_connect.length)" class="rule-empty">
        暂无连接推送规则，点击右上角“添加推送”创建。
      </div>
      <div v-for="(item, index) in mqtt.on_connect || []" :key="'mqtt-connect-' + index" class="rule-card">
        <div class="rule-card-head">
          <span class="rule-card-title">推送 #{{ index + 1 }}</span>
          <button class="btn ghost danger small" type="button" @click="removeConnectPush(index)">删除</button>
        </div>
        <div class="rule-grid">
          <label class="field col-8">
            <span>目标主题</span>
            <input v-model="item.topic" placeholder="device/demo/status" spellcheck="false" />
          </label>
          <label class="field col-2">
            <span>QoS</span>
            <select v-model.number="item.qos">
              <option :value="0">0</option>
              <option :value="1">1</option>
              <option :value="2">2</option>
            </select>
          </label>
          <div class="check-field col-2">
            <span>Retain</span>
            <label class="check-box">
              <input v-model="item.retain" type="checkbox" />
              <span>保留</span>
            </label>
          </div>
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
            <span v-pre>推送内容（支持模板，{{seq}} 为该推送任务序号）</span>
            <textarea v-model="item.payload" class="code" rows="3" spellcheck="false"></textarea>
          </label>
        </div>
      </div>
      </template>
    </section>

    <section class="rule-section">
      <div
        class="rule-section-head collapsible-head"
        role="button"
        tabindex="0"
        :title="isSectionCollapsed('on_subscribe') ? '点击展开订阅命中后推送' : '点击收起订阅命中后推送'"
        @click="toggleSection('on_subscribe')"
        @keydown.enter.self.prevent="toggleSection('on_subscribe')"
        @keydown.space.self.prevent="toggleSection('on_subscribe')"
      >
        <div class="rule-section-title">
          <span :class="['collapse-arrow', { collapsed: isSectionCollapsed('on_subscribe') }]">▾</span>
          <span>订阅命中后推送</span>
          <span class="muted">on_subscribe</span>
          <span class="count-pill">{{ mqtt.on_subscribe?.length || 0 }}</span>
        </div>
        <button class="btn ghost small" type="button" @click.stop="addSubscribePush">+ 添加推送</button>
      </div>
      <template v-if="!isSectionCollapsed('on_subscribe')">
      <p class="rule-section-desc">
        当客户端订阅的主题与“订阅匹配”存在交集时触发推送，客户端退订或断开连接后该推送立即停止。若客户端使用通配符订阅，请把目标主题填写为具体主题（通配符主题不能直接发布）。
      </p>
      <div v-if="!(mqtt.on_subscribe && mqtt.on_subscribe.length)" class="rule-empty">
        暂无订阅推送规则，点击右上角“添加推送”创建。
      </div>
      <div v-for="(item, index) in mqtt.on_subscribe || []" :key="'mqtt-sub-' + index" class="rule-card">
        <div class="rule-card-head">
          <span class="rule-card-title">订阅推送 #{{ index + 1 }}</span>
          <button class="btn ghost danger small" type="button" @click="removeSubscribePush(index)">删除</button>
        </div>
        <div class="rule-grid">
          <label class="field col-6">
            <span>订阅匹配（支持 + 与末尾 # 通配）</span>
            <input v-model="item.match" placeholder="device/+/telemetry" spellcheck="false" />
          </label>
          <label class="field col-6">
            <span v-pre>目标主题（可用 {{topic}} 指代客户端订阅的主题）</span>
            <input v-model="item.topic" placeholder="{{topic}}" spellcheck="false" />
          </label>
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
          <label class="field col-2">
            <span>QoS</span>
            <select v-model.number="item.qos">
              <option :value="0">0</option>
              <option :value="1">1</option>
              <option :value="2">2</option>
            </select>
          </label>
          <div class="check-field col-2">
            <span>Retain</span>
            <label class="check-box">
              <input v-model="item.retain" type="checkbox" />
              <span>保留</span>
            </label>
          </div>
          <label class="field col-12">
            <span v-pre>推送内容（支持模板，{{seq}} 为该订阅推送任务序号）</span>
            <textarea v-model="item.payload" class="code" rows="3" spellcheck="false"></textarea>
          </label>
        </div>
      </div>
      </template>
    </section>

    <section class="rule-section">
      <div
        class="rule-section-head collapsible-head"
        role="button"
        tabindex="0"
        :title="isSectionCollapsed('on_publish') ? '点击展开收到发布自动回复' : '点击收起收到发布自动回复'"
        @click="toggleSection('on_publish')"
        @keydown.enter.self.prevent="toggleSection('on_publish')"
        @keydown.space.self.prevent="toggleSection('on_publish')"
      >
        <div class="rule-section-title">
          <span :class="['collapse-arrow', { collapsed: isSectionCollapsed('on_publish') }]">▾</span>
          <span>收到发布自动回复</span>
          <span class="muted">on_publish</span>
          <span class="count-pill">{{ mqtt.on_publish?.length || 0 }}</span>
        </div>
        <button class="btn ghost small" type="button" @click.stop="addPublishReply">+ 添加回复</button>
      </div>
      <template v-if="!isSectionCollapsed('on_publish')">
      <p class="rule-section-desc">
        按顺序应用所有命中规则：主题匹配支持 + 与末尾 # 通配，填写“载荷包含文本”后仅在载荷包含该文本时回复。
      </p>
      <div v-if="!(mqtt.on_publish && mqtt.on_publish.length)" class="rule-empty">
        暂无自动回复规则，点击右上角“添加回复”创建。
      </div>
      <div v-for="(rule, index) in mqtt.on_publish || []" :key="'mqtt-pub-' + index" class="rule-card">
        <div class="rule-card-head">
          <span class="rule-card-title">回复规则 #{{ index + 1 }}</span>
          <button class="btn ghost danger small" type="button" @click="removePublishReply(index)">删除</button>
        </div>
        <div class="rule-grid">
          <label class="field col-6">
            <span>匹配主题（支持 + 与末尾 # 通配）</span>
            <input v-model="rule.match" placeholder="device/+/cmd" spellcheck="false" />
          </label>
          <label class="field col-6">
            <span>载荷包含文本（可选）</span>
            <input v-model="rule.payload_contains" placeholder="仅当载荷包含该文本时回复" />
          </label>
          <label class="field col-6">
            <span v-pre>回复主题（可用 {{topic}} 指代收到的原主题）</span>
            <input v-model="rule.topic" placeholder="{{topic}}/ack" spellcheck="false" />
          </label>
          <label class="field col-3">
            <span>QoS</span>
            <select v-model.number="rule.qos">
              <option :value="0">0</option>
              <option :value="1">1</option>
              <option :value="2">2</option>
            </select>
          </label>
          <div class="check-field col-3">
            <span>Retain</span>
            <label class="check-box">
              <input v-model="rule.retain" type="checkbox" />
              <span>保留</span>
            </label>
          </div>
          <label class="field col-12">
            <span v-pre>回复内容（支持模板，{{message}} / {{payload}} 为收到的载荷，{{seq}} 为回复序号）</span>
            <textarea v-model="rule.payload" class="code" rows="3" spellcheck="false"></textarea>
          </label>
        </div>
      </div>
      </template>
    </section>

    <MQTTDebugPublish :project="project" />

    <div class="template-hints" v-pre>
      <div class="template-hint-row">
        <span class="template-hint-label">主题模板</span>
        <code>{{topic}}</code>
        <span>（订阅推送时为客户端订阅的主题，收到发布时为原主题）</span>
        <code>{{payload}}</code>
        <code>{{json "field"}}</code>
      </div>
      <div class="template-hint-row">
        <span class="template-hint-label">内容模板</span>
        <code>{{seq}}</code>
        <code>{{topic}}</code>
        <span>（本次发布的目标主题）</span>
        <code>{{payload}}</code>
        <code>{{message}}</code>
        <code>{{json "field"}}</code>
        <code>{{now "15:04:05"}}</code>
        <code>{{timestamp}}</code>
        <code>{{uuid}}</code>
        <code>{{randomInt 1 100}}</code>
        <code>{{randomString 8}}</code>
      </div>
    </div>
  </div>
</template>
