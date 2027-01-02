<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { getS7CollapseMap, pruneS7CollapseMap, replaceS7CollapseMap } from '../s7UiState'
import type { Project, S7Block, S7BlockSnapshot, S7FieldSnapshot, S7Value } from '../types'

const props = defineProps<{
  project: Project
}>()

const loading = ref(false)
const error = ref('')
const notice = ref('')
const enabled = ref(false)
const memoryFile = ref('')
const blocks = ref<S7BlockSnapshot[]>([])
const drafts = ref<Record<string, string | boolean>>({})
const busyKey = ref('')
const collapsedBlocks = computed(() => getS7CollapseMap('memory', props.project.id))

const allCollapsed = computed(
  () =>
    blocks.value.length > 0 &&
    blocks.value.every((block) => isBlockCollapsed(block.index)),
)

function isBlockCollapsed(index: number): boolean {
  // 未记录状态的新区块与页面刷新后默认收起
  return collapsedBlocks.value[index] ?? true
}

function fieldKey(block: S7BlockSnapshot, field: S7FieldSnapshot): string {
  return `${block.index}-${field.index}`
}

function displayValue(field: S7FieldSnapshot, value: unknown): string | boolean {
  if (field.type === 'bool') return Boolean(value)
  return value === null || value === undefined ? '' : String(value)
}

function blockLabel(block: S7BlockSnapshot): string {
  return block.area === 'DB' ? `DB${block.db || 0}` : `${block.area} 区`
}

function toggleBlock(blockIndex: number) {
  collapsedBlocks.value[blockIndex] = !isBlockCollapsed(blockIndex)
}

function toggleAllBlocks() {
  const collapse = !allCollapsed.value
  const next: Record<number, boolean> = {}
  for (const block of blocks.value) {
    next[block.index] = collapse
  }
  replaceS7CollapseMap(collapsedBlocks.value, next)
}

