import type { Config, Health, LogEntry } from './types'

export interface SaveConfigResult {
  config: Config
  warnings: string[]
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  })
  const text = await response.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }
  if (!response.ok) {
    const message =
      data && typeof data === 'object' && 'error' in data
        ? String((data as { error: unknown }).error)
        : `请求失败（HTTP ${response.status}）`
    throw new Error(message)
  }
  return data as T
}

export const api = {
  health: () => request<Health>('/api/health'),
  getConfig: () => request<Config>('/api/config'),
  saveConfig: (config: Config) =>
    request<SaveConfigResult>('/api/config', {
      method: 'PUT',
      body: JSON.stringify(config),
    }),
  reload: () =>
    request<SaveConfigResult>('/api/reload', {
      method: 'POST',
    }),
  getLogs: () => request<{ items: LogEntry[] }>('/api/logs'),
  clearLogs: () =>
    request<{ ok: boolean }>('/api/logs', {
      method: 'DELETE',
    }),
}
