import type { Config, HTTPResponse, Project, S7Block, S7Value } from './types'

// 数字输入框清空后 v-model.number 会变成空字符串，小数也无法被后端 int 字段解析，需在保存前拦截
function isNumberValue(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function isIntegerValue(value: unknown): value is number {
  return typeof value === 'number' && Number.isInteger(value)
}

function validateHTTPResponse(label: string, resp: HTTPResponse | undefined, withCount: boolean, errors: string[]) {
  if (!resp) {
    errors.push(`${label} 缺少 response`)
    return
  }
  if (!isIntegerValue(resp.status)) {
    errors.push(`${label}：状态码必须填写整数`)
  } else if (resp.status < 100 || resp.status > 599) {
    errors.push(`${label} 的响应状态码必须在 100-599 之间`)
  }
  if (resp.delay_ms !== undefined) {
    if (!isIntegerValue(resp.delay_ms)) {
      errors.push(`${label}：延迟 (ms) 必须填写整数`)
    } else if (resp.delay_ms < 0) {
      errors.push(`${label} 的 delay_ms 不能为负数`)
    }
  }
  if (resp.body_file && (resp.body || '').trim() !== '') {
    errors.push(`${label} 的 response.body 与 response.body_file 不能同时配置`)
  }
  if (withCount) {
    if (!isIntegerValue(resp.count)) {
      errors.push(`${label}：返回次数必须填写整数`)
    } else if (resp.count <= 0) {
      errors.push(`${label} 的 count 必须大于 0`)
    }
  }
}

function validateMQTTRuleNumbers(
  label: string,
  rule: { qos?: number; delay_ms?: number; interval_ms?: number; count?: number },
  withTiming: boolean,
  errors: string[],
) {
  if (rule.qos !== undefined && (!isIntegerValue(rule.qos) || rule.qos < 0 || rule.qos > 2)) {
    errors.push(`${label}：QoS 仅支持 0、1、2`)
  }
  if (!withTiming) return
  if (rule.delay_ms !== undefined && (!isIntegerValue(rule.delay_ms) || rule.delay_ms < 0)) {
    errors.push(`${label}：延迟 (ms) 必须是不小于 0 的整数`)
  }
  if (rule.interval_ms !== undefined && (!isIntegerValue(rule.interval_ms) || rule.interval_ms < 0)) {
    errors.push(`${label}：间隔 (ms) 必须是不小于 0 的整数`)
  }
  if (rule.count !== undefined && (!isIntegerValue(rule.count) || rule.count < 0)) {
    errors.push(`${label}：次数必须是不小于 0 的整数`)
  }
}

function isWildcardHost(host: string): boolean {
  return host === '0.0.0.0' || host === '::' || host === '[::]'
}

function isConflict(aHost: string, aPort: number, bHost: string, bPort: number): boolean {
  if (aPort !== bPort) return false
  return aHost === bHost || isWildcardHost(aHost) || isWildcardHost(bHost)
}

function intInRange(value: unknown, min: number, max: number): boolean {
  return isIntegerValue(value) && value >= min && value <= max
}

// 与后端一致：数值字段允许数字或可解析为数字的字符串
function numericFieldValue(value: unknown): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return null
}

function s7ValueTypeSize(type: string, length: number | undefined): number {
  switch (type) {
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
      return typeof length === 'number' ? length : -1
    default:
      return -1
  }
}

