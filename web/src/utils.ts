import type { Project } from './types'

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
