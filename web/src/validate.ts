import type { Config, HTTPResponse, Project } from './types'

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