function validateS7Value(label: string, v: S7Value, blockSize: number, spans: Array<{ start: number; end: number; label: string }>, errors: string[]) {
  const type = (v.type || '').toLowerCase().trim()
  const size = s7ValueTypeSize(type, v.length)
  if (size < 0) {
    if (type === 'string' || type === 'bytes') {
      errors.push(`${label}：类型 ${type} 的 length 必须在 1-1024 之间`)
    } else {
      errors.push(`${label}：不支持的数据类型 ${v.type || '(空)'}`)
    }
    return
  }
  if (!isIntegerValue(v.offset) || v.offset < 0) {
    errors.push(`${label}：offset 必须是不小于 0 的整数`)
    return
  }
  const bit = v.bit ?? 0
  if (!isIntegerValue(bit) || bit < 0 || bit > 7) {
    errors.push(`${label}：bit 必须是 0-7 的整数`)
    return
  }
  let start: number
  let end: number
  if (type === 'bool') {
    if (v.offset >= blockSize) {
      errors.push(`${label}：位字段 offset ${v.offset} 超出区块大小 ${blockSize}`)
      return
    }
    start = v.offset * 8 + bit
    end = start + 1
  } else {
    if (v.offset + size > blockSize) {
      errors.push(`${label}：字段 offset ${v.offset} + 大小 ${size} 超出区块大小 ${blockSize}`)
      return
    }
    start = v.offset * 8
    end = (v.offset + size) * 8
  }
  for (const span of spans) {
    if (span.start < end && start < span.end) {
      errors.push(`${label}：字段区间与 ${span.label} 重叠`)
      break
    }
  }
  spans.push({ start, end, label })

  const value = v.value
  switch (type) {
    case 'bool': {
      if (typeof value !== 'boolean' && value !== 'true' && value !== 'false' && value !== 0 && value !== 1 && value !== '0' && value !== '1') {
        errors.push(`${label}：初始值必须是布尔值`)
      }
      break
    }
    case 'byte':
    case 'uint16':
    case 'uint32': {
      const max = type === 'byte' ? 0xff : type === 'uint16' ? 0xffff : 0xffffffff
      const numeric = numericFieldValue(value)
      if (numeric === null || !Number.isInteger(numeric) || numeric < 0 || numeric > max) {
        errors.push(`${label}：初始值必须是 0-${max} 的整数`)
      }
      break
    }
    case 'int16':
    case 'int32': {
      const min = type === 'int16' ? -32768 : -2147483648
      const max = type === 'int16' ? 32767 : 2147483647
      const numeric = numericFieldValue(value)
      if (numeric === null || !Number.isInteger(numeric) || numeric < min || numeric > max) {
        errors.push(`${label}：初始值必须是 ${min} ~ ${max} 的整数`)
      }
      break
    }
    case 'float32':
    case 'float64': {
      const numeric = numericFieldValue(value)
      if (numeric === null || (type === 'float32' && Math.abs(numeric) > 3.4028234663852886e38)) {
        errors.push(`${label}：初始值必须是合法数字`)
      }
      break
    }
    case 'string': {
      if (typeof value !== 'string') {
        errors.push(`${label}：初始值必须是字符串`)
      } else {
        const bytes = new TextEncoder().encode(value).length
        const length = v.length || 0
        if (bytes > length) errors.push(`${label}：字符串按 UTF-8 编码后长度 ${bytes} 超过 length ${length}`)
      }
      break
    }
    case 'bytes': {
      if (typeof value !== 'string') {
        errors.push(`${label}：初始值必须是十六进制字符串`)
      } else {
        const cleaned = value.replace(/0x/gi, '').replace(/\s+/g, '')
        if (cleaned.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(cleaned)) {
          errors.push(`${label}：初始值必须是偶数长度的十六进制字符串`)
        } else if (cleaned.length / 2 > (v.length || 0)) {
          errors.push(`${label}：字节数据长度 ${cleaned.length / 2} 超过 length ${v.length}`)
        }
      }
      break
    }
  }
}

