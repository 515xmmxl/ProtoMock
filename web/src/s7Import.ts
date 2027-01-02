import type { S7Block, S7Config, S7Value } from './types'

export interface S7ImportResult {
  added: number
  updated: number
  errors: string[]
  warnings: string[]
}

interface ParsedRow {
  line: number
  address: string
  type: string
  value: unknown
  length?: string
}

interface ParsedAddress {
  area: 'I' | 'Q' | 'M' | 'DB'
  db?: number
  offset: number
  bit?: number
  isBit: boolean
}

const TYPE_ALIASES: Record<string, string> = {
  bool: 'bool',
  boolean: 'bool',
  bit: 'bool',
  byte: 'byte',
  sint: 'byte',
  int16: 'int16',
  int: 'int16',
  short: 'int16',
  uint16: 'uint16',
  word: 'uint16',
  uint: 'uint16',
  int32: 'int32',
  dint: 'int32',
  uint32: 'uint32',
  dword: 'uint32',
  udint: 'uint32',
  float32: 'float32',
  float: 'float32',
  real: 'float32',
  float64: 'float64',
  double: 'float64',
  lreal: 'float64',
  string: 'string',
  str: 'string',
  bytes: 'bytes',
  hex: 'bytes',
}

const TYPE_BYTE_SIZES: Record<string, number> = {
  byte: 1,
  int16: 2,
  uint16: 2,
  int32: 4,
  uint32: 4,
  float32: 4,
  float64: 8,
}

const LENGTH_TYPES = new Set(['string', 'bytes'])

export function normalizeS7ImportType(raw: string): string | null {
  const key = (raw || '').trim().toLowerCase()
  return TYPE_ALIASES[key] ?? null
}

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

function detectDelimiter(line: string): string {
  if (line.includes('\t')) return '\t'
  if (line.includes(',')) return ','
  if (line.includes(';')) return ';'
  return ''
}

// 解析 CSV/TSV 单行，支持双引号包裹含分隔符的单元格与 "" 转义
function splitDelimited(line: string, delimiter: string): string[] {
  if (!delimiter) return line.trim().split(/\s+/)
  const cells: string[] = []
  let current = ''
  let inQuotes = false
  for (let i = 0; i < line.length; i++) {
    const ch = line[i]
    if (ch === '"') {
      if (inQuotes && line[i + 1] === '"') {
        current += '"'
        i++
      } else {
        inQuotes = !inQuotes
      }
    } else if (ch === delimiter && !inQuotes) {
      cells.push(current)
      current = ''
    } else {
      current += ch
    }
  }
  cells.push(current)
  return cells.map((cell) => cell.trim())
}

function parseJsonRows(text: string): { rows: ParsedRow[]; errors: string[] } {
  let data: unknown
  try {
    data = JSON.parse(text)
  } catch (err) {
    return { rows: [], errors: [`JSON 解析失败：${errorMessage(err)}`] }
  }
  let items: unknown[]
  if (Array.isArray(data)) {
    items = data
  } else if (data && typeof data === 'object') {
    const obj = data as Record<string, unknown>
    if (Array.isArray(obj.rows)) items = obj.rows
    else if (Array.isArray(obj.points)) items = obj.points
    else return { rows: [], errors: ['JSON 需为对象数组，或包含 rows / points 数组'] }
  } else {
    return { rows: [], errors: ['JSON 需为数组'] }
  }
  const rows: ParsedRow[] = []
  const errors: string[] = []
  items.forEach((item, index) => {
    if (!item || typeof item !== 'object' || Array.isArray(item)) {
      errors.push(`第 ${index + 1} 项不是对象`)
      return
    }
    const rec = item as Record<string, unknown>
    const address = String(rec.address ?? rec.addr ?? rec['地址'] ?? '').trim()
    const type = String(rec.type ?? rec['类型'] ?? '').trim()
    const value = rec.value ?? rec['初始值'] ?? rec['值'] ?? ''
    const lengthRaw = rec.length ?? rec['长度']
    const length = lengthRaw === undefined || lengthRaw === null || lengthRaw === '' ? undefined : String(lengthRaw)
    rows.push({ line: index + 1, address, type, value, length })
  })
  return { rows, errors }
}

