import { api } from './api'
import type { Route } from './types'

// 根据文件扩展名与内容识别导入格式：.har 或包含 log.entries 的 JSON 视为 HAR，其余按 OpenAPI 解析
export function detectImportFormat(name: string, text: string): 'openapi' | 'har' {
  const lower = name.toLowerCase()
  if (lower.endsWith('.har')) return 'har'
  if (lower.endsWith('.yaml') || lower.endsWith('.yml')) return 'openapi'
  try {
    const parsed = JSON.parse(text) as { log?: { entries?: unknown[] } }
    if (parsed && parsed.log && Array.isArray(parsed.log.entries)) return 'har'
  } catch {
    // 非 JSON 文件按 OpenAPI 处理，由后端返回解析错误
  }
  return 'openapi'
}

// 读取文件并请求后端解析为路由草稿（不直接修改当前配置）
export async function parseRouteImportFile(file: File): Promise<{ routes: Route[]; warnings: string[] }> {
  const text = await file.text()
  const format = detectImportFormat(file.name, text)
  return api.importRoutes(format, text)
}