function validateS7(
  project: Project,
  pLabel: string,
  host: string,
  endpoints: Array<{ label: string; host: string; port: number }>,
  errors: string[],
) {
  const s7 = project.s7
  if (!s7) return
  if (!isNumberValue(s7.port)) {
    errors.push(`${pLabel}：S7 端口必须填写数字`)
  } else if (!Number.isInteger(s7.port) || s7.port < 1 || s7.port > 65535) {
    errors.push(`${pLabel}：S7 端口必须在 1-65535 之间`)
  }
  const s7Port = isNumberValue(s7.port) ? s7.port : NaN
  if (s7.enabled) {
    for (const ep of endpoints) {
      if (isConflict(ep.host, ep.port, host, s7Port)) {
        errors.push(`${pLabel}：S7 监听地址 ${host}:${s7Port} 与${ep.label}冲突`)
      }
    }
    endpoints.push({ label: `项目「${project.name || project.id}」的 S7 服务`, host, port: s7Port })
  }
  const rack = s7.rack ?? 0
  if (!intInRange(rack, 0, 7)) errors.push(`${pLabel}：S7 rack 必须在 0-7 之间`)
  const slot = s7.slot ?? 1
  if (!intInRange(slot, 0, 31)) errors.push(`${pLabel}：S7 slot 必须在 0-31 之间`)
  const pduSize = s7.pdu_size ?? 480
  if (!intInRange(pduSize, 240, 960)) errors.push(`${pLabel}：S7 pdu_size 必须在 240-960 之间`)
  if (s7.identity) {
    const identityFields: Array<[string, string | undefined]> = [
      ['order_number', s7.identity.order_number],
      ['module_type', s7.identity.module_type],
      ['serial_number', s7.identity.serial_number],
    ]
    for (const [name, value] of identityFields) {
      if (typeof value === 'string' && new TextEncoder().encode(value.trim()).length > 64) {
        errors.push(`${pLabel}：S7 identity.${name} 长度不能超过 64 字节`)
      }
    }
  }
  const blocks = s7.blocks || []
  const memoryFile = (s7.memory_file || '').trim()
  if (memoryFile && blocks.length > 0) {
    errors.push(`${pLabel}：S7 memory_file 与 blocks 不能同时配置`)
  }
  const seenBlocks = new Map<string, number>()
  let total = 0
  blocks.forEach((block: S7Block, bi) => {
    const area = (block.area || '').toUpperCase().trim()
    const bLabel = `${pLabel} 的 S7 区块 #${bi + 1}${block.area ? `（${block.area}${area === 'DB' && block.db ? block.db : ''}）` : ''}`
    if (!['I', 'Q', 'M', 'V', 'DB'].includes(area)) {
      errors.push(`${bLabel}：区域必须为 I、Q、M、V 或 DB`)
    } else {
      if ((area === 'I' || area === 'Q' || area === 'M') && (block.db ?? 0) !== 0) {
        errors.push(`${bLabel}：${area} 区不能配置 DB 编号`)
      }
      if (area === 'V' && block.db !== undefined && block.db !== 0 && block.db !== 1) {
        errors.push(`${bLabel}：V 区固定映射 DB1，不能配置其他 DB 编号`)
      }
      if (area === 'DB' && !intInRange(block.db, 1, 65535)) {
        errors.push(`${bLabel}：DB 区块必须填写 1-65535 的 DB 编号`)
      }
      const key = area === 'V' ? 'DB1' : area === 'DB' ? `DB${block.db}` : area
      if (seenBlocks.has(key)) {
        errors.push(`${bLabel}：区块与 #${(seenBlocks.get(key) ?? 0) + 1} 重复定义`)
      } else {
        seenBlocks.set(key, bi)
      }
    }
    const start = block.start ?? 0
    if (!intInRange(start, 0, 1 << 20)) errors.push(`${bLabel}：start 必须是不小于 0 的整数`)
    if (!intInRange(block.size, 1, 65536)) {
      errors.push(`${bLabel}：size 必须在 1-65536 之间`)
    } else {
      if (start + block.size > 1 << 20) errors.push(`${bLabel}：start + size 不能超过 ${1 << 20}`)
      total += block.size
      if (total > 1 << 20) errors.push(`${pLabel}：S7 全部区块总大小不能超过 ${1 << 20}`)
    }
    const access = block.access || 'readwrite'
    if (access !== 'readwrite' && access !== 'readonly') {
      errors.push(`${bLabel}：access 仅支持 readwrite 或 readonly`)
    }
    const spans: Array<{ start: number; end: number; label: string }> = []
    ;(block.values || []).forEach((v, vi) => {
      if (!isIntegerValue(block.size)) return
      validateS7Value(`${bLabel} 字段 #${vi + 1}`, v, block.size, spans, errors)
    })
  })
}

