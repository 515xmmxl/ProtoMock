import type { Config, LogEntry, MQTTConfig, Project, Route, S7Config } from './types'

// 复制文本到剪贴板；浏览器不支持或权限被拒时返回 false
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}

// 通配监听地址在本地访问时展示为 127.0.0.1，IPv6 地址补全方括号
function displayHost(project: Project): string {
  const rawHost = (project.host || '').trim()
  if (!rawHost || rawHost === '0.0.0.0' || rawHost === '::' || rawHost === '[::]') {
    return '127.0.0.1'
  }
  return rawHost.includes(':') && !rawHost.startsWith('[') ? `[${rawHost}]` : rawHost
}

// 按项目配置拼接模拟服务的基础地址
export function projectBaseURL(project: Project): string {
  const scheme = project.tls?.enabled ? 'https' : 'http'
  return `${scheme}://${displayHost(project)}:${project.mock_port}`
}

// 按项目配置拼接 MQTT Broker 地址；开启 TLS 时为 mqtts
export function projectMQTTURL(project: Project): string {
  const scheme = project.tls?.enabled ? 'mqtts' : 'mqtt'
  const port = project.mqtt?.port || 1883
  return `${scheme}://${displayHost(project)}:${port}`
}

// 按项目配置拼接 S7 服务连接地址（host:port）
export function projectS7URL(project: Project): string {
  const port = project.s7?.port || 102
  return `${displayHost(project)}:${port}`
}

// 补齐项目 S7 配置默认值，保证界面编辑与配置快照比较稳定
export function ensureProjectS7(project: Project): S7Config {
  if (!project.s7) {
    project.s7 = { enabled: false, port: 102, rack: 0, slot: 1, pdu_size: 480, identity: {}, blocks: [] }
  }
  const s7 = project.s7
  if (!s7.port) s7.port = 102
  if (s7.rack === undefined) s7.rack = 0
  if (!s7.slot) s7.slot = 1
  if (!s7.pdu_size) s7.pdu_size = 480
  if (!s7.identity) s7.identity = {}
  if (!s7.blocks) s7.blocks = []
  for (const block of s7.blocks) {
    if (!block.access) block.access = 'readwrite'
    if (!block.values) block.values = []
  }
  return s7
}

// 补齐项目 MQTT 配置默认值；后端 omitempty 会省略默认值 0，页面补齐后下拉框才能正确选中 QoS 0
export function ensureProjectMQTT(project: Project): MQTTConfig {
  if (!project.mqtt) {
    project.mqtt = { enabled: false, port: 1883, on_connect: [], on_subscribe: [], on_publish: [] }
  }
  const mqtt = project.mqtt
  if (!mqtt.port) mqtt.port = 1883
  if (!mqtt.on_connect) mqtt.on_connect = []
  if (!mqtt.on_subscribe) mqtt.on_subscribe = []
  if (!mqtt.on_publish) mqtt.on_publish = []
  const rules: Array<{ qos?: number }> = [...mqtt.on_connect, ...mqtt.on_subscribe, ...mqtt.on_publish]
  for (const rule of rules) {
    if (rule.qos === undefined) rule.qos = 0
  }
  return mqtt
}

// 生成配置快照用于未保存修改比较；规范化 MQTT 默认字段，避免仅打开 MQTT 页面就被判定为有修改
export function configSnapshot(config: Config): string {
  const copy = JSON.parse(JSON.stringify(config)) as Config
  for (const project of copy.projects) {
    ensureProjectMQTT(project)
    ensureProjectS7(project)
  }
  return JSON.stringify(copy)
}

// 根据日志条目构造可直接在终端执行的 curl 命令
export function buildCurl(entry: LogEntry, baseURL: string): string {
  const base = baseURL.replace(/\/$/, '')
  const path = entry.path || '/'
  const query = entry.query ? `?${entry.query}` : ''
  const url = `${base}${path}${query}`
  const quote = (value: string) => `'${value.replace(/'/g, `'\\''`)}'`
  const parts = [`curl -X ${entry.method || 'GET'} ${quote(url)}`]
  for (const [key, value] of Object.entries(entry.request_headers || {})) {
    const lower = key.toLowerCase()
    if (['host', 'content-length', 'connection', 'accept-encoding'].includes(lower)) continue
    parts.push(`-H ${quote(`${key}: ${value}`)}`)
  }
  if (entry.request_body) {
    parts.push(`-d ${quote(entry.request_body)}`)
  }
  return parts.join(' \\\n  ')
}

// 触发浏览器下载文本文件
export function downloadText(filename: string, text: string, mime = 'application/json;charset=utf-8') {
  const blob = new Blob([text], { type: mime })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

// 后端日志截断后缀，保存为路由时需去掉并提示内容不完整
export const LOG_TRUNCATED_SUFFIX = '...(已截断)'

// 把一条 HTTP 请求日志转成可回放的路由草稿；响应体被日志截断时去掉截断后缀
export function routeFromLog(entry: LogEntry, project: Project): Route {
  let id = ''
  do {
    id = 'route-' + Math.random().toString(16).slice(2, 10)
  } while (project.routes.some((route) => route.id === id))
  const headers: Record<string, string> = {}
  for (const [key, value] of Object.entries(entry.response_headers || {})) {
    if (['content-length', 'content-encoding', 'transfer-encoding', 'connection', 'date', 'server'].includes(key.toLowerCase())) continue
    headers[key] = value
  }
  let body = entry.response_body || ''
  if (body.endsWith(LOG_TRUNCATED_SUFFIX)) {
    body = body.slice(0, -LOG_TRUNCATED_SUFFIX.length)
  }
  return {
    id,
    name: `录制：${entry.method || 'GET'} ${entry.path}`,
    protocol: 'http',
    method: entry.method || 'GET',
    path: entry.path || '/',
    match: {},
    response: {
      status: entry.status || 200,
      headers,
      delay_ms: 0,
      body,
    },
  }
}
