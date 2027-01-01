<script setup lang="ts">
import type { Route } from '../types'

const props = defineProps<{
  route: Route
}>()

function addEvent() {
  if (!props.route.sse) props.route.sse = { events: [] }
  props.route.sse.events.push({ event: 'message', data: '{"seq": {{seq}}}', interval_ms: 1000, count: 1 })
}

function removeEvent(index: number) {
  props.route.sse?.events.splice(index, 1)
}
</script>

<template>
  <section v-if="route.protocol === 'sse' && route.sse" class="rule-section">
    <div class="rule-section-head">
      <div class="rule-section-title">
        <span>SSE 事件流</span>
        <span class="count-pill">{{ route.sse.events.length }}</span>
      </div>
      <button class="btn ghost small" type="button" @click="addEvent">+ 添加事件</button>
    </div>
    <p class="rule-section-desc">
      访问该路径即建立 SSE 流，响应头为 <code>text/event-stream</code>；每条事件按 <code>event / data</code> 格式推送并自动 flush。
    </p>
    <div v-if="route.sse.events.length === 0" class="rule-empty">暂无事件，点击右上角“添加事件”创建。</div>
    <div v-for="(event, index) in route.sse.events" :key="index" class="rule-card">
      <div class="rule-card-head">
        <span class="rule-card-title">事件 #{{ index + 1 }}</span>
        <button class="btn ghost danger small" type="button" @click="removeEvent(index)">删除</button>
      </div>
      <div class="rule-grid">
        <label class="field col-6">
          <span>事件名 event</span>
          <input v-model="event.event" placeholder="message" />
        </label>
        <label class="field col-3">
          <span>间隔 (ms)</span>
          <input v-model.number="event.interval_ms" type="number" min="0" />
        </label>
        <label class="field col-3">
          <span>次数</span>
          <input v-model.number="event.count" type="number" min="1" />
        </label>
        <label class="field col-12">
          <span v-pre>数据 data（支持模板，{{seq}} 为事件序号）</span>
          <textarea v-model="event.data" class="code" rows="4" spellcheck="false"></textarea>
        </label>
      </div>
    </div>
  </section>
</template>