function parseDelimitedRows(text: string): { rows: ParsedRow[]; errors: string[] } {
  const sourceLines = text.split(/\r?\n/)
  const lines: Array<{ line: number; raw: string }> = []
  sourceLines.forEach((raw, index) => {
    const trimmed = raw.trim()
    if (!trimmed || trimmed.startsWith('#')) return
    lines.push({ line: index + 1, raw })
  })
  if (lines.length === 0) return { rows: [], errors: ['导入内容为空'] }
  const delimiter = detectDelimiter(lines[0].raw)
  const firstCells = splitDelimited(lines[0].raw, delimiter)
  const addrHeader = firstCells.findIndex((cell) => /地址|address|addr/i.test(cell))
  const typeHeader = firstCells.findIndex((cell) => /类型|type/i.test(cell))
  const valueHeader = firstCells.findIndex((cell) => /初始值|^值$|value/i.test(cell))
  const firstLooksHeader = /^(地址|address|addr)$/i.test((firstCells[0] || '').trim())
  // 仅当首行同时具备地址、类型、初始值表头，或首列明确是“地址”表头时按表头处理，避免把含特殊文本的数据行误判为表头
  const hasHeader =
    (addrHeader >= 0 && typeHeader >= 0 && valueHeader >= 0) || firstLooksHeader
  let addrIndex = 0
  let typeIndex = 1
  let valueIndex = 2
  let lengthIndex = 3
  let startIndex = 0
  if (hasHeader) {
    if (addrHeader < 0 || typeHeader < 0 || valueHeader < 0) {
      return { rows: [], errors: ['表头需至少包含“地址”“类型”“初始值”三列'] }
    }
    addrIndex = addrHeader
    typeIndex = typeHeader
    valueIndex = valueHeader
    const lenHeader = firstCells.findIndex((cell) => /长度|length/i.test(cell))
    lengthIndex = lenHeader
    startIndex = 1
  }
  const rows: ParsedRow[] = []
  for (let i = startIndex; i < lines.length; i++) {
    const cells = splitDelimited(lines[i].raw, delimiter)
    const address = (cells[addrIndex] ?? '').trim()
    const type = (cells[typeIndex] ?? '').trim()
    const value = cells[valueIndex] ?? ''
    const length = lengthIndex >= 0 ? cells[lengthIndex] : undefined
    rows.push({ line: lines[i].line, address, type, value, length: length?.trim() ? length.trim() : undefined })
  }
  return { rows, errors: [] }
}

function parseImportText(text: string): { rows: ParsedRow[]; errors: string[] } {
  // 去掉 UTF-8 BOM，避免 Windows 导出的 CSV/JSON 首字符解析异常
  const trimmed = text.replace(/^\ufeff/, '').trim()
  if (!trimmed) return { rows: [], errors: ['导入内容为空'] }
  if (trimmed.startsWith('[') || trimmed.startsWith('{')) {
    return parseJsonRows(trimmed)
  }
  return parseDelimitedRows(trimmed)
}

function validateAddress(address: ParsedAddress, raw: string): ParsedAddress {
  if (address.area === 'DB') {
    if (!Number.isInteger(address.db) || (address.db ?? 0) < 1 || (address.db ?? 0) > 65535) {
      throw new Error(`DB 编号必须在 1-65535 之间: ${raw}`)
    }
  }
  if (!Number.isInteger(address.offset) || address.offset < 0 || address.offset >= 1 << 20) {
    throw new Error(`地址偏移超出范围: ${raw}`)
  }
  if (address.isBit) {
    if (address.bit === undefined || !Number.isInteger(address.bit) || address.bit < 0 || address.bit > 7) {
      throw new Error(`位号必须在 0-7 之间: ${raw}`)
    }
  }
  return address
}

