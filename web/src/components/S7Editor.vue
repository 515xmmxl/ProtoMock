<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { api } from '../api'
import type { Project, S7Block, S7Value } from '../types'
import { copyText, downloadText, ensureProjectS7, projectS7URL } from '../utils'
import { importS7Rows } from '../s7Import'
import { getS7CollapseMap, isS7IdentityCollapsed, replaceS7CollapseMap, setS7IdentityCollapsed } from '../s7UiState'
import S7MemoryPanel from './S7MemoryPanel.vue'

const props = defineProps<{
  project: Project
}>()

const s7 = computed(() => ensureProjectS7(props.project))
const s7URL = computed(() => projectS7URL(props.project))

const areaOptions = ['I', 'Q', 'M', 'V', 'DB']
const valueTypeOptions = [
  { value: 'bool', label: 'bool（位）' },
  { value: 'byte', label: 'byte（无符号 8 位）' },
  { value: 'int16', label: 'int16（有符号 16 位）' },
  { value: 'uint16', label: 'uint16（无符号 16 位）' },
  { value: 'int32', label: 'int32（有符号 32 位）' },
  { value: 'uint32', label: 'uint32（无符号 32 位）' },
  { value: 'float32', label: 'float32（32 位浮点）' },
  { value: 'float64', label: 'float64（64 位浮点）' },
  { value: 'string', label: 'string（定长字符串）' },
  { value: 'bytes', label: 'bytes（十六进制字节）' },
]

const importOpen = ref(false)
const importText = ref('')
const importSummary = ref('')
const importErrors = ref<string[]>([])
const importWarnings = ref<string[]>([])
const importFileInput = ref<HTMLInputElement | null>(null)
const configFileInput = ref<HTMLInputElement | null>(null)
const exportingFormat = ref('')
const configTransferMessage = ref('')
const configTransferError = ref('')
const collapsedBlocks = computed(() => getS7CollapseMap('editor', props.project.id))
const identityCollapsed = computed(() => isS7IdentityCollapsed(props.project.id))

function toggleIdentity() {
  setS7IdentityCollapsed(props.project.id, !identityCollapsed.value)
}

function isBlockCollapsed(index: number): boolean {
  // 未记录状态的新区块与页面刷新后默认收起
  return collapsedBlocks.value[index] ?? true
}

const memoryFileActive = computed(() => Boolean(s7.value.memory_file && s7.value.memory_file.trim()))
const allBlocksCollapsed = computed(() => {
  const blocks = s7.value.blocks || []
  return blocks.length > 0 && blocks.every((_, index) => isBlockCollapsed(index))
})

function toggleBlockCollapsed(index: number) {
  collapsedBlocks.value[index] = !isBlockCollapsed(index)
}

function toggleAllBlocks() {
  const collapse = !allBlocksCollapsed.value
  const next: Record<number, boolean> = {}
  ;(s7.value.blocks || []).forEach((_, index) => {
    next[index] = collapse
  })
  replaceS7CollapseMap(collapsedBlocks.value, next)
}