function validateProject(project: Project, index: number, endpoints: Array<{ label: string; host: string; port: number }>, errors: string[]) {
  const pLabel = `项目「${project.name || `#${index + 1}`}」`
  const host = (project.host || '').trim()
  if (!host) errors.push(`${pLabel}：监听地址不能为空`)
  if (!isNumberValue(project.mock_port)) {
    errors.push(`${pLabel}：模拟端口必须填写数字`)
  } else if (!Number.isInteger(project.mock_port) || project.mock_port < 1 || project.mock_port > 65535) {
    errors.push(`${pLabel}：模拟端口必须在 1-65535 之间`)
  }
  const port = isNumberValue(project.mock_port) ? project.mock_port : NaN
  for (const ep of endpoints) {
    if (isConflict(ep.host, ep.port, host, port)) {
      errors.push(`${pLabel}：监听地址 ${host}:${port} 与${ep.label}冲突`)
    }
  }
  endpoints.push({ label: `项目「${project.name || project.id}」`, host, port })

  if (project.tls && Boolean(project.tls.cert_file) !== Boolean(project.tls.key_file)) {
    errors.push(`${pLabel}：证书文件与私钥文件必须同时配置`)
  }

  const mqtt = project.mqtt
  if (mqtt) {
    if (!isNumberValue(mqtt.port)) {
      errors.push(`${pLabel}：MQTT 端口必须填写数字`)
    } else if (!Number.isInteger(mqtt.port) || mqtt.port < 1 || mqtt.port > 65535) {
      errors.push(`${pLabel}：MQTT 端口必须在 1-65535 之间`)
    }
    const mqttPort = isNumberValue(mqtt.port) ? mqtt.port : NaN
    if (mqtt.enabled) {
      for (const ep of endpoints) {
        if (isConflict(ep.host, ep.port, host, mqttPort)) {
          errors.push(`${pLabel}：MQTT 监听地址 ${host}:${mqttPort} 与${ep.label}冲突`)
        }
      }
      endpoints.push({ label: `项目「${project.name || project.id}」的 MQTT 服务`, host, port: mqttPort })
    }
    if (mqtt.username && !mqtt.password) {
      errors.push(`${pLabel}：配置了 MQTT 用户名时必须同时填写密码`)
    }
    if (!mqtt.username && mqtt.password) {
      errors.push(`${pLabel}：配置了 MQTT 密码时必须同时填写用户名`)
    }
    ;(mqtt.on_connect || []).forEach((rule, i) => {
      const ruleLabel = `${pLabel} 的连接推送 #${i + 1}`
      if (!(rule.topic || '').trim()) errors.push(`${ruleLabel}：目标主题不能为空`)
      if (!rule.payload) errors.push(`${ruleLabel}：推送内容不能为空`)
      validateMQTTRuleNumbers(ruleLabel, rule, true, errors)
    })
    ;(mqtt.on_subscribe || []).forEach((rule, i) => {
      const ruleLabel = `${pLabel} 的订阅推送 #${i + 1}`
      if (!(rule.match || '').trim()) errors.push(`${ruleLabel}：订阅匹配不能为空`)
      if (!(rule.topic || '').trim()) errors.push(`${ruleLabel}：目标主题不能为空`)
      if (!rule.payload) errors.push(`${ruleLabel}：推送内容不能为空`)
      validateMQTTRuleNumbers(ruleLabel, rule, true, errors)
    })
    ;(mqtt.on_publish || []).forEach((rule, i) => {
      const ruleLabel = `${pLabel} 的自动回复 #${i + 1}`
      if (!(rule.match || '').trim()) errors.push(`${ruleLabel}：匹配主题不能为空`)
      if (!(rule.topic || '').trim()) errors.push(`${ruleLabel}：回复主题不能为空`)
      if (!rule.payload) errors.push(`${ruleLabel}：回复内容不能为空`)
      validateMQTTRuleNumbers(ruleLabel, rule, false, errors)
    })
  }

  validateS7(project, pLabel, host, endpoints, errors)

  const routeIds = new Set<string>()
  project.routes.forEach((route, ri) => {
    const rLabel = `${pLabel} 路由「${route.name || route.path || `#${ri + 1}`}」`
    if (!(route.id || '').trim()) {
      errors.push(`${rLabel} 缺少 id`)
    } else if (routeIds.has(route.id)) {
      errors.push(`${rLabel} 的路由 id 重复: ${route.id}`)
    }
    routeIds.add(route.id)

    const path = (route.path || '').trim()
    if (!path) {
      errors.push(`${rLabel} 缺少路径`)
    } else if (!path.startsWith('/')) {
      errors.push(`${rLabel}：路径必须以 / 开头`)
    }
    const match = route.match || {}
    // 路径正则与消息正则由后端按 Go 语法校验，避免前端 JS 正则语法差异造成误报
    if (route.protocol === 'websocket' && (match.body_contains || Object.keys(match.json || {}).length > 0)) {
      errors.push(`${rLabel}：WebSocket 路由不支持请求体包含或 JSON 字段匹配`)
    }

    if (route.protocol === 'http') {
      if (!route.method) errors.push(`${rLabel} 缺少请求方法`)
      const proxy = (route.proxy || '').trim()
      if (proxy) {
        try {
          const parsed = new URL(proxy)
          if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') throw new Error('protocol')
        } catch {
          errors.push(`${rLabel}：代理转发地址需为 http:// 或 https:// 开头的合法地址`)
        }
        if ((route.responses || []).length > 0) {
          errors.push(`${rLabel}：代理转发与多响应不能同时配置`)
        }
      }
      if (route.response) {
        validateHTTPResponse(rLabel, route.response, false, errors)
      } else if (!proxy) {
        errors.push(`${rLabel} 缺少 response`)
      }
      ;(route.responses || []).forEach((item, idx) => validateHTTPResponse(`${rLabel} 的响应 #${idx + 1}`, item, true, errors))
    } else if (route.protocol === 'sse') {
      const events = route.sse?.events || []
      if (events.length === 0) errors.push(`${rLabel}：SSE 至少需要一个事件`)
      events.forEach((event, idx) => {
        const eventLabel = `${rLabel} 的事件 #${idx + 1}`
        if (event.interval_ms !== undefined && (!isIntegerValue(event.interval_ms) || event.interval_ms < 0)) {
          errors.push(`${eventLabel}：间隔 (ms) 必须是不小于 0 的整数`)
        }
        if (!isIntegerValue(event.count) || event.count < 1) {
          errors.push(`${eventLabel}：次数必须是大于 0 的整数`)
        }
      })
    } else if (route.protocol === 'websocket') {
      ;(route.websocket?.on_connect || []).forEach((item, idx) => {
        const itemLabel = `${rLabel} 的连接消息 #${idx + 1}`
        if (item.delay_ms !== undefined && (!isIntegerValue(item.delay_ms) || item.delay_ms < 0)) {
          errors.push(`${itemLabel}：延迟 (ms) 必须是不小于 0 的整数`)
        }
        if (item.interval_ms !== undefined && (!isIntegerValue(item.interval_ms) || item.interval_ms < 0)) {
          errors.push(`${itemLabel}：间隔 (ms) 必须是不小于 0 的整数`)
        }
        if (item.count !== undefined && (!isIntegerValue(item.count) || item.count < 0)) {
          errors.push(`${itemLabel}：次数必须是不小于 0 的整数`)
        }
      })
      ;(route.websocket?.on_message || []).forEach((rule, idx) => {
        const ruleLabel = `${rLabel} 的响应规则 #${idx + 1}`
        const hasMatcher = Boolean((rule.match || '').trim() || (rule.match_regex || '').trim() || Object.keys(rule.match_json || {}).length > 0)
        if (!hasMatcher) errors.push(`${ruleLabel}：匹配消息、正则或 JSON 字段至少填写一项`)
        if (!rule.echo && !(rule.send || '').trim()) {
          errors.push(`${ruleLabel}：需要填写回复内容或勾选回显`)
        }
        if (rule.delay_ms !== undefined && (!isIntegerValue(rule.delay_ms) || rule.delay_ms < 0)) {
          errors.push(`${ruleLabel}：延迟 (ms) 必须是不小于 0 的整数`)
        }
      })
    }
  })
}