async function load() {
  if (!props.project.id) return
  loading.value = true
  error.value = ''
  notice.value = ''
  try {
    const data = await api.getS7Memory(props.project.id)
    enabled.value = data.enabled
    memoryFile.value = data.memory_file || ''
    blocks.value = data.blocks || []
    pruneS7CollapseMap(
      collapsedBlocks.value,
      blocks.value.map((block) => block.index),
    )
    const next: Record<string, string | boolean> = {}
    for (const block of blocks.value) {
      for (const field of block.fields) {
        next[fieldKey(block, field)] = displayValue(field, field.value)
      }
    }
    drafts.value = next
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

function parseDraft(field: S7FieldSnapshot, raw: string | boolean | undefined): unknown {
  if (field.type === 'bool') return Boolean(raw)
  if (field.type === 'string' || field.type === 'bytes') return String(raw ?? '')
  const text = String(raw ?? '').trim()
  if (text === '') throw new Error('请输入数值')
  const num = Number(text)
  if (!Number.isFinite(num)) throw new Error('请输入合法数字')
  if (['byte', 'int16', 'uint16', 'int32', 'uint32'].includes(field.type) && !Number.isInteger(num)) {
    throw new Error('该类型需要填写整数')
  }
  return num
}

async function writeRuntime(block: S7BlockSnapshot, field: S7FieldSnapshot) {
  const key = fieldKey(block, field)
  error.value = ''
  notice.value = ''
  let value: unknown
  try {
    value = parseDraft(field, drafts.value[key])
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
    return
  }
  busyKey.value = key
  try {
    const result = await api.writeS7Memory({
      project_id: props.project.id,
      block: block.index,
      field: field.index,
      value,
    })
    drafts.value[key] = displayValue(field, result.value)
    notice.value = `已写入运行时内存 ${field.address}（未修改配置初始值）`
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyKey.value = ''
  }
}

function findConfigBlock(snapshot: S7BlockSnapshot): S7Block | undefined {
  const blocks = props.project.s7?.blocks || []
  return blocks.find((block) => {
    const area = (block.area || '').toUpperCase()
    if (snapshot.area === 'DB') {
      if (area === 'V') return snapshot.db === 1
      return area === 'DB' && Number(block.db) === snapshot.db
    }
    return area === snapshot.area
  })
}

function findConfigValue(block: S7Block, field: S7FieldSnapshot): S7Value | undefined {
  const type = field.type.toLowerCase()
  return (block.values || []).find((value) => {
    if ((Number(value.offset) || 0) !== field.offset) return false
    if ((value.type || '').toLowerCase() !== type) return false
    if (type === 'bool') return Number(value.bit ?? 0) === (field.bit ?? 0)
    if (type === 'string' || type === 'bytes') return Number(value.length ?? 0) === (field.length ?? 0)
    return true
  })
}

function saveInitial(block: S7BlockSnapshot, field: S7FieldSnapshot) {
  const key = fieldKey(block, field)
  error.value = ''
  notice.value = ''
  const configBlock = findConfigBlock(block)
  const configValue = configBlock ? findConfigValue(configBlock, field) : undefined
  if (!configValue) {
    error.value = '该字段来自独立内存文件或配置尚未同步，请直接编辑配置或 memory_file'
    return
  }
  let value: unknown
  try {
    value = parseDraft(field, drafts.value[key])
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
    return
  }
  configValue.value = value
  notice.value = `已更新 ${field.address} 的配置初始值，请点击右上角“保存并应用”持久化`
}

watch(
  () => props.project,
  () => {
    load()
  },
)

onMounted(load)
</script>

<template>
  <section class="rule-section s7-memory-section">
    <div class="rule-section-head">
      <div class="rule-section-title">
        <span>实时内存</span>
        <span class="muted">I / Q / M / DB</span>
        <span class="count-pill">{{ blocks.length }}</span>
      </div>
      <div class="s7-section-actions">
        <button v-if="blocks.length > 0" class="btn ghost small" type="button" @click="toggleAllBlocks">
          {{ allCollapsed ? '全部展开' : '全部收起' }}
        </button>
        <button class="btn ghost small" type="button" :disabled="loading" @click="load">
          {{ loading ? '刷新中...' : '刷新' }}
        </button>
      </div>
    </div>
    <p class="rule-section-desc">
      展示 S7 服务端当前运行时内存，可直接写入调试（客户端与采集程序立即可见）。运行时写入不会自动改动配置初始值，需要持久化请点击对应行的“保存初始值”后保存配置。点击区块标题行可展开或收起。
    </p>
    <div v-if="notice" class="publish-result ok">{{ notice }}</div>
    <div v-if="error" class="error-box">{{ error }}</div>
    <div v-if="!enabled" class="rule-empty">
      S7 服务当前未启用或尚未保存生效：打开上方“已启用”开关并点击“保存并应用”后，这里会显示实时内存。
    </div>
    <div v-else-if="blocks.length === 0" class="rule-empty">当前未配置任何内存区块。</div>
    <div v-else class="rule-card s7-memory-card">
      <div class="s7-memory-table-wrap">
        <table class="s7-memory-table">
          <colgroup>
            <col class="s7-memory-col-address" />
            <col class="s7-memory-col-type" />
            <col class="s7-memory-col-value" />
            <col class="s7-memory-col-actions" />
          </colgroup>
          <thead>
            <tr>
              <th>地址</th>
              <th>类型</th>
              <th>当前值</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody v-for="block in blocks" :key="'s7mem-' + block.index" class="s7-memory-group">
            <tr
              class="s7-memory-block-row"
              role="button"
              tabindex="0"
              :title="isBlockCollapsed(block.index) ? '点击展开区块' : '点击收起区块'"
              @click="toggleBlock(block.index)"
              @keydown.enter.self.prevent="toggleBlock(block.index)"
              @keydown.space.self.prevent="toggleBlock(block.index)"
            >
              <td colspan="4">
                <div class="s7-memory-block-head">
                  <span :class="['s7-collapse-arrow', { collapsed: isBlockCollapsed(block.index) }]">▾</span>
                  <span class="s7-memory-block-title">{{ blockLabel(block) }}</span>
                  <span class="s7-memory-block-meta">
                    起始 {{ block.start }} · 大小 {{ block.size }} 字节 ·
                    {{ block.access === 'readonly' ? '只读' : '可读写' }}
                  </span>
                  <span class="s7-block-field-count">{{ block.fields.length }} 个字段</span>
                </div>
              </td>
            </tr>
            <template v-if="!isBlockCollapsed(block.index)">
              <template v-if="block.fields.length === 0">
                <tr>
                  <td colspan="4" class="s7-memory-empty">该区块未定义字段，可通过客户端按原始字节读写。</td>
                </tr>
              </template>
              <template v-else>
                <tr v-for="field in block.fields" :key="field.index">
                  <td class="mono">{{ field.address }}</td>
                  <td>
                    <code>{{ field.type }}{{ field.length ? `[${field.length}]` : '' }}</code>
                  </td>
                  <td>
                    <div v-if="field.type === 'bool'" class="check-box s7-memory-check">
                      <input v-model="drafts[fieldKey(block, field)]" type="checkbox" />
                      <span>{{ drafts[fieldKey(block, field)] ? 'true (1)' : 'false (0)' }}</span>
                    </div>
                    <input v-else v-model="drafts[fieldKey(block, field)]" class="s7-memory-input mono" spellcheck="false" />
                  </td>
                  <td>
                    <div class="s7-memory-actions">
                      <button
                        class="btn primary small"
                        type="button"
                        :disabled="busyKey === fieldKey(block, field)"
                        @click="writeRuntime(block, field)"
                      >
                        写入运行时
                      </button>
                      <button
                        class="btn ghost small"
                        type="button"
                        :disabled="Boolean(memoryFile)"
                        :title="memoryFile ? '内存区块来自独立文件，请直接编辑该文件' : '更新配置初始值，保存并应用后持久化'"
                        @click="saveInitial(block, field)"
                      >
                        保存初始值
                      </button>
                    </div>
                  </td>
                </tr>
              </template>
            </template>
          </tbody>
        </table>
      </div>
    </div>
    <div v-if="memoryFile" class="hint">
      当前内存区块来自独立文件 <code>{{ memoryFile }}</code>，请直接在文件中编辑初始值；“保存初始值”仅对配置内联 blocks 生效。
    </div>
  </section>
</template>