function parseS7Address(raw: string): ParsedAddress {
  const original = (raw || '').trim()
  if (!original) throw new Error('地址不能为空')
  const addr = original.replace(/^%/, '').replace(/\s+/g, '').toUpperCase()

  let match = /^DB(\d+)\.(DBX|DBB|DBW|DBD)(\d+)(?:\.(\d+))?$/.exec(addr)
  if (match) {
    const db = Number(match[1])
    const kind = match[2]
    const offset = Number(match[3])
    if (kind === 'DBX') {
      if (match[4] === undefined) throw new Error('DBX 位地址缺少位号，例如 DB1.DBX0.0')
      return validateAddress({ area: 'DB', db, offset, bit: Number(match[4]), isBit: true }, original)
    }
    if (match[4] !== undefined) throw new Error('非位地址不能带位号')
    return validateAddress({ area: 'DB', db, offset, isBit: false }, original)
  }

  // V 区约定映射为 DB1
  match = /^V(B|W|D)?(\d+)(?:\.(\d+))?$/.exec(addr)
  if (match) {
    const kind = match[1] ?? ''
    const offset = Number(match[2])
    if (match[3] !== undefined) {
      if (kind) throw new Error('位地址不能带 B/W/D 前缀')
      return validateAddress({ area: 'DB', db: 1, offset, bit: Number(match[3]), isBit: true }, original)
    }
    return validateAddress({ area: 'DB', db: 1, offset, isBit: false }, original)
  }

  match = /^([IQM])(B|W|D)(\d+)$/.exec(addr)
  if (match) {
    return validateAddress({ area: match[1] as 'I' | 'Q' | 'M', offset: Number(match[3]), isBit: false }, original)
  }
  match = /^([IQM])(\d+)\.(\d+)$/.exec(addr)
  if (match) {
    return validateAddress(
      { area: match[1] as 'I' | 'Q' | 'M', offset: Number(match[2]), bit: Number(match[3]), isBit: true },
      original,
    )
  }
  match = /^([IQM])(\d+)$/.exec(addr)
  if (match) {
    return validateAddress({ area: match[1] as 'I' | 'Q' | 'M', offset: Number(match[2]), isBit: false }, original)
  }
  throw new Error(`无法识别的地址格式 ${original}（示例：DB1.DBD0、DB1.DBX0.0、M0.0、MW6、IW2）`)
}

function parseRowLength(row: ParsedRow, type: string): number | undefined {
  if (!LENGTH_TYPES.has(type)) return undefined
  if (!row.length) {
    throw new Error(`类型 ${type} 需要在“长度”列（第 4 列或 JSON length）指定字节长度`)
  }
  const length = Number(row.length)
  if (!Number.isInteger(length) || length < 1 || length > 1024) {
    throw new Error('长度必须是 1-1024 的整数')
  }
  return length
}

function parseNumberValue(raw: unknown, integer: boolean, min: number, max: number, label: string): number {
  if (typeof raw === 'boolean' || raw === null || raw === undefined) {
    throw new Error(`${label} 必须是数字`)
  }
  const text = String(raw).trim()
  if (!text) throw new Error(`${label} 不能为空`)
  const value = Number(text)
  if (!Number.isFinite(value)) throw new Error(`无法解析数字: ${text}`)
  if (integer && !Number.isInteger(value)) throw new Error(`${label} 必须是整数`)
  if (value < min || value > max) throw new Error(`${label} 超出范围（${min} ~ ${max}）`)
  return value
}

