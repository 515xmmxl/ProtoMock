<script setup lang="ts">
import { ref, watch } from 'vue'

const props = defineProps<{
  modelValue?: Record<string, string>
  keyPlaceholder?: string
  valuePlaceholder?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [value: Record<string, string>]
}>()

interface Row {
  key: string
  value: string
}

const rows = ref<Row[]>([])

function toRecord(): Record<string, string> {
  const out: Record<string, string> = {}
  for (const row of rows.value) {
    const key = row.key.trim()
    if (key) out[key] = row.value
  }
  return out
}

function sameRecord(a: Record<string, string>, b: Record<string, string>): boolean {
  const aKeys = Object.keys(a)
  const bKeys = Object.keys(b)
  if (aKeys.length !== bKeys.length) return false
  return aKeys.every((key) => a[key] === b[key])
}

watch(
  () => props.modelValue,
  (value) => {
    const incoming = value ?? {}
    if (sameRecord(incoming, toRecord())) return
    rows.value = Object.entries(incoming).map(([key, val]) => ({ key, value: val }))
  },
  { immediate: true },
)

function sync() {
  emit('update:modelValue', toRecord())
}

function addRow() {
  rows.value.push({ key: '', value: '' })
}

function removeRow(index: number) {
  rows.value.splice(index, 1)
  sync()
}
</script>

<template>
  <div class="kv-editor">
    <div v-for="(row, index) in rows" :key="index" class="kv-row">
      <input v-model="row.key" :placeholder="keyPlaceholder || 'Key'" @input="sync" />
      <input v-model="row.value" :placeholder="valuePlaceholder || 'Value'" @input="sync" />
      <button class="btn ghost small icon-btn" title="删除" type="button" @click="removeRow(index)">×</button>
    </div>
    <button class="btn ghost small" type="button" @click="addRow">+ 添加一项</button>
  </div>
</template>