// 保存前校验配置，返回面向用户的中文错误列表；与后端 Validate 的主要规则保持一致
export function validateConfig(config: Config): string[] {
  const errors: string[] = []
  const adminHost = (config.admin.host || '').trim()
  if (!adminHost) errors.push('管理台：监听地址不能为空')
  if (!isNumberValue(config.admin.admin_port)) {
    errors.push('管理台：端口必须填写数字')
  } else if (!Number.isInteger(config.admin.admin_port) || config.admin.admin_port < 1 || config.admin.admin_port > 65535) {
    errors.push('管理台：端口必须在 1-65535 之间')
  }
  const adminPort = isNumberValue(config.admin.admin_port) ? config.admin.admin_port : NaN
  if (config.log_limit !== undefined) {
    if (!isNumberValue(config.log_limit)) {
      errors.push('日志保留条数必须填写数字')
    } else if (!Number.isInteger(config.log_limit) || config.log_limit < 1 || config.log_limit > 10000) {
      errors.push('日志保留条数必须在 1-10000 之间')
    }
  }
  if (!config.projects.length) {
    errors.push('至少需要配置一个项目')
    return errors
  }
  const endpoints: Array<{ label: string; host: string; port: number }> = [{ label: '管理台', host: adminHost, port: adminPort }]
  const projectIds = new Set<string>()
  config.projects.forEach((project, index) => {
    const pLabel = `项目「${project.name || `#${index + 1}`}」`
    if (!(project.id || '').trim()) {
      errors.push(`${pLabel} 缺少 id`)
    } else if (projectIds.has(project.id)) {
      errors.push(`${pLabel} 的 id 重复: ${project.id}`)
    }
    projectIds.add(project.id)
    validateProject(project, index, endpoints, errors)
  })
  return errors
}