function parseRowValue(type: string, length: number | undefined, raw: unknown): S7Value['value'] {
  switch (type) {
    case 'bool': {
      if (typeof raw === 'boolean') return raw
      const text = String(raw ?? '').trim().toLowerCase()
      if (['true', '1', '是', 'on', 'yes'].includes(text)) return true
      if (['false', '0', '否', 'off', 'no', ''].includes(text)) return false
      throw new Error(`无法解析布尔值 ${String(raw)}（可用 true/false、1/0）`)
    }
    case 'byte':
      return parseNumberValue(raw, true, 0, 255, 'byte 值')
    case 'int16':
      return parseNumberValue(raw, true, -32768, 32767, 'int16 值')
    case 'uint16':
      return parseNumberValue(raw, true, 0, 65535, 'uint16 值')
    case 'int32':
      return parseNumberValue(raw, true, -2147483648, 2147483647, 'int32 值')
    case 'uint32':
      return parseNumberValue(raw, true, 0, 4294967295, 'uint32 值')
    case 'float32':
      return parseNumberValue(raw, false, -3.4028234663852886e38, 3.4028234663852886e38, 'float32 值')
    case 'float64':
      return parseNumberValue(raw, false, -Number.MAX_VALUE, Number.MAX_VALUE, 'float64 值')
    case 'string': {
      if (raw !== null && typeof raw === 'object') throw new Error('字符串值不能是对象')
      const text = String(raw ?? '')
      const bytes = new TextEncoder().encode(text).length
      if (bytes > (length ?? 0)) {
        throw new Error(`字符串按 UTF-8 编码后长度 ${bytes} 超过 length ${length}`)
      }
      return text
    }
    case 'bytes': {
      if (raw !== null && typeof raw === 'object') throw new Error('bytes 值必须是十六进制字符串')
      const cleaned = String(raw ?? '')
        .replace(/0x/gi, '')
        .replace(/\s+/g, '')
        .toLowerCase()
      if (cleaned.length % 2 !== 0 || !/^[0-9a-f]*$/.test(cleaned)) {
        throw new Error('bytes 值必须是偶数长度的十六进制字符串')
      }
      if (cleaned.length / 2 > (length ?? 0)) {
        throw new Error(`字节数据长度 ${cleaned.length / 2} 超过 length ${length}`)
      }
      return cleaned
    }
    default:
      throw new Error(`不支持的数据类型: ${type}`)
  }
}

function fieldByteSize(type: string, length?: number): number {
  if (type === 'bool') return 0
  if (type === 'string' || type === 'bytes') return length ?? 0
  return TYPE_BYTE_SIZES[type] ?? 0
}

function blockKeyOf(block: S7Block): string {
  const area = (block.area || '').toUpperCase().trim()
  if (area === 'V') return 'DB1'
  if (area === 'DB') return `DB${Number(block.db) || 0}`
  return area
}

function fieldSpan(v: S7Value): { start: number; end: number } | null {
  const type = normalizeS7ImportType(String(v.type ?? ''))
  if (!type) return null
  const offset = Number(v.offset ?? 0)
  if (!Number.isFinite(offset)) return null
  if (type === 'bool') {
    const start = offset * 8 + Number(v.bit ?? 0)
    return { start, end: start + 1 }
  }
  const size = fieldByteSize(type, Number(v.length ?? 0))
  if (size <= 0) return null
  return { start: offset * 8, end: (offset + size) * 8 }
}

function isSameField(
  value: S7Value,
  address: ParsedAddress,
  type: string,
  length: number | undefined,
  offset: number,
): boolean {
  if ((Number(value.offset) || 0) !== offset) return false
  if (normalizeS7ImportType(String(value.type ?? '')) !== type) return false
  if (type === 'bool') return Number(value.bit ?? 0) === (address.bit ?? 0)
  if (type === 'string' || type === 'bytes') return Number(value.length ?? 0) === (length ?? 0)
  return true
}

function expandBlock(block: S7Block, key: string, required: number, result: S7ImportResult, line: number) {
  const newSize = Math.ceil(required / 16) * 16
  block.size = newSize
  result.warnings.push(`第 ${line} 行：区块 ${key} 大小自动扩展为 ${newSize} 字节以容纳该字段`)
}