const S7_MEMORY_TEMPLATE = `# S7 独立内存文件模板（YAML；也支持 JSON：{"blocks":[...]}）
# 填写后可放到配置文件同级的 fixtures 目录，并在 memory_file 中填写路径（如 fixtures/s7-memory.yaml）
# 字段说明：
#   area: I / Q / M / V / DB（V 固定映射为 DB1）
#   start: 区块起始地址（字节，通常为 0）
#   size: 区块大小（字节，1-65536）
#   access: readwrite（可读写）或 readonly（只读）
#   values[].offset: 相对区块起始的字节偏移
#   type: bool / byte / int16 / uint16 / int32 / uint32 / float32 / float64 / string / bytes
#   bool 使用 offset + bit(0-7)；string / bytes 需要 length；bytes 的 value 为十六进制字符串
#   多字节数值按 S7 大端编码，同一区块内字段区间不能重叠
blocks:
  - area: I
    start: 0
    size: 32
    access: readwrite
    values:
      - { offset: 0, bit: 0, type: bool, value: true }
      - { offset: 2, type: int16, value: 37 }
  - area: M
    start: 0
    size: 64
    access: readwrite
    values:
      - { offset: 0, bit: 3, type: bool, value: true }
      - { offset: 4, type: float32, value: 12.5 }
      - { offset: 8, type: string, length: 12, value: "MOCK-PLC" }
  - area: DB
    db: 1
    start: 0
    size: 256
    access: readwrite
    values:
      - { offset: 0, type: float32, value: 26.5 }
      - { offset: 4, type: int16, value: 100 }
      - { offset: 8, type: float64, value: 3.1415926 }
      - { offset: 20, type: string, length: 16, value: "S7-MOCK-0001" }
      - { offset: 36, type: bytes, length: 4, value: "deadbeef" }
      - { offset: 40, bit: 0, type: bool, value: false }
  - area: DB
    db: 2
    start: 0
    size: 64
    access: readonly
    values:
      - { offset: 0, type: uint16, value: 200 }
      - { offset: 2, type: int16, value: 25 }
`

function downloadMemoryFileTemplate() {
  downloadText('s7-memory-template.yaml', S7_MEMORY_TEMPLATE, 'application/yaml;charset=utf-8')
}

function valueByteSize(v: S7Value): number {
  switch (v.type) {
    case 'bool':
      return 0
    case 'byte':
      return 1
    case 'int16':
    case 'uint16':
      return 2
    case 'int32':
    case 'uint32':
    case 'float32':
      return 4
    case 'float64':
      return 8
    case 'string':
    case 'bytes':
      return v.length || 0
    default:
      return 0
  }
}

function isNumericType(type: string): boolean {
  return ['byte', 'int16', 'uint16', 'int32', 'uint32', 'float32', 'float64'].includes(type)
}

function isLengthType(type: string): boolean {
  return type === 'string' || type === 'bytes'
}

function blockSummary(block: S7Block): string {
  const area = (block.area || '').toUpperCase()
  const label = area === 'DB' ? `DB${block.db || 0}` : area === 'V' ? 'V 区（DB1）' : `${area} 区`
  const access = block.access === 'readonly' ? '只读' : '可读写'
  return `${label} · 起始 ${block.start || 0} · ${block.size || 0} 字节 · ${access}`
}

function addBlock() {
  s7.value.blocks!.push({
    area: 'DB',
    db: 1,
    start: 0,
    size: 64,
    access: 'readwrite',
    values: [],
  })
  // 手动新增的区块直接展开，方便马上编辑
  collapsedBlocks.value[s7.value.blocks!.length - 1] = false
}

function removeBlock(index: number) {
  s7.value.blocks!.splice(index, 1)
  const next: Record<number, boolean> = {}
  for (const [key, value] of Object.entries(collapsedBlocks.value)) {
    const current = Number(key)
    if (current < index) next[current] = value
    else if (current > index) next[current - 1] = value
  }
  replaceS7CollapseMap(collapsedBlocks.value, next)
}

function onAreaChange(block: S7Block) {
  if (block.area === 'DB') {
    if (!block.db) block.db = 1
  } else if (block.area === 'V') {
    if (block.db !== 0 && block.db !== 1) block.db = 1
  } else {
    delete block.db
  }
}

function addValue(block: S7Block) {
  if (!block.values) block.values = []
  let nextOffset = 0
  for (const item of block.values) {
    const size = Math.max(1, valueByteSize(item))
    nextOffset = Math.max(nextOffset, (item.offset || 0) + size)
  }
  block.values.push({ offset: nextOffset, type: 'int16', value: 0 })
}

function removeValue(block: S7Block, index: number) {
  block.values?.splice(index, 1)
}

