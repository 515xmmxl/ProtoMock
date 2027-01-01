import type { Config, HTTPResponse, Project } from './types'

function validateHTTPResponse(label: string, resp: HTTPResponse | undefined, withCount: boolean, errors: string[]) {
  if (!resp) {
    errors.push(`${label} 缺少 response`)
    return
  }
  const status = Number(resp.status)
  if (!Number.isFinite(status) || status < 100 || status > 599) {
    errors.push(`${label} 的响应状态码必须在 100-599 之间`)
  }
  if (Number(resp.delay_ms ?? 0) < 0) {
    errors.push(`${label} 的 delay_ms 不能为负数`)
  }
  if (resp.body_file && (resp.body || '').trim() !== '') {
    errors.push(`${label} 的 response.body 与 response.body_file 不能同时配置`)
  }
  if (withCount && Number(resp.count ?? 0) <= 0) {
    errors.push(`${label} 的 count 必须大于 0`)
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
  const port = Number(project.mock_port)
  if (!host) errors.push(`${pLabel}：监听地址不能为空`)
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    errors.push(`${pLabel}：模拟端口必须在 1-65535 之间`)
  }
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
    const mqttPort = Number(mqtt.port)
    if (!Number.isInteger(mqttPort) || mqttPort < 1 || mqttPort > 65535) {
      errors.push(`${pLabel}：MQTT 端口必须在 1-65535 之间`)
    }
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
    ;(mqtt.on_connect || []).forEach((rule, i) => {
      if (!(rule.topic || '').trim()) errors.push(`${pLabel} 的连接推送 #${i + 1}：目标主题不能为空`)
      if (!rule.payload) errors.push(`${pLabel} 的连接推送 #${i + 1}：推送内容不能为空`)
    })
    ;(mqtt.on_subscribe || []).forEach((rule, i) => {
      if (!(rule.match || '').trim()) errors.push(`${pLabel} 的订阅推送 #${i + 1}：订阅匹配不能为空`)
      if (!(rule.topic || '').trim()) errors.push(`${pLabel} 的订阅推送 #${i + 1}：目标主题不能为空`)
      if (!rule.payload) errors.push(`${pLabel} 的订阅推送 #${i + 1}：推送内容不能为空`)
    })
    ;(mqtt.on_publish || []).forEach((rule, i) => {
      if (!(rule.match || '').trim()) errors.push(`${pLabel} 的自动回复 #${i + 1}：匹配主题不能为空`)
      if (!(rule.topic || '').trim()) errors.push(`${pLabel} 的自动回复 #${i + 1}：回复主题不能为空`)
      if (!rule.payload) errors.push(`${pLabel} 的自动回复 #${i + 1}：回复内容不能为空`)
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
    if (match.path_regex) {
      try {
        new RegExp(match.path_regex)
      } catch {
        errors.push(`${rLabel}：路径正则表达式非法`)
      }
    }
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
        if (Number(event.count ?? 1) < 1) errors.push(`${rLabel} 的事件 #${idx + 1}：次数必须大于 0`)
      })
    } else if (route.protocol === 'websocket') {
      ;(route.websocket?.on_message || []).forEach((rule, idx) => {
        const hasMatcher = Boolean((rule.match || '').trim() || (rule.match_regex || '').trim() || Object.keys(rule.match_json || {}).length > 0)
        if (!hasMatcher) errors.push(`${rLabel} 的响应规则 #${idx + 1}：匹配消息、正则或 JSON 字段至少填写一项`)
        if (rule.match_regex) {
          try {
            new RegExp(rule.match_regex)
          } catch {
            errors.push(`${rLabel} 的响应规则 #${idx + 1}：正则表达式非法`)
          }
        }
        if (!rule.echo && !(rule.send || '').trim()) {
          errors.push(`${rLabel} 的响应规则 #${idx + 1}：需要填写回复内容或勾选回显`)
        }
      })
    }
  })
}

// 保存前校验配置，返回面向用户的中文错误列表；与后端 Validate 的主要规则保持一致
export function validateConfig(config: Config): string[] {
  const errors: string[] = []
  const adminHost = (config.admin.host || '').trim()
  const adminPort = Number(config.admin.admin_port)
  if (!adminHost) errors.push('管理台：监听地址不能为空')
  if (!Number.isInteger(adminPort) || adminPort < 1 || adminPort > 65535) {
    errors.push('管理台：端口必须在 1-65535 之间')
  }
  if (config.log_limit !== undefined) {
    const limit = Number(config.log_limit)
    if (!Number.isInteger(limit) || limit < 1 || limit > 10000) {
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