function applyRow(row: ParsedRow, s7: S7Config, result: S7ImportResult) {
  const address = parseS7Address(row.address)
  const type = normalizeS7ImportType(row.type)
  if (!type) throw new Error(`不支持的数据类型 ${row.type || '(空)'}`)
  if (type === 'bool' && !address.isBit) {
    throw new Error('bool 类型地址必须包含位号，例如 DB1.DBX0.0 或 M0.0')
  }
  if (type !== 'bool' && address.isBit) {
    throw new Error('非 bool 类型不能使用位地址，请改用 DB1.DBD0 / MW6 等字节地址')
  }
  const length = parseRowLength(row, type)
  const value = parseRowValue(type, length, row.value)

  const key = address.area === 'DB' ? `DB${address.db}` : address.area
  if (!s7.blocks) s7.blocks = []
  let block = s7.blocks.find((item) => blockKeyOf(item) === key)
  if (!block) {
    block = {
      area: address.area,
      ...(address.db ? { db: address.db } : {}),
      start: 0,
      size: 16,
      access: 'readwrite',
      values: [],
    }
    s7.blocks.push(block)
    result.warnings.push(`第 ${row.line} 行：自动创建区块 ${key}（初始大小 16 字节）`)
  }
  if (!block.values) block.values = []

  const blockStart = Number(block.start ?? 0)
  if (!Number.isFinite(blockStart) || blockStart < 0) throw new Error('目标区块的 start 配置非法')
  const blockSize = Number(block.size ?? 0)
  if (!Number.isFinite(blockSize) || blockSize < 1) throw new Error('目标区块的 size 配置非法')

  const offset = address.offset - blockStart
  if (offset < 0) throw new Error(`地址偏移 ${address.offset} 小于区块 ${key} 的起始地址 ${blockStart}`)
  const byteSize = fieldByteSize(type, length)
  const requiredEnd = offset + Math.max(1, byteSize)
  if (requiredEnd > 65536) throw new Error(`字段超出单区块最大 65536 字节上限（需要 ${requiredEnd} 字节）`)
  if (blockStart + requiredEnd > 1 << 20) throw new Error(`字段超出最大地址范围 ${1 << 20} 字节`)

  const existing = block.values.find((item) => isSameField(item, address, type, length, offset))
  if (existing) {
    existing.value = value
    result.updated++
    if (requiredEnd > blockSize) expandBlock(block, key, requiredEnd, result, row.line)
    return
  }

  const newStartBit = type === 'bool' ? offset * 8 + (address.bit ?? 0) : offset * 8
  const newEndBit = type === 'bool' ? newStartBit + 1 : (offset + byteSize) * 8
  for (const item of block.values) {
    const span = fieldSpan(item)
    if (!span) continue
    if (span.start < newEndBit && newStartBit < span.end) {
      throw new Error(
        `与已有字段（offset ${item.offset}${type === 'bool' ? `, bit ${item.bit ?? 0}` : ''}）区间重叠`,
      )
    }
  }

  const next: S7Value = { offset, type, value }
  if (type === 'bool') next.bit = address.bit ?? 0
  if (length !== undefined) next.length = length
  block.values.push(next)
  result.added++
  if (requiredEnd > blockSize) expandBlock(block, key, requiredEnd, result, row.line)
}

// importS7Rows 解析批量测点文本并写入 S7 配置：支持 CSV/TSV（含可选表头）、JSON 数组或 { rows / points }。
export function importS7Rows(text: string, s7: S7Config): S7ImportResult {
  const result: S7ImportResult = { added: 0, updated: 0, errors: [], warnings: [] }
  const parsed = parseImportText(text)
  result.errors.push(...parsed.errors)
  if (parsed.rows.length === 0) {
    if (result.errors.length === 0) result.errors.push('没有可导入的数据行')
    return result
  }
  for (const row of parsed.rows) {
    try {
      applyRow(row, s7, result)
    } catch (err) {
      const addr = row.address ? `（${row.address}）` : ''
      result.errors.push(`第 ${row.line} 行${addr}：${errorMessage(err)}`)
    }
  }
  return result
}