function onValueTypeChange(v: S7Value) {
  if (v.type === 'bool') {
    delete v.length
    if (v.bit === undefined) v.bit = 0
    if (typeof v.value !== 'boolean') v.value = false
    return
  }
  delete v.bit
  if (v.type === 'string') {
    if (!v.length) v.length = 16
    if (typeof v.value !== 'string') v.value = ''
    return
  }
  if (v.type === 'bytes') {
    if (!v.length) v.length = 4
    if (typeof v.value !== 'string') v.value = ''
    return
  }
  delete v.length
  if (v.type === 'float32' || v.type === 'float64') {
    if (typeof v.value !== 'number') v.value = 0
    return
  }
  if (typeof v.value !== 'number' || !Number.isInteger(v.value)) v.value = 0
}

function clearTransferStatus() {
  configTransferMessage.value = ''
  configTransferError.value = ''
}

async function exportS7Config(format: 'yaml' | 'json') {
  if (exportingFormat.value) return
  clearTransferStatus()
  exportingFormat.value = format
  try {
    const payload = memoryFileActive.value
      ? { project_id: props.project.id, format, memory_file: (s7.value.memory_file || '').trim() }
      : { project_id: props.project.id, format, blocks: s7.value.blocks || [] }
    const text = await api.exportS7Config(payload)
    const ext = format === 'json' ? 'json' : 'yaml'
    const filename = `s7-memory-${props.project.id || 'config'}.${ext}`
    downloadText(filename, text, format === 'json' ? 'application/json;charset=utf-8' : 'application/yaml;charset=utf-8')
    configTransferMessage.value = `已导出 ${filename}，可直接作为 memory_file 使用，也可通过“导入配置”重新导入`
  } catch (err) {
    configTransferError.value = err instanceof Error ? err.message : String(err)
  } finally {
    exportingFormat.value = ''
  }
}

function triggerConfigImport() {
  configFileInput.value?.click()
}

async function onConfigImportFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  clearTransferStatus()
  const memoryFileHint =
    s7.value.memory_file && s7.value.memory_file.trim()
      ? '（当前配置了 memory_file，导入后会清空该路径并改用导入的内联区块）'
      : ''
  if (
    !window.confirm(
      `导入「${file.name}」将覆盖当前项目的全部 S7 区块配置${memoryFileHint}，保存并应用后生效，是否继续？`,
    )
  ) {
    return
  }
  try {
    const text = await file.text()
    const result = await api.parseS7Memory(text)
    s7.value.blocks = result.blocks
    delete s7.value.memory_file
    replaceS7CollapseMap(collapsedBlocks.value, {})
    resetImportMessages()
    const fieldCount = result.blocks.reduce((sum, block) => sum + (block.values?.length || 0), 0)
    configTransferMessage.value = `已导入 ${result.blocks.length} 个区块、${fieldCount} 个字段；请点击右上角“保存并应用”后生效`
  } catch (err) {
    configTransferError.value = err instanceof Error ? err.message : String(err)
  }
}

function toggleImport() {
  importOpen.value = !importOpen.value
}

function resetImportMessages() {
  importSummary.value = ''
  importErrors.value = []
  importWarnings.value = []
}

function fillImportExample() {
  resetImportMessages()
  importText.value = [
    '地址,类型,初始值,长度',
    'DB1.DBD0,float32,26.5,',
    'DB1.DBW4,int16,100,',
    'DB1.DBX40.0,bool,false,',
    'M4.0,bool,true,',
    'MW6,uint16,500,',
  ].join('\n')
}

function triggerImportFile() {
  importFileInput.value?.click()
}

async function onImportFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  resetImportMessages()
  try {
    importText.value = await file.text()
  } catch (err) {
    importErrors.value = [`读取文件失败：${err instanceof Error ? err.message : String(err)}`]
  }
}

