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

// 按项目配置拼接模拟服务的基础地址；通配监听地址在本地访问时展示为 127.0.0.1
export function projectBaseURL(project: Project): string {
  const scheme = project.tls?.enabled ? 'https' : 'http'
  const rawHost = (project.host || '').trim()
  let host = '127.0.0.1'
  if (rawHost && rawHost !== '0.0.0.0' && rawHost !== '::' && rawHost !== '[::]') {
    host = rawHost.includes(':') && !rawHost.startsWith('[') ? `[${rawHost}]` : rawHost
  }
  return `${scheme}://${host}:${project.mock_port}`
}