function runBatchImport() {
  resetImportMessages()
  if (memoryFileActive.value) {
    importErrors.value = ['当前使用独立内存文件 memory_file，请直接编辑该文件后再导入或改为内联 blocks']
    return
  }
  const result = importS7Rows(importText.value, s7.value)
  importErrors.value = result.errors
  importWarnings.value = result.warnings
  const okCount = result.added + result.updated
  if (okCount > 0) {
    importSummary.value = `已写入配置：新增 ${result.added} 个字段，更新 ${result.updated} 个字段${
      result.errors.length ? `，${result.errors.length} 行失败` : ''
    }；点击右上角“保存并应用”后持久化生效`
    if (result.errors.length === 0) importText.value = ''
  } else {
    importSummary.value = `未导入任何字段${result.errors.length ? `（${result.errors.length} 行失败）` : ''}`
  }
}

const copied = ref(false)
let copyTimer: number | undefined

async function copyS7Address() {
  if (!(await copyText(s7URL.value))) return
  copied.value = true
  window.clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => {
    copied.value = false
  }, 1500)
}

onBeforeUnmount(() => window.clearTimeout(copyTimer))
</script>

<template>
  <div class="route-editor card s7-editor">
    <div class="editor-head">
      <div>
        <div class="section-title">S7 协议模拟服务</div>
        <p class="editor-desc">
          当前项目可独立开启西门子 S7 服务端模拟（经典 S7comm 绝对地址访问），支持 I / Q / M / V / DB 区内存读写、只读区块与固定初始值持久化。
        </p>
      </div>
      <label class="switch-field">
        <input v-model="s7.enabled" type="checkbox" />
        <span class="switch-track"><span class="switch-thumb"></span></span>
        <span class="switch-label">{{ s7.enabled ? '已启用' : '未启用' }}</span>
      </label>
    </div>

    <div class="s7-config-grid">
      <label class="field">
        <span>监听端口</span>
        <input v-model.number="s7.port" type="number" min="1" max="65535" placeholder="102" />
      </label>
      <label class="field">
        <span>Rack</span>
        <input v-model.number="s7.rack" type="number" min="0" max="7" placeholder="0" />
      </label>
      <label class="field">
        <span>Slot</span>
        <input v-model.number="s7.slot" type="number" min="0" max="31" placeholder="1" />
      </label>
      <label class="field">
        <span>PDU 大小</span>
        <input v-model.number="s7.pdu_size" type="number" min="240" max="960" placeholder="480" />
      </label>
    </div>
    <div class="hint callout callout-row">
      <span class="callout-text">
        S7 连接地址：<code>{{ s7URL }}</code>（TCP，ISO-on-TCP，经典 S7comm；DB 区需使用绝对地址如 DB1.DBD0）
      </span>
      <button class="btn ghost small" type="button" @click="copyS7Address">
        {{ copied ? '已复制' : '复制' }}
      </button>
    </div>
    <div class="hint">
      端口默认 102，可直接被 Snap7 / S7.Net / gos7 等客户端连接（Windows 一般无需额外权限；Linux 与容器绑定 102 需要 root 或 CAP_NET_BIND_SERVICE，可改为 1102 等高端口）。仅支持经典 S7comm 绝对地址访问，不支持 S7comm-plus 符号寻址与程序下载。修改后点击右上角“保存并应用”热生效。
    </div>

    <section :class="['rule-section', 's7-identity-section', { collapsed: identityCollapsed }]">
      <div
        class="rule-section-head s7-collapsible-head"
        role="button"
        tabindex="0"
        :title="identityCollapsed ? '点击展开 CPU 标识' : '点击收起 CPU 标识'"
        @click="toggleIdentity"
        @keydown.enter.self.prevent="toggleIdentity"
        @keydown.space.self.prevent="toggleIdentity"
      >
        <div class="rule-section-title">
          <span :class="['s7-collapse-arrow', { collapsed: identityCollapsed }]">▾</span>
          <span>CPU 标识</span>
          <span class="muted">identity（可选）</span>
        </div>
        <span class="s7-collapsible-hint">{{ identityCollapsed ? '已收起，点击展开' : '点击收起' }}</span>
      </div>
      <template v-if="!identityCollapsed">
        <p class="rule-section-desc s7-identity-desc">
          可选信息：为后续 SZL 识别查询预留；当前版本尚未实现 SZL 查询，因此不影响连接与读写，留空即可。
        </p>
        <div class="rule-grid">
          <label class="field col-6">
            <span>订货号 order_number</span>
            <input v-model="s7.identity!.order_number" placeholder="例如 6ES7 214-1AG40-0XB0" />
          </label>
          <label class="field col-6">
            <span>模块类型 module_type</span>
            <input v-model="s7.identity!.module_type" placeholder="例如 CPU 1214C DC/DC/DC" />
          </label>
          <label class="field col-6">
            <span>序列号 serial_number</span>
            <input v-model="s7.identity!.serial_number" placeholder="例如 MOCK0001" />
          </label>
        </div>
      </template>
    </section>

    <section class="rule-section">
      <div class="rule-section-head">
        <div class="rule-section-title">
          <span>内存区块与固定初始值</span>
          <span class="muted">blocks</span>
          <span class="count-pill">{{ s7.blocks?.length || 0 }}</span>
        </div>
        <div class="s7-section-actions">
          <button
            v-if="(s7.blocks?.length || 0) > 0"
            class="btn ghost small"
            type="button"
            @click="toggleAllBlocks"
          >
            {{ allBlocksCollapsed ? '全部展开' : '全部收起' }}
          </button>
          <button
            class="btn ghost small"
            type="button"
            :disabled="Boolean(exportingFormat)"
            title="将当前 S7 区块配置导出为 memory_file 格式 YAML 文件"
            @click="exportS7Config('yaml')"
          >
            {{ exportingFormat === 'yaml' ? '导出中...' : '导出 YAML' }}
          </button>
          <button
            class="btn ghost small"
            type="button"
            :disabled="Boolean(exportingFormat)"
            title="将当前 S7 区块配置导出为 memory_file 格式 JSON 文件"
            @click="exportS7Config('json')"
          >
            {{ exportingFormat === 'json' ? '导出中...' : '导出 JSON' }}
          </button>
          <button
            class="btn ghost small"
            type="button"
            title="导入 memory_file 格式的 YAML/JSON 文件，覆盖当前项目的全部 S7 区块"
            @click="triggerConfigImport"
          >
            导入配置
          </button>
          <input
            ref="configFileInput"
            class="visually-hidden"
            type="file"
            accept=".yaml,.yml,.json"
            @change="onConfigImportFileChange"
          />
          <button
            class="btn ghost small"
            type="button"
            :disabled="memoryFileActive"
            :title="memoryFileActive ? '使用 memory_file 时请直接编辑文件' : '从表格/CSV/JSON 批量导入测点'"
            @click="toggleImport"
          >
            {{ importOpen ? '收起批量导入' : '批量导入' }}
          </button>
          <button
            class="btn ghost small"
            type="button"
            :disabled="memoryFileActive"
            :title="memoryFileActive ? '使用 memory_file 时请在文件中定义区块' : '新增一个内存区块'"
            @click="addBlock"
          >
            + 添加区块
          </button>
        </div>
      </div>
      <p class="rule-section-desc">
        每个区块定义一段连续内存：I（输入）/ Q（输出）/ M（标志）区按区域唯一，V 区固定映射为 DB1，DB 区按 DB 编号区分。
        <code>offset</code> 为相对区块起始的相对字节偏移，多字节数值按 S7 大端编码。支持将当前区块配置导出为 memory_file 格式的
        YAML/JSON，也支持导入该格式文件覆盖当前区块。
      </p>
      <div v-if="configTransferMessage" class="publish-result ok s7-transfer-result">{{ configTransferMessage }}</div>
      <div v-if="configTransferError" class="error-box s7-transfer-result">{{ configTransferError }}</div>

      <div v-if="importOpen" class="rule-card s7-import-panel">
        <div class="s7-import-head">
          <strong>批量导入测点</strong>
          <span class="muted">
            支持从 Excel 直接复制粘贴（制表符/逗号/分号分隔）、CSV/TXT 文件或 JSON 数组；列顺序为
            <code>地址,类型,初始值,长度</code>（第四列仅 string/bytes 需要），带表头时按表头名称识别，多余列会忽略。地址支持
            <code>DB1.DBD0</code>、<code>DB1.DBX0.0</code>、<code>M0.0</code>、<code>MW6</code>、<code>IW2</code>、<code>V0.0</code>
            等写法，未定义的区块会自动创建并按需扩展大小。
          </span>
        </div>
        <textarea
          v-model="importText"
          class="code s7-import-textarea"
          rows="7"
          spellcheck="false"
          placeholder="地址,类型,初始值,长度&#10;DB1.DBD0,float32,26.5,&#10;DB1.DBW4,int16,100,&#10;DB1.DBX40.0,bool,false,&#10;M4.0,bool,true,"
        ></textarea>
        <div class="s7-import-actions">
          <input
            ref="importFileInput"
            class="visually-hidden"
            type="file"
            accept=".csv,.tsv,.txt,.json"
            @change="onImportFileChange"
          />
          <button class="btn ghost small" type="button" @click="triggerImportFile">选择文件</button>
          <button class="btn ghost small" type="button" @click="fillImportExample">填入示例</button>
          <button class="btn primary small" type="button" :disabled="!importText.trim()" @click="runBatchImport">
            解析并导入到配置
          </button>
        </div>
        <div v-if="importSummary" class="publish-result ok s7-import-result">{{ importSummary }}</div>
        <div v-if="importWarnings.length" class="s7-import-warnings">
          <div v-for="(warning, index) in importWarnings" :key="'s7-warn-' + index">{{ warning }}</div>
        </div>
        <div v-if="importErrors.length" class="error-box s7-import-errors">
          <div v-for="(message, index) in importErrors" :key="'s7-err-' + index">{{ message }}</div>
        </div>
      </div>

      <div class="s7-memory-file-box">
        <div class="field">
          <span>独立内存文件 memory_file（可选）</span>
          <div class="s7-memory-file-row">
            <input
              v-model="s7.memory_file"
              placeholder="例如 fixtures/s7-memory.yaml；留空则使用下方内联区块"
              spellcheck="false"
            />
            <button class="btn ghost small" type="button" @click="downloadMemoryFileTemplate">下载模板</button>
          </div>
        </div>
        <div class="hint">
          测点很多时，可把区块与测点定义单独保存成一个 YAML/JSON 文件（顶层为
          <code>blocks:</code>，相对路径基于配置文件所在目录），主配置里只保留文件路径，方便单独维护与版本管理；不用可留空，直接使用下方内联区块（两者不能同时配置）。可点击“下载模板”按示例文件填写。
        </div>
      </div>

      <template v-if="!memoryFileActive">
        <div v-if="!(s7.blocks && s7.blocks.length)" class="rule-empty">
          暂无内存区块，点击右上角“添加区块”创建，或使用“批量导入”按 PLC 地址快速导入测点。
        </div>
        <div
          v-for="(block, bi) in s7.blocks || []"
          :key="'s7-block-' + bi"
          class="rule-card s7-block-card"
          :class="{ collapsed: isBlockCollapsed(bi) }"
        >
          <div
            class="rule-card-head s7-block-head"
            role="button"
            tabindex="0"
            :title="isBlockCollapsed(bi) ? '点击展开区块' : '点击收起区块'"
            @click="toggleBlockCollapsed(bi)"
            @keydown.enter.self.prevent="toggleBlockCollapsed(bi)"
            @keydown.space.self.prevent="toggleBlockCollapsed(bi)"
          >
            <div class="s7-block-title">
              <span :class="['s7-collapse-arrow', { collapsed: isBlockCollapsed(bi) }]">▾</span>
              <span class="rule-card-title">区块 #{{ bi + 1 }}</span>
              <span class="s7-block-summary">{{ blockSummary(block) }}</span>
              <span class="s7-block-field-count">{{ block.values?.length || 0 }} 个字段</span>
            </div>
            <button class="btn ghost danger small" type="button" @click.stop="removeBlock(bi)">删除区块</button>
          </div>
          <div v-show="!isBlockCollapsed(bi)" class="s7-block-body">
            <div class="s7-block-grid">
              <label class="field">
                <span>区域 area</span>
                <select v-model="block.area" @change="onAreaChange(block)">
                  <option v-for="area in areaOptions" :key="area" :value="area">{{ area }}</option>
                </select>
              </label>
              <label class="field">
                <span>DB 编号</span>
                <input
                  v-model.number="block.db"
                  type="number"
                  min="1"
                  max="65535"
                  :disabled="block.area !== 'DB' && block.area !== 'V'"
                  :placeholder="block.area !== 'DB' && block.area !== 'V' ? '—' : '1'"
                />
              </label>
              <label class="field">
                <span>起始地址 start</span>
                <input v-model.number="block.start" type="number" min="0" placeholder="0" />
              </label>
              <label class="field">
                <span>大小（字节）</span>
                <input v-model.number="block.size" type="number" min="1" max="65536" placeholder="64" />
              </label>
              <label class="field">
                <span>访问权限</span>
                <select v-model="block.access">
                  <option value="readwrite">可读写</option>
                  <option value="readonly">只读</option>
                </select>
              </label>
              <div class="s7-row-actions">
                <button class="btn ghost small" type="button" @click="addValue(block)">+ 添加字段</button>
              </div>
            </div>

            <div v-if="!(block.values && block.values.length)" class="rule-empty s7-value-empty">
              该区块暂无字段，内存初始值全部为 0；可添加字段或使用“批量导入”按地址生成字段。
            </div>
            <div v-for="(v, vi) in block.values || []" :key="'s7-value-' + vi" class="s7-value-row">
              <div class="s7-value-grid">
                <label class="field">
                  <span>字节偏移 offset</span>
                  <input v-model.number="v.offset" type="number" min="0" />
                </label>
                <label class="field">
                  <span>位 bit（0-7）</span>
                  <input
                    v-model.number="v.bit"
                    type="number"
                    min="0"
                    max="7"
                    :disabled="v.type !== 'bool'"
                    :placeholder="v.type !== 'bool' ? '—' : ''"
                  />
                </label>
                <label class="field">
                  <span>数据类型</span>
                  <select v-model="v.type" @change="onValueTypeChange(v)">
                    <option v-for="option in valueTypeOptions" :key="option.value" :value="option.value">
                      {{ option.label }}
                    </option>
                  </select>
                </label>
                <label class="field">
                  <span>长度（字节）</span>
                  <input
                    v-model.number="v.length"
                    type="number"
                    min="1"
                    max="1024"
                    :disabled="!isLengthType(v.type)"
                    :placeholder="!isLengthType(v.type) ? '—' : ''"
                  />
                </label>
                <div class="field s7-initial-value">
                  <span>固定初始值{{ v.type === 'bytes' ? '（十六进制）' : '' }}</span>
                  <label v-if="v.type === 'bool'" class="check-box s7-bool-input">
                    <input v-model="v.value" type="checkbox" />
                    <span>{{ v.value ? 'true (1)' : 'false (0)' }}</span>
                  </label>
                  <input
                    v-else-if="isNumericType(v.type)"
                    v-model.number="v.value"
                    type="number"
                    :step="v.type === 'float32' || v.type === 'float64' ? 'any' : '1'"
                  />
                  <input v-else v-model="v.value" spellcheck="false" placeholder="字符串或十六进制字节" />
                </div>
                <div class="s7-row-actions">
                  <button class="btn ghost danger small" type="button" @click="removeValue(block, vi)">删除字段</button>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>
    </section>

    <S7MemoryPanel :project="project" />
  </div>
</template>
